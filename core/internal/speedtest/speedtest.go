// Package speedtest measures this site's internet line for installers on
// the Tools page: round trip, download and upload
// between this computer and Cloudflare's public speed test service (no
// account, no key). It follows the phone app's test (vnvr-mobile
// src/tools/speed.ts) so both give the same numbers: 10 pings after a
// warm-up one, then 10 s of download over 4 connections and 10 s of upload
// over 3, each counted after a 1.5 s warm-up. Nothing is stored.
package speedtest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Base is the Cloudflare speed service.
const Base = "https://speed.cloudflare.com"

const (
	pingCount   = 10
	pingTimeout = 4 * time.Second
	phase       = 10 * time.Second
	warmup      = 1500 * time.Millisecond
	stall       = 8 * time.Second
	downStreams = 4
	upStreams   = 3
	downFirst   = 256 << 10
	downMax     = 25 << 20
	upFirst     = 128 << 10
	upMax       = 8 << 20
	// Caps per phase: a fast line ends a phase early rather than spend gigabytes.
	capDown = 600e6
	capUp   = 250e6
)

// Errors, by what the installer should do about them.
var (
	ErrOffline   = errors.New("no internet connection")
	ErrTimeout   = errors.New("the line stopped answering")
	ErrServer    = errors.New("the test server refused the test")
	ErrCancelled = errors.New("cancelled")
)

// Server says where the test ran and the site's public address.
type Server struct {
	Colo     string `json:"colo,omitempty"`
	City     string `json:"city,omitempty"`
	Country  string `json:"country,omitempty"`
	PublicIP string `json:"publicIp,omitempty"`
}

// Progress is sent while the test runs.
type Progress struct {
	Phase string `json:"phase"` // ping, download, upload
	// Value: live Mbps, or the last round trip in ms while pinging.
	Value    float64 `json:"value"`
	Fraction float64 `json:"fraction"`
	PingMs   float64 `json:"pingMs,omitempty"`
	JitterMs float64 `json:"jitterMs,omitempty"`
	DownMbps float64 `json:"downMbps,omitempty"`
	UpMbps   float64 `json:"upMbps,omitempty"`
	Server   *Server `json:"server,omitempty"`
}

// Result is a finished test.
type Result struct {
	At       time.Time `json:"at"`
	PingMs   float64   `json:"pingMs"`
	JitterMs float64   `json:"jitterMs"`
	DownMbps float64   `json:"downMbps"`
	UpMbps   float64   `json:"upMbps"`
	// Bytes the test moved, both ways.
	Bytes   int64   `json:"bytes"`
	LocalIP string  `json:"localIp,omitempty"`
	Server  *Server `json:"server,omitempty"`
}

// Tester runs tests; the zero value uses Cloudflare.
type Tester struct {
	Base   string
	Client *http.Client
	// Phase overrides the length of download and upload (tests).
	Phase time.Duration
}

func (t *Tester) base() string {
	if t.Base != "" {
		return strings.TrimRight(t.Base, "/")
	}
	return Base
}

func (t *Tester) client() *http.Client {
	if t.Client != nil {
		return t.Client
	}
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, MaxIdleConnsPerHost: 8, ForceAttemptHTTP2: false}}
}

func (t *Tester) phase() time.Duration {
	if t.Phase > 0 {
		return t.Phase
	}
	return phase
}

// Run measures round trip, download and upload, calling on with progress.
func (t *Tester) Run(ctx context.Context, on func(Progress)) (Result, error) {
	c := t.client()
	p := Progress{Phase: "ping"}
	emit := func(f func(*Progress)) {
		f(&p)
		if on != nil {
			on(p)
		}
	}
	emit(func(*Progress) {})
	srvCh := make(chan *Server, 1)
	go func() { srvCh <- t.server(ctx, c) }()

	var pings []float64
	pingMs, jit, err := t.ping(ctx, c, func(ms float64, i int) {
		pings = append(pings, ms)
		emit(func(p *Progress) {
			p.Value, p.Fraction, p.PingMs, p.JitterMs = ms, float64(i)/pingCount, Median(pings), Jitter(pings)
		})
	})
	if err != nil {
		return Result{}, err
	}
	srv := <-srvCh
	emit(func(p *Progress) { p.PingMs, p.JitterMs, p.Server, p.Fraction = pingMs, jit, srv, 1 })

	emit(func(p *Progress) { p.Phase, p.Value, p.Fraction = "download", 0, 0 })
	down, dn, err := t.transfer(ctx, c, false, func(v, f float64) { emit(func(p *Progress) { p.Value, p.Fraction = v, f }) })
	if err != nil {
		return Result{}, err
	}
	emit(func(p *Progress) { p.DownMbps, p.Value, p.Fraction = down, down, 1 })

	emit(func(p *Progress) { p.Phase, p.Value, p.Fraction = "upload", 0, 0 })
	up, un, err := t.transfer(ctx, c, true, func(v, f float64) { emit(func(p *Progress) { p.Value, p.Fraction = v, f }) })
	if err != nil {
		return Result{}, err
	}
	emit(func(p *Progress) { p.UpMbps, p.Value, p.Fraction = up, up, 1 })
	return Result{At: time.Now().UTC(), PingMs: pingMs, JitterMs: jit, DownMbps: down, UpMbps: up, Bytes: dn + un, LocalIP: LocalIP(), Server: srv}, nil
}

func rnd() string { return strconv.FormatInt(time.Now().UnixNano(), 36) }

func (t *Tester) get(ctx context.Context, c *http.Client, url string, timeout time.Duration) (*http.Response, context.CancelFunc, error) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	req.Header.Set("Cache-Control", "no-store")
	resp, err := c.Do(req)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return resp, cancel, nil
}

// server reads Cloudflare's trace: the data centre and the public address.
func (t *Tester) server(ctx context.Context, c *http.Client) *Server {
	resp, cancel, err := t.get(ctx, c, t.base()+"/cdn-cgi/trace", pingTimeout)
	if err != nil {
		return nil
	}
	defer cancel()
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	kv := ParseTrace(string(b))
	s := &Server{Colo: kv["colo"], Country: kv["loc"], PublicIP: kv["ip"]}
	s.City = ColoName(s.Colo)
	return s
}

func (t *Tester) ping(ctx context.Context, c *http.Client, on func(ms float64, i int)) (float64, float64, error) {
	var times []float64
	failed := 0
	for i := 0; i <= pingCount; i++ {
		if ctx.Err() != nil {
			return 0, 0, ErrCancelled
		}
		t0 := time.Now()
		resp, cancel, err := t.get(ctx, c, t.base()+"/__down?bytes=0&r="+rnd(), pingTimeout)
		if err != nil {
			if ctx.Err() != nil {
				return 0, 0, ErrCancelled
			}
			if i == 0 {
				if time.Since(t0) >= pingTimeout-50*time.Millisecond {
					return 0, 0, ErrTimeout
				}
				return 0, 0, ErrOffline
			}
			if failed++; failed > 3 {
				return 0, 0, ErrTimeout
			}
			continue
		}
		ms := math.Max(1, float64(time.Since(t0).Microseconds())/1000-ServerMs(resp.Header.Get("Server-Timing")))
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		cancel()
		if resp.StatusCode/100 != 2 {
			if failed++; resp.StatusCode >= 500 || failed > 3 {
				return 0, 0, ErrServer
			}
			continue
		}
		if i == 0 {
			continue // warm-up: DNS, TCP and TLS set-up
		}
		times = append(times, ms)
		on(ms, i)
	}
	if len(times) == 0 {
		return 0, 0, ErrTimeout
	}
	return Median(times), Jitter(times), nil
}

// transfer runs one phase over several connections, each asking for bigger
// requests while they finish within a second.
func (t *Tester) transfer(ctx context.Context, c *http.Client, upload bool, on func(mbps, fraction float64)) (float64, int64, error) {
	streams, first, max, limit := downStreams, downFirst, downMax, capDown
	if upload {
		streams, first, max, limit = upStreams, upFirst, upMax, capUp
	}
	length := t.phase()
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := NewMeter(time.Now(), warmup)
	var errs atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			size := first
			for pctx.Err() == nil {
				began := time.Now()
				var err error
				if upload {
					err = t.up(pctx, c, size, m)
				} else {
					err = t.down(pctx, c, size, m)
				}
				if pctx.Err() != nil {
					return
				}
				if err != nil {
					n := errs.Add(1)
					size = max2(first, size/2)
					d := time.Duration(math.Min(2000, 300*math.Pow(2, math.Min(3, float64(n-1))))) * time.Millisecond
					select {
					case <-pctx.Done():
						return
					case <-time.After(d):
					}
					continue
				}
				if time.Since(began) < time.Second {
					size = min(size*2, max)
				}
			}
		}()
	}
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	var result error
loop:
	for {
		select {
		case <-ctx.Done():
			result = ErrCancelled
			break loop
		case now := <-tick.C:
			elapsed := now.Sub(m.start)
			total := m.Total()
			on(m.Live(now, time.Second), math.Min(1, math.Max(elapsed.Seconds()/length.Seconds(), float64(total)/limit)))
			if elapsed >= length || float64(total) >= limit {
				break loop
			}
			if now.Sub(m.LastAt()) > stall {
				if total == 0 {
					result = ErrTimeout
				}
				break loop
			}
			if errs.Load() > 6 && total == 0 {
				result = ErrServer
				break loop
			}
		}
	}
	cancel()
	wg.Wait()
	if result != nil {
		return 0, 0, result
	}
	return m.Steady(time.Now()), m.Total(), nil
}

func max2(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// countingReader counts bytes into the meter as they pass.
type countingReader struct {
	r io.Reader
	m *Meter
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.m.Add(int64(n), time.Now())
	}
	return n, err
}

func (t *Tester) down(ctx context.Context, c *http.Client, size int, m *Meter) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/__down?bytes=%d&r=%s", t.base(), size, rnd()), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Cache-Control", "no-store")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	_, err = io.Copy(io.Discard, &countingReader{r: resp.Body, m: m})
	return err
}

var zeros = bytes.Repeat([]byte{'0'}, upMax)

func (t *Tester) up(ctx context.Context, c *http.Client, size int, m *Meter) error {
	body := &countingReader{r: bytes.NewReader(zeros[:size]), m: m}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base()+"/__up?r="+rnd(), body)
	if err != nil {
		return err
	}
	req.ContentLength = int64(size)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}

// ---- arithmetic, shared with the phone app's speedMath.ts ----

// Median is the middle value; 0 when empty.
func Median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}

// Jitter is the mean change between consecutive pings.
func Jitter(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	sum := 0.0
	for i := 1; i < len(xs); i++ {
		sum += math.Abs(xs[i] - xs[i-1])
	}
	return sum / float64(len(xs)-1)
}

// Mbps turns bytes over a duration into megabits per second.
func Mbps(bytes int64, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return float64(bytes) * 8 / d.Seconds() / 1e6
}

var durRe = regexp.MustCompile(`dur=([\d.]+)`)

// ServerMs is the largest dur= of a Server-Timing header, taken off a ping.
func ServerMs(h string) float64 {
	max := 0.0
	for _, m := range durRe.FindAllStringSubmatch(h, -1) {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && v > max {
			max = v
		}
	}
	return max
}

// ParseTrace reads key=value lines.
func ParseTrace(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) != "" {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

// Meter counts bytes as they arrive; the warm-up counts for the live value only.
type Meter struct {
	mu          sync.Mutex
	start       time.Time
	warmup      time.Duration
	total       int64
	afterWarmup int64
	last        time.Time
	marks       []mark
}

type mark struct {
	at    time.Time
	bytes int64
}

// NewMeter starts a meter.
func NewMeter(start time.Time, warmup time.Duration) *Meter {
	return &Meter{start: start, warmup: warmup, last: start}
}

// Add counts bytes received at at.
func (m *Meter) Add(n int64, at time.Time) {
	if n <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.total += n
	if at.Sub(m.start) >= m.warmup {
		m.afterWarmup += n
	}
	m.last = at
	m.marks = append(m.marks, mark{at, n})
	i := 0
	for i < len(m.marks) && m.marks[i].at.Before(at.Add(-3*time.Second)) {
		i++
	}
	m.marks = m.marks[i:]
}

// Total is every byte counted.
func (m *Meter) Total() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.total
}

// LastAt is when the last byte arrived (the start before any).
func (m *Meter) LastAt() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last
}

// Live is the rate over the last window (or since the start, if shorter).
func (m *Meter) Live(at time.Time, window time.Duration) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	from := at.Add(-window)
	if from.Before(m.start) {
		from = m.start
	}
	var b int64
	for _, x := range m.marks {
		if x.at.After(from) {
			b += x.bytes
		}
	}
	return Mbps(b, at.Sub(from))
}

// Steady is the rate after the warm-up, or over the whole run when it ended sooner.
func (m *Meter) Steady(end time.Time) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	warm := m.start.Add(m.warmup)
	if end.Sub(warm) >= 500*time.Millisecond && m.afterWarmup > 0 {
		return Mbps(m.afterWarmup, end.Sub(warm))
	}
	return Mbps(m.total, end.Sub(m.start))
}

// LocalIP is this computer's address on the route to the internet (no packet is sent).
func LocalIP() string {
	c, err := net.Dial("udp4", "1.1.1.1:80")
	if err != nil {
		return ""
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP.String()
	}
	return ""
}

// Cloudflare data centres near VNVR's users, by IATA code; others show the code.
var colos = map[string]string{
	"SGN": "Ho Chi Minh City", "HAN": "Hanoi", "DAD": "Da Nang", "HKG": "Hong Kong", "SIN": "Singapore", "BKK": "Bangkok",
	"KUL": "Kuala Lumpur", "PNH": "Phnom Penh", "VTE": "Vientiane", "MNL": "Manila", "CGK": "Jakarta", "TPE": "Taipei",
	"NRT": "Tokyo", "KIX": "Osaka", "ICN": "Seoul", "SYD": "Sydney", "LAX": "Los Angeles", "SJC": "San Jose", "FRA": "Frankfurt",
	"AMS": "Amsterdam", "LHR": "London", "CDG": "Paris",
}

// ColoName names a data centre code.
func ColoName(code string) string {
	code = strings.ToUpper(code)
	if n, ok := colos[code]; ok {
		return n
	}
	return code
}
