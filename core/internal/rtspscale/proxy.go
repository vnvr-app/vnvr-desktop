// Package rtspscale is a small RTSP proxy on 127.0.0.1 that lets go2rtc
// replay recordings faster than real time. go2rtc cannot send the RTSP Scale
// header, so it connects here instead of to the recorder; the proxy forwards
// every request to the recorder (answering its Digest or Basic challenge
// itself, so go2rtc never holds the device's credentials), adds
// "Scale: <speed>" to PLAY, rewrites the recorder's URLs in answers back to
// its own, and relays the interleaved RTP.
//
// A recorder playing at Scale n sends n seconds of video per second but may
// keep the real timestamps. With Retime the proxy divides RTP timestamp
// deltas by the speed so the browser, which plays by timestamps, plays n
// times faster too.
//
// With a Key it also opens video the device encrypts with a password (see
// unseal.go), and Look tells whether a stream is encrypted at all.
package rtspscale

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options describe one registered stream.
type Options struct {
	// Speed is the Scale sent with PLAY (2, 4, 8...). 1 sends no Scale.
	Speed int
	// Retime divides RTP timestamp deltas by Speed.
	Retime bool
	// Key is the password of the device's stream encryption; empty for none.
	Key string

	look bool // Look's own connection: change nothing, only read
}

// Proxy serves registered streams. The zero value is not usable; call New.
type Proxy struct {
	log  *slog.Logger
	dial func(ctx context.Context, network, addr string) (net.Conn, error)

	mu     sync.Mutex
	ln     net.Listener
	closed bool
	regs   map[string]*reg // token -> registration
	names  map[string]*reg // stream name -> registration
	mute   map[string]bool // devices (host:port) whose sound is encrypted
}

type reg struct {
	name, token string
	up          *url.URL // without credentials
	user, pass  string
	opt         Options
	conns       map[*conn]struct{}
	seen        Seal // guarded by Proxy.mu; kept for Look
}

// New returns a proxy. It listens on 127.0.0.1 on first Register.
func New(log *slog.Logger) *Proxy {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	d := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}
	return &Proxy{log: log, dial: d.DialContext, regs: map[string]*reg{}, names: map[string]*reg{}, mute: map[string]bool{}}
}

var errClosed = errors.New("rtspscale: proxy closed")

// Register makes upstream (an rtsp:// URL, credentials allowed in it)
// reachable as the returned rtsp://127.0.0.1:<port>/<token>/... URL, which
// holds no credentials. The token is random and is the only access check: the
// listener is on loopback and the URL goes only to go2rtc. Registering a name
// again replaces it.
func (p *Proxy) Register(name, upstream string, opt Options) (string, error) {
	u, err := url.Parse(upstream)
	if err != nil || u.Scheme != "rtsp" || u.Hostname() == "" {
		return "", errors.New("rtspscale: need an rtsp:// URL")
	}
	if opt.Speed < 1 {
		opt.Speed = 1
	}
	r := &reg{name: name, opt: opt, conns: map[*conn]struct{}{}}
	if u.User != nil {
		r.user = u.User.Username()
		r.pass, _ = u.User.Password()
	}
	c := *u
	c.User = nil
	if c.Port() == "" {
		c.Host = net.JoinHostPort(c.Hostname(), "554")
	}
	r.up = &c
	var b [16]byte
	_, _ = rand.Read(b[:])
	r.token = hex.EncodeToString(b[:])

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return "", errClosed
	}
	if p.ln == nil {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", fmt.Errorf("rtspscale: listen: %w", err)
		}
		p.ln = ln
		go p.serve(ln)
	}
	if old := p.names[name]; old != nil {
		p.dropLocked(old)
	}
	p.regs[r.token] = r
	p.names[name] = r
	local := url.URL{Scheme: "rtsp", Host: p.ln.Addr().String(), Path: "/" + r.token + c.Path, RawQuery: c.RawQuery}
	return local.String(), nil
}

// Drop forgets name and closes its connections. Unknown names are ignored.
func (p *Proxy) Drop(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r := p.names[name]; r != nil {
		p.dropLocked(r)
	}
}

func (p *Proxy) dropLocked(r *reg) {
	delete(p.regs, r.token)
	delete(p.names, r.name)
	for c := range r.conns {
		c.close()
	}
}

// Close stops the listener and every connection.
func (p *Proxy) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.ln != nil {
		_ = p.ln.Close()
	}
	for _, r := range p.regs {
		p.dropLocked(r)
	}
}

func (p *Proxy) serve(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go p.handle(c)
	}
}

// conn is one go2rtc connection and its upstream connection.
type conn struct {
	p          *Proxy
	r          *reg
	local      string // rtsp://127.0.0.1:port/token
	client, up net.Conn
	cw, uw     sync.Mutex // serialise writes to client / up

	mu      sync.Mutex
	cseq    int
	pending map[int]*pending
	chal    *challenge
	once    sync.Once

	retime map[byte]*retimer
	stats  map[byte]*tsStats
	kinds  map[byte]track // by RTP payload type, from the SDP
	unseal *unsealer      // of the video; nil until its first packet
	seal   Seal
	upDone chan struct{}
}

type pending struct {
	clientCSeq string
	req        *message // as sent upstream, without Authorization
	retried    bool
}

func (c *conn) close() {
	c.once.Do(func() {
		_ = c.client.Close()
		if c.up != nil {
			_ = c.up.Close()
		}
	})
}

func (p *Proxy) handle(nc net.Conn) {
	cr := bufio.NewReaderSize(nc, 64<<10)
	_ = nc.SetReadDeadline(time.Now().Add(10 * time.Second))
	v, err := read(cr)
	if err != nil {
		_ = nc.Close()
		return
	}
	m, ok := v.(*message)
	if !ok || m.isResponse() {
		_ = nc.Close()
		return
	}
	_, uri := m.request()
	token := tokenOf(uri)
	p.mu.Lock()
	r := p.regs[token]
	p.mu.Unlock()
	if r == nil {
		reply(nc, m, "404 Not Found")
		_ = nc.Close()
		return
	}
	c := &conn{p: p, r: r, client: nc, pending: map[int]*pending{}, retime: map[byte]*retimer{}, stats: map[byte]*tsStats{}, upDone: make(chan struct{})}
	c.local = "rtsp://" + nc.LocalAddr().String() + "/" + token
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	up, err := p.dial(ctx, "tcp", r.up.Host)
	cancel()
	if err != nil {
		p.log.Debug("rtspscale: device not reachable", "stream", r.name, "err", err)
		reply(nc, m, "503 Service Unavailable")
		_ = nc.Close()
		return
	}
	c.up = up
	p.mu.Lock()
	if p.regs[token] != r {
		p.mu.Unlock()
		c.close()
		return
	}
	r.conns[c] = struct{}{}
	p.mu.Unlock()
	_ = nc.SetReadDeadline(time.Time{})
	start := time.Now()

	go c.upLoop(bufio.NewReaderSize(up, 256<<10))
	c.fromClient(m)
	c.clientLoop(cr)
	c.close()
	<-c.upDone

	p.mu.Lock()
	delete(r.conns, c)
	p.mu.Unlock()
	c.logStats(time.Since(start))
}

func tokenOf(uri string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	seg, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	return seg
}

func reply(w io.Writer, req *message, status string) {
	resp := &message{first: "RTSP/1.0 " + status}
	if cs := req.get("CSeq"); cs != "" {
		resp.hdr = append(resp.hdr, [2]string{"CSeq", cs})
	}
	_, _ = w.Write(resp.bytes())
}

func (c *conn) toClient(b []byte) error {
	c.cw.Lock()
	defer c.cw.Unlock()
	_, err := c.client.Write(b)
	return err
}

func (c *conn) toUp(b []byte) error {
	c.uw.Lock()
	defer c.uw.Unlock()
	_, err := c.up.Write(b)
	return err
}

func (c *conn) clientLoop(r *bufio.Reader) {
	for {
		v, err := read(r)
		if err != nil {
			return
		}
		switch x := v.(type) {
		case *frame: // RTCP receiver reports
			if c.toUp(x.bytes()) != nil {
				return
			}
		case *message:
			if x.isResponse() { // answer to a server request: pass on
				if c.toUp(x.bytes()) != nil {
					return
				}
				continue
			}
			if !c.fromClient(x) {
				return
			}
		}
	}
}

// fromClient translates a go2rtc request and sends it upstream.
func (c *conn) fromClient(m *message) bool {
	method, uri := m.request()
	if uri != "*" {
		if !strings.HasPrefix(uri, c.local) {
			return c.toClient(errorReply(m, "404 Not Found")) == nil
		}
		m.setURI(c.upBase() + strings.TrimPrefix(uri, c.local))
	}
	if strings.EqualFold(method, "SETUP") && !strings.Contains(strings.ToLower(m.get("Transport")), "interleaved") {
		// UDP would make the device send to us, not to go2rtc.
		return c.toClient(errorReply(m, "461 Unsupported Transport")) == nil
	}
	if strings.EqualFold(method, "PLAY") && c.r.opt.Speed > 1 {
		m.set("Scale", strconv.Itoa(c.r.opt.Speed))
	}
	m.del("Authorization")
	clientCSeq := m.get("CSeq")
	return c.send(&pending{clientCSeq: clientCSeq, req: m})
}

func errorReply(req *message, status string) []byte {
	resp := &message{first: "RTSP/1.0 " + status}
	resp.hdr = append(resp.hdr, [2]string{"CSeq", req.get("CSeq")})
	return resp.bytes()
}

// send gives pd.req a fresh CSeq and Authorization and writes it upstream.
func (c *conn) send(pd *pending) bool {
	m := pd.req.clone()
	method, uri := m.request()
	c.mu.Lock()
	c.cseq++
	n := c.cseq
	c.pending[n] = pd
	if c.chal != nil {
		m.set("Authorization", c.chal.authorize(c.r.user, c.r.pass, method, uri))
	}
	c.mu.Unlock()
	m.set("CSeq", strconv.Itoa(n))
	return c.toUp(m.bytes()) == nil
}

func (c *conn) upBase() string { return "rtsp://" + c.r.up.Host }

func (c *conn) upLoop(r *bufio.Reader) {
	defer close(c.upDone)
	defer c.close()
	for {
		v, err := read(r)
		if err != nil {
			return
		}
		switch x := v.(type) {
		case *frame:
			out, ok := c.open(x)
			if !ok {
				return
			}
			for _, f := range out {
				c.rtp(f)
				if c.toClient(f.bytes()) != nil {
					return
				}
			}
		case *message:
			if !x.isResponse() { // server request (rare): pass on
				if c.toClient(x.bytes()) != nil {
					return
				}
				continue
			}
			if !c.fromUp(x) {
				return
			}
		}
	}
}

// fromUp matches a device answer to its request, answers an auth challenge
// once, and sends the answer to go2rtc with its own CSeq and URLs.
func (c *conn) fromUp(m *message) bool {
	n, _ := strconv.Atoi(m.get("CSeq"))
	c.mu.Lock()
	pd := c.pending[n]
	delete(c.pending, n)
	if pd != nil && m.status() == 401 && !pd.retried && (c.r.user != "" || c.r.pass != "") {
		if ch := parseChallenge(m.values("WWW-Authenticate")); ch != nil {
			c.chal = ch
			pd.retried = true
			c.mu.Unlock()
			return c.send(pd)
		}
	}
	c.mu.Unlock()
	if pd == nil {
		return true // answer to nothing we sent
	}
	m.set("CSeq", pd.clientCSeq)
	m.del("WWW-Authenticate")
	for i, h := range m.hdr {
		switch strings.ToLower(h[0]) {
		case "content-base", "content-location", "rtp-info", "location":
			m.hdr[i][1] = c.rewrite(h[1])
		}
	}
	if len(m.body) > 0 && strings.Contains(strings.ToLower(m.get("Content-Type")), "sdp") {
		sdp := c.rewrite(string(m.body))
		var srtp bool
		if c.kinds, srtp = tracks(sdp); srtp {
			c.seal.Foreign = true
			c.report()
		}
		if c.r.opt.Key != "" && !c.r.opt.look && c.p.muted(c.r.up.Host) {
			sdp = withoutAudio(sdp)
		}
		m.body = []byte(sdp)
	}
	method, _ := pd.req.request()
	if strings.EqualFold(method, "PLAY") && c.r.opt.Speed > 1 {
		c.p.log.Debug("rtspscale: play", "stream", c.r.name, "status", m.status(), "scale", m.get("Scale"), "speed", m.get("Speed"), "range", m.get("Range"))
	}
	return c.toClient(m.bytes()) == nil
}

var rtspURL = regexp.MustCompile(`rtsp://[^/\s"';,]+`)

// rewrite points every rtsp:// authority in s (the device's address, which
// may differ from the one we dialled) at this connection's local base.
func (c *conn) rewrite(s string) string {
	return rtspURL.ReplaceAllLiteralString(s, c.local)
}

// ---- encrypted video ----

func (p *Proxy) muted(host string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.mute[host]
}

func (c *conn) report() {
	c.p.mu.Lock()
	c.r.seen = c.seal
	c.p.mu.Unlock()
}

// open passes a packet through, opened when it was encrypted. How sound is
// encrypted is not known: it is left out, and as a player waits for a track
// that was announced, the connection ends (ok false) the first time and the
// next one is told of no sound.
func (c *conn) open(f *frame) (out []*frame, ok bool) {
	if f.ch%2 != 0 || (c.r.opt.Key == "" && !c.r.opt.look) {
		return []*frame{f}, true
	}
	_, _, marked, valid := span(f.data)
	if !valid {
		return []*frame{f}, true
	}
	k := c.kinds[f.data[1]&0x7F]
	switch {
	case k.audio && marked:
		c.p.mu.Lock()
		known := c.p.mute[c.r.up.Host]
		c.p.mute[c.r.up.Host] = true
		c.p.mu.Unlock()
		if !c.seal.Audio {
			c.seal.Audio = true
			c.report()
		}
		return nil, known || c.r.opt.look
	case k.h264 || k.h265:
		if c.unseal == nil {
			c.unseal = &unsealer{block: sealCipher(c.r.opt.Key), h265: k.h265}
		}
		out = c.unseal.feed(f)
		now := c.unseal.seal
		now.Audio, now.Foreign = c.seal.Audio, c.seal.Foreign
		if now != c.seal {
			c.seal = now
			c.report()
		}
		return out, true
	}
	return []*frame{f}, true
}

// ---- RTP timestamps ----

// retimer maps device timestamps to ones running speed times slower, so a
// player paced by timestamps runs speed times faster.
type retimer struct {
	last, base uint32
	sum        int64 // device ticks since the first packet
}

func (t *retimer) next(ts uint32, speed int) uint32 {
	t.sum += int64(int32(ts - t.last))
	t.last = ts
	return t.base + uint32(t.sum/int64(speed))
}

// tsStats records timestamp span against wall time for the debug log, to
// tell whether a device compresses its timestamps at Scale > 1.
type tsStats struct {
	first, last uint32
	sum         int64
	t0, t1      time.Time
	n           int
}

func (c *conn) rtp(f *frame) {
	if f.ch%2 != 0 || len(f.data) < 12 || f.data[0]>>6 != 2 {
		return // RTCP, or not RTP
	}
	ts := binary.BigEndian.Uint32(f.data[4:8])
	now := time.Now()
	st := c.stats[f.ch]
	if st == nil {
		st = &tsStats{first: ts, last: ts, t0: now}
		c.stats[f.ch] = st
	}
	st.sum += int64(int32(ts - st.last))
	st.last, st.t1 = ts, now
	st.n++
	if !c.r.opt.Retime || c.r.opt.Speed <= 1 {
		return
	}
	rt := c.retime[f.ch]
	if rt == nil {
		rt = &retimer{last: ts, base: ts}
		c.retime[f.ch] = rt
	}
	binary.BigEndian.PutUint32(f.data[4:8], rt.next(ts, c.r.opt.Speed))
}

func (c *conn) logStats(d time.Duration) {
	for ch, st := range c.stats {
		wall := st.t1.Sub(st.t0).Seconds()
		c.p.log.Debug("rtspscale: stream ended", "stream", c.r.name, "channel", ch, "packets", st.n,
			"wallSeconds", fmt.Sprintf("%.2f", wall), "tsSeconds90k", fmt.Sprintf("%.2f", float64(st.sum)/90000),
			"speed", c.r.opt.Speed, "retime", c.r.opt.Retime, "conn", d.Round(time.Millisecond))
	}
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
