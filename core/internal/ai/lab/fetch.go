package lab

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// http(s) sources are fetched here, not by ffmpeg: the ffmpeg shipped with
// VNVR has no TLS and no HLS, and this keeps ffmpeg away from the network
// for anything but RTSP. An HLS playlist is followed segment by segment for
// the length asked; any other URL is downloaded as a file.

const (
	// MaxDownload bounds a video downloaded over http(s).
	MaxDownload = 4 << 30
	maxPlaylist = 1 << 20
	// maxBandwidth picks the HLS variant: the best one at most this many
	// bits per second (1080p), else the smallest.
	maxBandwidth = 8_000_000
)

var errEncrypted = errors.New("encrypted HLS streams are not supported")

// fetchHTTP saves the video at u into dst (a file name without extension
// is fine: ffmpeg reads the content) and returns the path written. For HLS
// it records about seconds of video.
func fetchHTTP(ctx context.Context, hc *http.Client, u *url.URL, seconds float64, dst string, progress func(float64)) (string, error) {
	resp, err := get(ctx, hc, u)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	br := bufio.NewReaderSize(resp.Body, 64<<10)
	head, _ := br.Peek(7)
	if string(head) == "#EXTM3U" || strings.Contains(resp.Header.Get("Content-Type"), "mpegurl") {
		body, err := io.ReadAll(io.LimitReader(br, maxPlaylist))
		if err != nil {
			return "", err
		}
		return fetchHLS(ctx, hc, resp.Request.URL, body, seconds, dst, progress)
	}
	f, err := os.OpenFile(dst+".src", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	total := resp.ContentLength
	var n int64
	buf := make([]byte, 256<<10)
	for {
		k, rerr := br.Read(buf)
		if k > 0 {
			if _, err := f.Write(buf[:k]); err != nil {
				return "", err
			}
			n += int64(k)
			if n > MaxDownload {
				return "", fmt.Errorf("the video is larger than %d GB", MaxDownload>>30)
			}
			if total > 0 && progress != nil {
				progress(float64(n) / float64(total))
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return "", rerr
		}
	}
	return f.Name(), f.Close()
}

func get(ctx context.Context, hc *http.Client, u *url.URL) (*http.Response, error) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, invalidf("only http and https inside a playlist")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "VNVR")
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the URL, which may hold a token
		}
		return nil, fmt.Errorf("cannot reach the stream: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("the server answered %s", resp.Status)
	}
	return resp, nil
}

// playlist is the part of an HLS playlist the lab uses.
type playlist struct {
	variants []variant // master playlist
	init     string    // #EXT-X-MAP (fragmented MP4)
	segments []segment
	seq      int // #EXT-X-MEDIA-SEQUENCE
	target   float64
	ended    bool
	key      bool // encrypted
}

type variant struct {
	uri       string
	bandwidth int
}

type segment struct {
	uri string
	dur float64
}

func parsePlaylist(b []byte) playlist {
	var p playlist
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), maxPlaylist)
	var dur float64
	bw := -1
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		switch {
		case l == "":
		case strings.HasPrefix(l, "#EXT-X-STREAM-INF:"):
			bw = 0
			if v := attr(l, "BANDWIDTH"); v != "" {
				bw, _ = strconv.Atoi(v)
			}
		case strings.HasPrefix(l, "#EXTINF:"):
			v, _, _ := strings.Cut(strings.TrimPrefix(l, "#EXTINF:"), ",")
			dur, _ = strconv.ParseFloat(strings.TrimSpace(v), 64)
		case strings.HasPrefix(l, "#EXT-X-MEDIA-SEQUENCE:"):
			p.seq, _ = strconv.Atoi(strings.TrimPrefix(l, "#EXT-X-MEDIA-SEQUENCE:"))
		case strings.HasPrefix(l, "#EXT-X-TARGETDURATION:"):
			p.target, _ = strconv.ParseFloat(strings.TrimPrefix(l, "#EXT-X-TARGETDURATION:"), 64)
		case l == "#EXT-X-ENDLIST":
			p.ended = true
		case strings.HasPrefix(l, "#EXT-X-KEY:"):
			if m := attr(l, "METHOD"); m != "" && m != "NONE" {
				p.key = true
			}
		case strings.HasPrefix(l, "#EXT-X-MAP:"):
			p.init = attr(l, "URI")
		case strings.HasPrefix(l, "#"):
		case bw >= 0:
			p.variants = append(p.variants, variant{uri: l, bandwidth: bw})
			bw = -1
		default:
			p.segments = append(p.segments, segment{uri: l, dur: dur})
			dur = 0
		}
	}
	return p
}

// attr reads KEY=value or KEY="value" from an HLS tag line.
func attr(line, key string) string {
	_, list, ok := strings.Cut(line, ":")
	if !ok {
		return ""
	}
	for list != "" {
		k, rest, ok := strings.Cut(list, "=")
		if !ok {
			return ""
		}
		var v string
		if strings.HasPrefix(rest, `"`) {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				return ""
			}
			v, rest = rest[1:1+end], rest[2+end:]
			rest = strings.TrimPrefix(rest, ",")
		} else {
			v, rest, _ = strings.Cut(rest, ",")
		}
		if strings.TrimSpace(k) == key {
			return v
		}
		list = rest
	}
	return ""
}

func pickVariant(vs []variant) variant {
	best, low := -1, 0
	for i, v := range vs {
		if v.bandwidth <= maxBandwidth && (best < 0 || v.bandwidth > vs[best].bandwidth) {
			best = i
		}
		if v.bandwidth < vs[low].bandwidth {
			low = i
		}
	}
	if best < 0 {
		best = low
	}
	return vs[best]
}

func fetchHLS(ctx context.Context, hc *http.Client, base *url.URL, body []byte, seconds float64, dst string, progress func(float64)) (string, error) {
	p := parsePlaylist(body)
	if len(p.variants) > 0 {
		v := pickVariant(p.variants)
		u, err := base.Parse(v.uri)
		if err != nil {
			return "", invalidf("bad playlist")
		}
		if body, err = fetchText(ctx, hc, u); err != nil {
			return "", err
		}
		base, p = u, parsePlaylist(body)
	}
	if p.key {
		return "", errEncrypted
	}
	if len(p.segments) == 0 {
		return "", errors.New("the playlist has no video")
	}
	f, err := os.OpenFile(dst+".src", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if p.init != "" {
		if err := appendURL(ctx, hc, base, p.init, f); err != nil {
			return "", err
		}
	}
	// A live playlist starts near its end, as a player would.
	next := p.seq
	if !p.ended && len(p.segments) > 3 {
		next = p.seq + len(p.segments) - 3
	}
	var got float64
	var size int64
	for {
		for i, s := range p.segments {
			if p.seq+i < next {
				continue
			}
			if err := appendURL(ctx, hc, base, s.uri, f); err != nil {
				return "", err
			}
			next = p.seq + i + 1
			got += s.dur
			if fi, err := f.Stat(); err == nil {
				size = fi.Size()
			}
			if size > MaxDownload {
				return "", fmt.Errorf("the video is larger than %d GB", MaxDownload>>30)
			}
			if progress != nil {
				progress(min(got/seconds, 1))
			}
			if got >= seconds {
				return f.Name(), f.Close()
			}
		}
		if p.ended {
			return f.Name(), f.Close()
		}
		wait := time.Duration(max(p.target, 1) * float64(time.Second) / 2)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(wait):
		}
		body, err := fetchText(ctx, hc, base)
		if err != nil {
			return "", err
		}
		p = parsePlaylist(body)
		if p.key {
			return "", errEncrypted
		}
	}
}

func fetchText(ctx context.Context, hc *http.Client, u *url.URL) ([]byte, error) {
	resp, err := get(ctx, hc, u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, maxPlaylist))
}

func appendURL(ctx context.Context, hc *http.Client, base *url.URL, ref string, w io.Writer) error {
	u, err := base.Parse(ref)
	if err != nil {
		return invalidf("bad playlist")
	}
	resp, err := get(ctx, hc, u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(w, io.LimitReader(resp.Body, MaxDownload))
	return err
}
