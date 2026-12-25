package rtspscale

import (
	"bufio"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	user   = "admin"
	pass   = "p@ss:w/rd#1"
	tsStep = 3600 // 25 fps at 90 kHz
)

// fakeNVR is a recorder that asks for Digest on every request, reports a
// Content-Base with its own (different) address, and sends RTP after PLAY.
type fakeNVR struct {
	t  *testing.T
	ln net.Listener

	mu    sync.Mutex
	seen  []*message // every authorized request
	plays []*message
}

func newFakeNVR(t *testing.T) *fakeNVR {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeNVR{t: t, ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeNVR) url() string {
	return "rtsp://" + url.QueryEscape(user) + ":" + url.QueryEscape(pass) + "@" + f.ln.Addr().String() + "/cam/playback?channel=1&starttime=2026_12_17_08_00_00"
}

const nonce = "abc123"

func validDigest(m *message) bool {
	method, uri := m.request()
	p := parseParams(strings.TrimPrefix(m.get("Authorization"), "Digest "))
	h := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	want := h(h(user+":NVR:"+pass) + ":" + nonce + ":" + h(method+":"+uri))
	return p["uri"] == uri && p["username"] == user && p["response"] == want
}

func (f *fakeNVR) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	var mu sync.Mutex
	write := func(b []byte) { mu.Lock(); c.Write(b); mu.Unlock() }
	for {
		v, err := read(r)
		if err != nil {
			return
		}
		m, ok := v.(*message)
		if !ok {
			continue
		}
		method, uri := m.request()
		resp := &message{first: "RTSP/1.0 200 OK", hdr: [][2]string{{"CSeq", m.get("CSeq")}}}
		if !validDigest(m) {
			resp.first = "RTSP/1.0 401 Unauthorized"
			resp.hdr = append(resp.hdr, [2]string{"WWW-Authenticate", `Digest realm="NVR", nonce="` + nonce + `"`})
			write(resp.bytes())
			continue
		}
		f.mu.Lock()
		f.seen = append(f.seen, m)
		f.mu.Unlock()
		switch method {
		case "DESCRIBE":
			base := "rtsp://10.9.8.7:554" + strings.TrimPrefix(uri, "rtsp://"+f.ln.Addr().String()) + "/"
			resp.hdr = append(resp.hdr, [2]string{"Content-Base", base}, [2]string{"Content-Type", "application/sdp"})
			resp.body = []byte("v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:" + base + "trackID=0\r\n")
		case "SETUP":
			resp.hdr = append(resp.hdr, [2]string{"Transport", m.get("Transport")}, [2]string{"Session", "42"})
		case "PLAY":
			f.mu.Lock()
			f.plays = append(f.plays, m)
			f.mu.Unlock()
			resp.hdr = append(resp.hdr, [2]string{"RTP-Info", "url=rtsp://10.9.8.7:554/x/trackID=0;seq=1;rtptime=0"})
			write(resp.bytes())
			go func() {
				ts := uint32(0xFFFFFFFF - 2*tsStep) // wraps after two packets
				for i := 0; i < 10; i++ {
					p := make([]byte, 12)
					p[0] = 0x80
					binary.BigEndian.PutUint32(p[4:], ts)
					write((&frame{ch: 0, data: p}).bytes())
					ts += tsStep
				}
			}()
			continue
		}
		write(resp.bytes())
	}
}

// client plays the go2rtc side.
type client struct {
	t    *testing.T
	c    net.Conn
	r    *bufio.Reader
	cseq int
}

func dialClient(t *testing.T, raw string) *client {
	u, _ := url.Parse(raw)
	c, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	return &client{t: t, c: c, r: bufio.NewReader(c)}
}

func (c *client) do(method, uri string, hdr ...[2]string) *message {
	c.t.Helper()
	c.cseq += 10
	m := &message{first: method + " " + uri + " RTSP/1.0", hdr: append([][2]string{{"CSeq", fmt.Sprint(c.cseq)}}, hdr...)}
	if _, err := c.c.Write(m.bytes()); err != nil {
		c.t.Fatal(err)
	}
	for {
		v, err := read(c.r)
		if err != nil {
			c.t.Fatalf("%s: %v", method, err)
		}
		if resp, ok := v.(*message); ok {
			if resp.get("CSeq") != fmt.Sprint(c.cseq) {
				c.t.Fatalf("%s: CSeq %q, want %d", method, resp.get("CSeq"), c.cseq)
			}
			return resp
		}
	}
}

func (c *client) timestamps(n int) []uint32 {
	var out []uint32
	for len(out) < n {
		v, err := read(c.r)
		if err != nil {
			c.t.Fatal(err)
		}
		if f, ok := v.(*frame); ok {
			out = append(out, binary.BigEndian.Uint32(f.data[4:8]))
		}
	}
	return out
}

func session(t *testing.T, speed int, retime bool) (*fakeNVR, *client, []uint32, *message) {
	nvr := newFakeNVR(t)
	p := New(nil)
	t.Cleanup(p.Close)
	local, err := p.Register("s1", nvr.url(), Options{Speed: speed, Retime: retime})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(local, user) || strings.Contains(local, "rd") || !strings.HasPrefix(local, "rtsp://127.0.0.1:") {
		t.Fatalf("local URL %q", local)
	}
	c := dialClient(t, local)
	if r := c.do("OPTIONS", local); r.status() != 200 {
		t.Fatalf("OPTIONS: %s", r.first)
	}
	d := c.do("DESCRIBE", local, [2]string{"Accept", "application/sdp"})
	base := d.get("Content-Base")
	if d.status() != 200 || !strings.HasPrefix(base, local) || d.get("WWW-Authenticate") != "" {
		t.Fatalf("DESCRIBE: %s base %q", d.first, base)
	}
	if !strings.Contains(string(d.body), "a=control:"+base+"trackID=0") {
		t.Fatalf("SDP not rewritten: %q", d.body)
	}
	if r := c.do("SETUP", base+"trackID=0", [2]string{"Transport", "RTP/AVP/UDP;unicast;client_port=5000-5001"}); r.status() != 461 {
		t.Fatalf("UDP SETUP: %s", r.first)
	}
	if r := c.do("SETUP", base+"trackID=0", [2]string{"Transport", "RTP/AVP/TCP;unicast;interleaved=0-1"}); r.status() != 200 {
		t.Fatalf("SETUP: %s", r.first)
	}
	play := c.do("PLAY", base, [2]string{"Session", "42"}, [2]string{"Range", "npt=0.000-"})
	if play.status() != 200 || !strings.HasPrefix(play.get("RTP-Info"), "url="+strings.TrimSuffix(local, "/cam/playback?channel=1&starttime=2026_12_17_08_00_00")+"/x/") {
		t.Fatalf("PLAY: %s %q", play.first, play.get("RTP-Info"))
	}
	return nvr, c, c.timestamps(10), play
}

func TestProxyScaleAndRetime(t *testing.T) {
	nvr, _, ts, _ := session(t, 4, true)
	for i := 1; i < len(ts); i++ {
		if d := ts[i] - ts[i-1]; d != tsStep/4 {
			t.Fatalf("delta %d at %d, want %d (ts %v)", d, i, tsStep/4, ts)
		}
	}
	nvr.mu.Lock()
	defer nvr.mu.Unlock()
	if len(nvr.plays) != 1 || nvr.plays[0].get("Scale") != "4" {
		t.Fatalf("PLAY at the device: %+v", nvr.plays)
	}
	for _, m := range nvr.seen {
		_, uri := m.request()
		if strings.Contains(uri, "127.0.0.1:") && !strings.HasPrefix(uri, "rtsp://"+nvr.ln.Addr().String()) || strings.Contains(uri, pass) {
			t.Fatalf("device got URI %q", uri)
		}
	}
}

func TestProxyNoRetime(t *testing.T) {
	_, _, ts, _ := session(t, 2, false)
	for i := 1; i < len(ts); i++ {
		if d := ts[i] - ts[i-1]; d != tsStep {
			t.Fatalf("delta %d, want %d", d, tsStep)
		}
	}
}

func TestProxySpeedOneSendsNoScale(t *testing.T) {
	nvr, _, ts, _ := session(t, 1, true)
	if ts[1]-ts[0] != tsStep {
		t.Fatalf("speed 1 retimed: %v", ts)
	}
	nvr.mu.Lock()
	defer nvr.mu.Unlock()
	if nvr.plays[0].get("Scale") != "" {
		t.Fatal("Scale sent at speed 1")
	}
}

func TestProxyUnknownTokenAndDrop(t *testing.T) {
	nvr := newFakeNVR(t)
	p := New(nil)
	t.Cleanup(p.Close)
	local, err := p.Register("s1", nvr.url(), Options{Speed: 2})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(local)
	bad := "rtsp://" + u.Host + "/deadbeef/cam/playback"
	if r := dialClient(t, bad).do("OPTIONS", bad); r.status() != 404 {
		t.Fatalf("unknown token: %s", r.first)
	}
	c := dialClient(t, local)
	if r := c.do("OPTIONS", local); r.status() != 200 {
		t.Fatal(r.first)
	}
	p.Drop("s1")
	if _, err := read(c.r); err == nil {
		t.Fatal("connection still open after Drop")
	}
	if r := dialClient(t, local).do("OPTIONS", local); r.status() != 404 {
		t.Fatalf("after Drop: %s", r.first)
	}
}

func TestRegisterRejectsOtherSchemes(t *testing.T) {
	p := New(nil)
	defer p.Close()
	for _, s := range []string{"http://x/y", "rtsps://x/y", "::"} {
		if _, err := p.Register("n", s, Options{Speed: 2}); err == nil {
			t.Fatalf("%q accepted", s)
		}
	}
}

func TestRetimerWrap(t *testing.T) {
	start := uint32(0xFFFFFF00)
	r := &retimer{last: start, base: start}
	if got := r.next(start+800, 8); got != start+100 {
		t.Fatalf("got %#x", got)
	}
	if got := r.next(start+1600, 8); got != start+200 {
		t.Fatalf("got %#x", got)
	}
}
