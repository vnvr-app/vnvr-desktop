package detector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// HTTP plugin limits.
const (
	MaxResponseBytes = 1 << 20 // a plugin answer larger than this is refused
	MaxSendSide      = 1280    // long side of the JPEG sent
	// MaxFailures in a row end the channel with an error; fewer only skip
	// their frames.
	MaxFailures = 10
)

// HTTPConfig is an HTTP plugin's settings.
type HTTPConfig struct {
	ID            string            `json:"id,omitempty"`
	Name          string            `json:"name"`
	URL           string            `json:"url"`
	Classes       map[string]string `json:"classes,omitempty"`
	MinConfidence float64           `json:"minConfidence,omitempty"` // 0.05..0.95, default 0.4
	TimeoutMs     int               `json:"timeoutMs,omitempty"`     // 200..10000, default 2000

	classOf map[string]vision.Class
}

// lookupIP resolves plugin host names; tests replace it.
var lookupIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// Validate checks the settings and fills in the defaults. A host name is
// resolved and every address it gives must be in the LAN.
func (c *HTTPConfig) Validate(ctx context.Context) error {
	if c.ID != "" && (!idPattern.MatchString(c.ID) || c.ID == "builtin") {
		return fmt.Errorf("id must be 1-40 characters a-z, 0-9 or - and not \"builtin\"")
	}
	if len(c.Name) > 80 || strings.ContainsAny(c.Name, "\x00\r\n") {
		return fmt.Errorf("name is too long or has control characters")
	}
	if strings.TrimSpace(c.Name) == "" {
		c.Name = "HTTP plugin"
	}
	if err := checkURL(ctx, c.URL); err != nil {
		return err
	}
	switch {
	case c.MinConfidence == 0:
		c.MinConfidence = 0.4
	case !(c.MinConfidence >= 0.05 && c.MinConfidence <= 0.95):
		return fmt.Errorf("minConfidence must be 0.05 to 0.95")
	}
	switch {
	case c.TimeoutMs == 0:
		c.TimeoutMs = 2000
	case c.TimeoutMs < 200 || c.TimeoutMs > 10000:
		return fmt.Errorf("timeoutMs must be 200 to 10000")
	}
	cm, err := classMap(c.Classes)
	if err != nil {
		return err
	}
	if len(cm) == 0 {
		return fmt.Errorf("classes is empty")
	}
	c.classOf = cm
	return nil
}

// ClassNames lists the VNVR classes the plugin may report, sorted.
func (c *HTTPConfig) ClassNames() []string {
	var cs []vision.Class
	for _, v := range c.classOf {
		cs = append(cs, v)
	}
	return namesOf(cs)
}

// checkURL allows http and https to loopback, private (10/8, 172.16/12,
// 192.168/16, fc00::/7) and .local hosts only: frames never leave the LAN.
func checkURL(ctx context.Context, raw string) error {
	if len(raw) > 2048 {
		return fmt.Errorf("url is too long")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("url is not valid")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("url must start with http:// or https://")
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("url has no host")
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if !allowedAddr(a) {
			return errNotLAN
		}
		return nil
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSuffix(host, ".")), ".local") {
		return nil
	}
	addrs, err := lookupIP(ctx, host)
	if err != nil || len(addrs) == 0 {
		return fmt.Errorf("cannot resolve the plugin's host name")
	}
	for _, a := range addrs {
		if !allowedAddr(a) {
			return errNotLAN
		}
	}
	return nil
}

var errNotLAN = errors.New("plugin address must be this computer or a private LAN address")

func allowedAddr(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return a.IsLoopback() || a.IsPrivate()
}

// Plugin is a checked HTTP plugin, shared by every channel.
type Plugin struct {
	cfg    *HTTPConfig
	client *http.Client
}

// NewPlugin returns a plugin for checked settings.
func NewPlugin(cfg *HTTPConfig) *Plugin {
	d := &net.Dialer{
		Timeout: 5 * time.Second,
		// The address actually dialled is checked too, so a name that
		// resolves differently later (DNS rebinding) still cannot reach
		// the internet.
		Control: func(network, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !allowedAddr(ap.Addr()) {
				return errNotLAN
			}
			return nil
		},
	}
	tr := &http.Transport{
		Proxy:               nil, // never through a proxy: it may be outside the LAN
		DialContext:         d.DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     90 * time.Second,
	}
	return &Plugin{cfg: cfg, client: &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errRedirect
		},
	}}
}

var errRedirect = errors.New("plugin redirected; redirects are not followed")

// Name is the plugin's display name.
func (p *Plugin) Name() string { return p.cfg.Name }

// NewDetector returns a detector for one channel.
func (p *Plugin) NewDetector() *PluginDetector { return &PluginDetector{p: p} }

// Close drops idle connections.
func (p *Plugin) Close() { p.client.CloseIdleConnections() }

type prediction struct {
	Label      string  `json:"label"`
	Confidence float64 `json:"confidence"`
	XMin       float64 `json:"x_min"`
	YMin       float64 `json:"y_min"`
	XMax       float64 `json:"x_max"`
	YMax       float64 `json:"y_max"`
}

type answer struct {
	Success     *bool        `json:"success"`
	Error       string       `json:"error"`
	Predictions []prediction `json:"predictions"`
}

// Detect sends img to the plugin and returns what it found, in img's pixels.
func (p *Plugin) Detect(ctx context.Context, img *vision.RGB) ([]vision.Detection, error) {
	jpg, err := img.JPEG(85, MaxSendSide)
	if err != nil {
		return nil, err
	}
	sent, err := jpeg.DecodeConfig(bytes.NewReader(jpg))
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("image", "frame.jpg")
	if err != nil {
		return nil, err
	}
	_, _ = fw.Write(jpg)
	_ = mw.WriteField("min_confidence", strconv.FormatFloat(p.cfg.MinConfidence, 'f', -1, 64))
	if err := mw.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(p.cfg.TimeoutMs)*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.cfg.URL, &body)
	if err != nil {
		return nil, fmt.Errorf("plugin url is not valid")
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, plainErr(ctx, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseBytes+1))
	if err != nil {
		return nil, plainErr(ctx, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("plugin answered HTTP %d", resp.StatusCode)
	}
	if len(b) > MaxResponseBytes {
		return nil, fmt.Errorf("plugin answer is larger than 1 MB")
	}
	var a answer
	if err := json.Unmarshal(b, &a); err != nil || a.Success == nil {
		return nil, fmt.Errorf("plugin answer is not valid JSON")
	}
	if !*a.Success {
		if a.Error != "" {
			return nil, fmt.Errorf("plugin failed: %s", truncate(strings.ToValidUTF8(a.Error, "?")))
		}
		return nil, fmt.Errorf("plugin failed")
	}
	sx, sy := float64(img.W)/float64(sent.Width), float64(img.H)/float64(sent.Height)
	var dets []vision.Detection
	for _, pr := range a.Predictions {
		c, ok := p.cfg.classOf[pr.Label]
		if !ok || !(pr.Confidence >= p.cfg.MinConfidence) || pr.Confidence > 1 {
			continue
		}
		bx := vision.Box{X1: float32(pr.XMin * sx), Y1: float32(pr.YMin * sy), X2: float32(pr.XMax * sx), Y2: float32(pr.YMax * sy)}
		bx = vision.Box{X1: max(0, bx.X1), Y1: max(0, bx.Y1), X2: min(float32(img.W), bx.X2), Y2: min(float32(img.H), bx.Y2)}
		if !finite(bx) || bx.W() < 2 || bx.H() < 2 {
			continue
		}
		dets = append(dets, vision.Detection{Box: bx, Score: Calibrate(float32(pr.Confidence), float32(p.cfg.MinConfidence)), Class: c})
	}
	return vision.NMS(dets, 0.45), nil
}

// plainErr turns a client error into a short message without the URL,
// which may carry credentials.
func plainErr(ctx context.Context, err error) error {
	if errors.Is(err, errRedirect) {
		return errRedirect
	}
	if errors.Is(err, errNotLAN) {
		return errNotLAN
	}
	if ctx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("plugin did not answer in time")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	var oe *net.OpError
	if errors.As(err, &oe) {
		return fmt.Errorf("cannot reach plugin: %s", oe.Err.Error())
	}
	return fmt.Errorf("plugin request failed: %s", truncate(err.Error()))
}

// PluginDetector is one channel's use of a plugin. A failed frame is
// skipped; MaxFailures in a row end the channel, which the core restarts
// later.
type PluginDetector struct {
	p     *Plugin
	fails int
}

func (d *PluginDetector) Detect(img *vision.RGB) ([]vision.Detection, error) {
	dets, err := d.p.Detect(context.Background(), img)
	if err == nil {
		d.fails = 0
		return dets, nil
	}
	d.fails++
	if d.fails >= MaxFailures {
		d.fails = 0
		return nil, fmt.Errorf("%d plugin errors in a row, last: %w", MaxFailures, err)
	}
	return nil, fmt.Errorf("%w: %w", pipeline.ErrSkipFrame, err)
}
