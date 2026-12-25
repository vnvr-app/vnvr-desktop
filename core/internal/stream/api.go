package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Endpoint is how the gateway reaches the running go2rtc. It holds secrets:
// never log it.
type Endpoint struct {
	APIURL     string // http://127.0.0.1:port
	Username   string
	Password   string
	WebRTCAddr string // 127.0.0.1:port (UDP)
}

// Upstream gives the gateway the current go2rtc endpoint. *Sidecar implements it.
type Upstream interface {
	Endpoint() (Endpoint, error)
}

// ErrNotRunning is returned when go2rtc is not (yet) running.
var ErrNotRunning = errors.New("stream: media server is not running")

// ErrNotFound is returned when go2rtc does not know a stream.
var ErrNotFound = errors.New("stream: stream not found")

// apiClient talks to go2rtc's HTTP API.
type apiClient struct {
	ep   Endpoint
	http *http.Client
}

func newAPIClient(ep Endpoint) *apiClient {
	return &apiClient{ep: ep, http: &http.Client{Transport: loopbackTransport()}}
}

// loopbackTransport never uses a proxy from the environment.
func loopbackTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}

func (c *apiClient) do(ctx context.Context, method, path string, q url.Values) (int, []byte, error) {
	u := c.ep.APIURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return 0, nil, err
	}
	req.SetBasicAuth(c.ep.Username, c.ep.Password)
	resp, err := c.http.Do(req)
	if err != nil {
		// url.Error carries the URL, which may carry a source: drop it.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, nil, fmt.Errorf("stream: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

// configDisabled is go2rtc's answer when it applied a stream change in
// memory but could not persist it, which is what we want: there is no config
// file when the config is passed inline.
func configDisabled(status int, body []byte) bool {
	return status == http.StatusBadRequest && strings.TrimSpace(string(body)) == "config file disabled"
}

func (c *apiClient) ready(ctx context.Context) error {
	st, _, err := c.do(ctx, http.MethodGet, "/api", nil)
	if err != nil {
		return err
	}
	if st != http.StatusOK {
		return fmt.Errorf("stream: GET /api: status %d", st)
	}
	return nil
}

// version reads go2rtc's version from GET /api ({"version": "1.11.0", ...}).
func (c *apiClient) version(ctx context.Context) (string, error) {
	st, body, err := c.do(ctx, http.MethodGet, "/api", nil)
	if err != nil {
		return "", err
	}
	if st != http.StatusOK {
		return "", fmt.Errorf("stream: GET /api: status %d", st)
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

func (c *apiClient) put(ctx context.Context, name, source string) error {
	st, body, err := c.do(ctx, http.MethodPut, "/api/streams", url.Values{"name": {name}, "src": {source}})
	if err != nil {
		return err
	}
	if st == http.StatusOK || configDisabled(st, body) {
		return nil
	}
	// The body is go2rtc's error text; it does not echo the source.
	return fmt.Errorf("stream: add stream: status %d: %s", st, firstLine(body))
}

func (c *apiClient) delete(ctx context.Context, name string) error {
	st, body, err := c.do(ctx, http.MethodDelete, "/api/streams", url.Values{"src": {name}})
	if err != nil {
		return err
	}
	if st == http.StatusOK || configDisabled(st, body) {
		return nil
	}
	return fmt.Errorf("stream: remove stream: status %d", st)
}

// streamInfo is the part of go2rtc's stream JSON we read.
type streamInfo struct {
	Producers []struct {
		Receivers []struct {
			Codec struct {
				Name string `json:"codec_name"`
				Type string `json:"codec_type"`
			} `json:"codec"`
		} `json:"receivers"`
	} `json:"producers"`
}

func (s streamInfo) videoCodec() string {
	for _, p := range s.Producers {
		for _, r := range p.Receivers {
			if r.Codec.Type != "" && r.Codec.Type != "video" {
				continue
			}
			switch strings.ToLower(r.Codec.Name) {
			case "h264", "avc":
				return "h264"
			case "h265", "hevc":
				return "h265"
			}
		}
	}
	return ""
}

// list returns the names go2rtc currently has.
func (c *apiClient) list(ctx context.Context) (map[string]json.RawMessage, error) {
	st, body, err := c.do(ctx, http.MethodGet, "/api/streams", nil)
	if err != nil {
		return nil, err
	}
	if st != http.StatusOK {
		return nil, fmt.Errorf("stream: list streams: status %d", st)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("stream: list streams: %w", err)
	}
	return m, nil
}

// probe connects the stream's source if needed (a short-lived "probe"
// consumer asking for any video) and returns its video codec.
func (c *apiClient) probe(ctx context.Context, name string) (string, error) {
	st, body, err := c.do(ctx, http.MethodGet, "/api/streams", url.Values{"src": {name}, "video": {"all"}})
	if err != nil {
		return "", err
	}
	switch st {
	case http.StatusOK:
	case http.StatusNotFound:
		return "", ErrNotFound
	default:
		// 500 means the source could not be opened or has no video.
		return "", fmt.Errorf("stream: probe: status %d: %s", st, firstLine(body))
	}
	var info streamInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return "", fmt.Errorf("stream: probe: %w", err)
	}
	return info.videoCodec(), nil
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return redact(s)
}

// waitReady polls GET /api until it answers or ctx ends.
func (c *apiClient) waitReady(ctx context.Context, exited <-chan struct{}) error {
	t := time.NewTicker(50 * time.Millisecond)
	defer t.Stop()
	for {
		rctx, cancel := context.WithTimeout(ctx, time.Second)
		err := c.ready(rctx)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("stream: media server not ready: %w", ctx.Err())
		case <-exited:
			return errors.New("stream: media server exited during start")
		case <-t.C:
		}
	}
}

// Recorder copies a stream to a writer as fragmented MP4 (no transcoding).
// *Sidecar implements it.
type Recorder interface {
	// Record writes until ctx ends or the stream fails; it returns the bytes written.
	Record(ctx context.Context, name string, w io.Writer) (int64, error)
}

// record reads go2rtc's /api/stream.mp4 for one stream.
func (c *apiClient) record(ctx context.Context, name string, w io.Writer) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.ep.APIURL+"/api/stream.mp4?"+url.Values{"src": {name}}.Encode(), nil)
	if err != nil {
		return 0, err
	}
	req.SetBasicAuth(c.ep.Username, c.ep.Password)
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, fmt.Errorf("stream: record: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("stream: record: HTTP %d", resp.StatusCode)
	}
	n, err := io.Copy(w, resp.Body)
	if ctx.Err() != nil {
		err = nil // stopped on purpose
	}
	return n, err
}
