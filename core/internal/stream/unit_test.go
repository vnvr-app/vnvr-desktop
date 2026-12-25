package stream

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConfigRender(t *testing.T) {
	c := sidecarConfig{APIAddr: "127.0.0.1:1", WebRTCAddr: "127.0.0.1:2", Username: "u", Password: "p"}
	s := c.render()
	if !strings.HasPrefix(s, "{") {
		t.Fatal("inline config must start with '{' for go2rtc to treat it as config, not a path")
	}
	var m map[string]map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	if m["api"]["listen"] != "127.0.0.1:1" || m["api"]["local_auth"] != true {
		t.Errorf("api = %v", m["api"])
	}
	for _, k := range []string{"rtsp", "rtmp", "srtp"} {
		if m[k]["listen"] != "" {
			t.Errorf("%s listen = %v, want off", k, m[k]["listen"])
		}
	}
	if m["webrtc"]["listen"] != "127.0.0.1:2/udp" {
		t.Errorf("webrtc listen = %v", m["webrtc"]["listen"])
	}
	if is, ok := m["webrtc"]["ice_servers"].([]any); !ok || len(is) != 0 {
		t.Errorf("ice_servers must be an empty list (no STUN), got %v", m["webrtc"]["ice_servers"])
	}
}

func TestNewSidecarConfigRandom(t *testing.T) {
	a, err := newSidecarConfig()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newSidecarConfig()
	if a.Password == b.Password || len(a.Password) != 32 || a.Username == a.Password {
		t.Fatal("credentials must be random 128-bit values")
	}
	for _, addr := range []string{a.APIAddr, a.WebRTCAddr} {
		if !strings.HasPrefix(addr, "127.0.0.1:") {
			t.Fatalf("addr %s not on loopback", addr)
		}
	}
}

func TestValidSource(t *testing.T) {
	ok := []string{"rtsp://admin:pw@192.168.1.10:554/Streaming/Channels/101", "dvrip://u:p@10.0.0.2:34567?channel=0", "http://10.0.0.3/x.flv", "rtsps://h/x"}
	bad := []string{"", "exec:ffmpeg -i x", "ffmpeg:rtsp://h/x#video=h264", "echo:/bin/sh", "expr:x", "rtsp://h/x\nfoo", "file:///etc/passwd", "webrtc:http://h/x", "rtsp:///nohost"}
	for _, s := range ok {
		if err := validSource(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range bad {
		err := validSource(s)
		if err == nil {
			t.Errorf("%q accepted", s)
		} else if s != "" && strings.Contains(err.Error(), s) {
			t.Errorf("error leaks source: %v", err)
		}
	}
	if validName("d7c4s") != nil || validName("a/b") == nil || validName("") == nil {
		t.Error("validName")
	}
}

func TestRedact(t *testing.T) {
	got := redact("WRN error=EOF url=rtsp://admin:hunter2@192.168.1.10/x token pw123", "pw123")
	if strings.Contains(got, "hunter2") || strings.Contains(got, "admin") || strings.Contains(got, "pw123") {
		t.Fatal(got)
	}
	if !strings.Contains(got, "rtsp://***@192.168.1.10/x") {
		t.Fatal(got)
	}
}

func TestStunUsername(t *testing.T) {
	u, ok := stunUsername(stunBinding("abc:defgh"))
	if !ok || string(u) != "abc:defgh" {
		t.Fatalf("got %q %v", u, ok)
	}
	if _, ok := stunUsername([]byte("\x16\xfe\xfd not stun at all, a DTLS record")); ok {
		t.Fatal("non-STUN accepted")
	}
	b := stunBinding("abc:def")
	b[0] = 0x01 // 0x0101: binding success response, not a request
	if _, ok := stunUsername(b); ok {
		t.Fatal("response accepted")
	}
	if _, ok := stunUsername(stunBinding("x")[:22]); ok {
		t.Fatal("truncated accepted")
	}
}

func TestSDPRewrite(t *testing.T) {
	offer := "v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 96\r\na=candidate:1 1 udp 1 192.168.1.5 5000 typ host\r\na=candidate:2 1 udp 1 abc.local 5001 typ host\r\na=end-of-candidates\r\na=mid:0\r\n"
	s := stripCandidates(offer)
	if strings.Contains(s, "candidate") || !strings.Contains(s, "a=mid:0\r\n") {
		t.Fatalf("strip: %q", s)
	}
	ans := "v=0\r\nc=IN IP4 192.0.2.1\r\nm=video 9 X 96\r\na=ice-ufrag:U1\r\na=candidate:1 1 udp 1 192.0.2.1 8555 typ host\r\nm=audio 9 X 0\r\na=ice-ufrag:U1\r\na=candidate:1 1 udp 1 10.0.0.1 8555 typ host\r\n"
	out, ufrags, err := rewriteAnswer(ans, 4242)
	if err != nil {
		t.Fatal(err)
	}
	if len(ufrags) != 1 || ufrags[0] != "U1" {
		t.Fatalf("ufrags %v", ufrags)
	}
	if strings.Contains(out, "192.0.2.1") || strings.Contains(out, "10.0.0.1") {
		t.Fatalf("foreign address left: %q", out)
	}
	if strings.Count(out, "127.0.0.1 4242 typ host") != 2 {
		t.Fatalf("want one relay candidate per m-line: %q", out)
	}
	if _, _, err := rewriteAnswer("v=0\r\n", 1); err == nil {
		t.Fatal("answer without media accepted")
	}
}

// --- gateway ---

type gwFixture struct {
	g    *HTTPGateway
	api  *fakeAPI
	srv  *httptest.Server
	rtc  *net.UDPConn // fake go2rtc WebRTC socket, echoes datagrams
	got  chan []byte
	now  time.Time
	nowM sync.Mutex
}

func newGW(t *testing.T) *gwFixture {
	t.Helper()
	f := &gwFixture{api: newFakeAPI("user", "pass"), got: make(chan []byte, 16), now: time.Now()}
	f.api.streams["d1c1s"] = "rtsp://x"
	f.api.streams["d1c2s"] = "rtsp://y"
	f.srv = httptest.NewServer(f.api)
	t.Cleanup(f.srv.Close)
	var err error
	f.rtc, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.rtc.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := f.rtc.ReadFromUDP(buf)
			if err != nil {
				return
			}
			f.got <- append([]byte(nil), buf[:n]...)
			f.rtc.WriteToUDP(append([]byte("echo:"), buf[:n]...), from)
		}
	}()
	up := &fakeUpstream{ep: Endpoint{APIURL: f.srv.URL, Username: "user", Password: "pass", WebRTCAddr: f.rtc.LocalAddr().String()}}
	f.g, err = NewGateway(up, GatewayOptions{DevOrigin: "http://localhost:1420", Now: func() time.Time {
		f.nowM.Lock()
		defer f.nowM.Unlock()
		return f.now
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.g.Shutdown(context.Background()) })
	return f
}

func (f *gwFixture) advance(d time.Duration) {
	f.nowM.Lock()
	f.now = f.now.Add(d)
	f.nowM.Unlock()
}

func post(t *testing.T, url, token, origin string) (int, string, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader("v=0\r\nm=video 9 UDP/TLS/RTP/SAVPF 96\r\na=candidate:1 1 udp 1 192.168.1.5 5000 typ host\r\n"))
	req.Header.Set("Content-Type", "application/sdp")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func TestGatewayWebRTC(t *testing.T) {
	f := newGW(t)
	if !strings.HasPrefix(f.g.Addr(), "127.0.0.1:") {
		t.Fatalf("gateway on %s", f.g.Addr())
	}
	tk, err := f.g.Issue("d1c1s", 0)
	if err != nil {
		t.Fatal(err)
	}
	if d := tk.ExpiresAt.Sub(f.now); d != DefaultTicketTTL {
		t.Fatalf("ttl %v", d)
	}
	if !strings.HasPrefix(tk.WebRTCURL, "http://"+f.g.Addr()+"/webrtc/") || !strings.HasPrefix(tk.MSEURL, "ws://"+f.g.Addr()+"/mse/") {
		t.Fatalf("urls %s %s", tk.WebRTCURL, tk.MSEURL)
	}

	st, body, hdr := post(t, tk.WebRTCURL, tk.Token, "tauri://localhost")
	if st != http.StatusCreated {
		t.Fatalf("status %d %s", st, body)
	}
	if hdr.Get("Access-Control-Allow-Origin") != "tauri://localhost" {
		t.Error("missing CORS header")
	}
	relayCand := "127.0.0.1 " + itoa(f.g.relay.port()) + " typ host"
	if !strings.Contains(body, relayCand) || strings.Contains(body, " 8555 ") || strings.Contains(body, "192.0.2.10") {
		t.Fatalf("answer not rewritten: %q", body)
	}
	f.api.mu.Lock()
	offer := f.api.offers[0]
	f.api.mu.Unlock()
	if strings.Contains(offer, "candidate") {
		t.Fatalf("offer candidates reached go2rtc: %q", offer)
	}

	// Single use.
	if st, _, _ := post(t, tk.WebRTCURL, tk.Token, ""); st != http.StatusUnauthorized {
		t.Fatalf("reuse: %d", st)
	}

	// Relay: unknown ufrag dropped, known ufrag forwarded both ways.
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: f.g.relay.port()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write(stunBinding("someoneElse:x"))
	select {
	case <-f.got:
		t.Fatal("unknown ufrag forwarded")
	case <-time.After(200 * time.Millisecond):
	}
	c.Write(stunBinding(fakeUfrag + ":client"))
	select {
	case <-f.got:
	case <-time.After(2 * time.Second):
		t.Fatal("binding request not relayed")
	}
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 2048)
	n, err := c.Read(buf)
	if err != nil || !strings.HasPrefix(string(buf[:n]), "echo:") {
		t.Fatalf("no reply through relay: %v", err)
	}
	c.Write([]byte("dtls-or-srtp"))
	if b := <-f.got; string(b) != "dtls-or-srtp" {
		t.Fatalf("media not relayed: %q", b)
	}
	if f.g.relay.flowCount(tk.TrackID) != 1 {
		t.Fatal("flow not tracked")
	}

	// Close cuts the session.
	f.g.Close(tk.TrackID)
	if f.g.relay.flowCount(tk.TrackID) != 0 {
		t.Fatal("flow survives Close")
	}
	c.Write([]byte("after-close"))
	c.Write(stunBinding(fakeUfrag + ":client"))
	select {
	case b := <-f.got:
		t.Fatalf("relayed after Close: %q", b)
	case <-time.After(300 * time.Millisecond):
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestGatewayRejects(t *testing.T) {
	f := newGW(t)
	a, _ := f.g.Issue("d1c1s", 0)
	b, _ := f.g.Issue("d1c2s", 0)

	cases := []struct {
		name, url, token, origin string
		want                     int
	}{
		{"no token", a.WebRTCURL, "", "", http.StatusUnauthorized},
		{"wrong token", a.WebRTCURL, "nope", "", http.StatusUnauthorized},
		{"other track's token", a.WebRTCURL, b.Token, "", http.StatusUnauthorized},
		{"unknown track", "http://" + f.g.Addr() + "/webrtc/zzz", a.Token, "", http.StatusUnauthorized},
		{"foreign origin", a.WebRTCURL, a.Token, "http://evil.example", http.StatusForbidden},
		{"tauri origin is not a prefix match", a.WebRTCURL, a.Token, "tauri://localhost.evil", http.StatusForbidden},
	}
	for _, c := range cases {
		if st, _, _ := post(t, c.url, c.token, c.origin); st != c.want {
			t.Errorf("%s: status %d, want %d", c.name, st, c.want)
		}
	}
	// Failed attempts do not burn the ticket.
	if st, body, _ := post(t, a.WebRTCURL, a.Token, "http://localhost:1420"); st != http.StatusCreated {
		t.Fatalf("dev origin: %d %s", st, body)
	}

	// Expired.
	f.advance(DefaultTicketTTL + time.Second)
	if st, _, _ := post(t, b.WebRTCURL, b.Token, ""); st != http.StatusUnauthorized {
		t.Fatalf("expired: %d", st)
	}

	// Closed before use.
	c, _ := f.g.Issue("d1c1s", time.Minute)
	f.g.Close(c.TrackID)
	if st, _, _ := post(t, c.WebRTCURL, c.Token, ""); st != http.StatusUnauthorized {
		t.Fatalf("closed: %d", st)
	}

	// DNS rebinding: wrong Host header.
	d, _ := f.g.Issue("d1c1s", 0)
	req, _ := http.NewRequest(http.MethodPost, d.WebRTCURL, strings.NewReader("v=0\r\n"))
	req.Host = "attacker.example:80"
	req.Header.Set("Authorization", "Bearer "+d.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("host check: %d", resp.StatusCode)
	}

	// Stream gone from go2rtc.
	e, _ := f.g.Issue("d9c9s", 0)
	if st, _, _ := post(t, e.WebRTCURL, e.Token, ""); st != http.StatusNotFound {
		t.Fatalf("missing stream: %d", st)
	}
	if _, err := f.g.Issue("../x", 0); err == nil {
		t.Fatal("bad stream name accepted")
	}
}

func TestGatewayPreflight(t *testing.T) {
	f := newGW(t)
	tk, _ := f.g.Issue("d1c1s", 0)
	pre := func(origin string) *http.Response {
		req, _ := http.NewRequest(http.MethodOptions, tk.WebRTCURL, nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		req.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	for _, o := range []string{"tauri://localhost", "http://tauri.localhost", "http://localhost:1420"} {
		r := pre(o)
		if r.StatusCode != http.StatusNoContent || r.Header.Get("Access-Control-Allow-Origin") != o ||
			!strings.Contains(r.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
			t.Errorf("%s: %d %v", o, r.StatusCode, r.Header)
		}
	}
	if r := pre("https://evil.example"); r.StatusCode != http.StatusForbidden || r.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("evil preflight: %d", r.StatusCode)
	}
	if r := pre("https://tauri.localhost"); r.StatusCode != http.StatusForbidden {
		t.Errorf("https tauri origin is not on the list: %d", r.StatusCode)
	}
}

func TestGatewayMSE(t *testing.T) {
	f := newGW(t)
	tk, _ := f.g.Issue("d1c1s", 0)
	path := strings.TrimPrefix(tk.MSEURL, "ws://"+f.g.Addr())

	if _, st, _ := dialWS(f.g.Addr(), path+"?token=wrong", "tauri://localhost"); st != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", st)
	}
	if _, st, _ := dialWS(f.g.Addr(), path+"?token="+tk.Token, "http://evil.example"); st != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", st)
	}
	ws, st, err := dialWS(f.g.Addr(), path+"?token="+tk.Token, "tauri://localhost")
	if err != nil || ws == nil {
		t.Fatalf("dial: %d %v", st, err)
	}
	defer ws.close()

	// The fake echoes raw bytes, so our masked frame comes back as is:
	// the proxy carries it untouched.
	if err := ws.writeText(`{"type":"mse"}`); err != nil {
		t.Fatal(err)
	}
	ws.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	var h [2]byte
	if _, err := io.ReadFull(ws.br, h[:]); err != nil || h[0] != 0x81 {
		t.Fatalf("echo: %v %x", err, h)
	}

	f.api.mu.Lock()
	q, hdr := f.api.wsQuery[0], f.api.wsHdr[0]
	f.api.mu.Unlock()
	if q.Get("src") != "d1c1s" || q.Has("token") {
		t.Fatalf("upstream query %v", q)
	}
	if hdr.Get("Origin") != "" {
		t.Fatal("Origin forwarded to go2rtc")
	}

	if _, st, _ := dialWS(f.g.Addr(), path+"?token="+tk.Token, ""); st != http.StatusUnauthorized {
		t.Fatalf("reuse: %d", st)
	}

	// Close ends the proxied connection.
	f.g.Close(tk.TrackID)
	ws.c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 64)
	for {
		_, err := ws.br.Read(buf)
		if err == nil {
			continue
		}
		if ne, ok := err.(net.Error); ok && ne.Timeout() {
			t.Fatal("connection still open after Close")
		}
		break
	}
}

func TestGatewayNotRunning(t *testing.T) {
	g, err := NewGateway(&fakeUpstream{}, GatewayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Shutdown(context.Background())
	tk, _ := g.Issue("d1c1s", 0)
	if st, _, _ := post(t, tk.WebRTCURL, tk.Token, ""); st != http.StatusServiceUnavailable {
		t.Fatalf("status %d", st)
	}
}

func TestGatewayServesRecordingFiles(t *testing.T) {
	g, err := NewGateway(&fakeUpstream{}, GatewayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Shutdown(context.Background())
	p := filepath.Join(t.TempDir(), "a.mp4")
	if err := os.WriteFile(p, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := g.ServeFile("relative.mp4", 0); err == nil {
		t.Fatal("a relative path was accepted")
	}
	u, err := g.ServeFile(p, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	get := func(url, rng string) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	// Reusable within its lifetime, with Range for seeking.
	for range 2 {
		if st, body := get(u, "bytes=2-4"); st != http.StatusPartialContent || body != "234" {
			t.Fatalf("range: %d %q", st, body)
		}
	}
	if st, _ := get(u+"x", ""); st != http.StatusForbidden {
		t.Fatalf("wrong token: %d", st)
	}
}

// --- Sidecar with a fake go2rtc (this test binary) ---

func fakeSidecar(t *testing.T) *Sidecar {
	t.Helper()
	t.Setenv("STREAM_FAKE_GO2RTC", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuf{}
	s := NewSidecar(Options{Binary: exe, Dir: t.TempDir(), Logger: newTestLogger(logs), MinBackoff: 50 * time.Millisecond, MaxBackoff: 200 * time.Millisecond})
	t.Cleanup(func() {
		s.Stop()
		if strings.Contains(logs.String(), "secret") {
			t.Errorf("credentials reached the log: %s", logs.String())
		}
	})
	return s
}

func TestSidecarLifecycle(t *testing.T) {
	s := fakeSidecar(t)
	ctx := context.Background()
	if err := s.Ensure(ctx, "d1c1m", "rtsp://u:p@192.0.2.1/x"); err != ErrNotRunning {
		t.Fatalf("before start: %v", err)
	}
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	ep, err := s.Endpoint()
	if err != nil {
		t.Fatal(err)
	}
	api := newAPIClient(ep)
	list, err := api.list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := list["d1c1m"]; !ok {
		t.Fatal("stream ensured before start was not added on start")
	}
	if err := s.Ensure(ctx, "d1c2s", "rtsp://u:p@192.0.2.1/y"); err != nil {
		t.Fatal(err)
	}
	if err := s.Ensure(ctx, "d1c3s", "exec:rm -rf /"); err == nil {
		t.Fatal("exec source accepted")
	}
	codec, err := s.Codec(ctx, "d1c2s")
	if err != nil || codec != "h264" {
		t.Fatalf("codec %q %v", codec, err)
	}
	if _, err := s.Codec(ctx, "d9c9s"); err != ErrNotFound {
		t.Fatalf("missing stream: %v", err)
	}
	if err := s.Remove(ctx, "d1c1m"); err != nil {
		t.Fatal(err)
	}

	// Kill go2rtc: the Sidecar restarts it on the same ports, with new
	// credentials, and re-adds the active streams.
	pid := s.pid()
	p, _ := os.FindProcess(pid)
	p.Kill()
	deadline := time.Now().Add(5 * time.Second)
	var ep2 Endpoint
	for {
		if s.pid() != 0 && s.pid() != pid {
			ep2, _ = s.Endpoint()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not restarted")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ep2.APIURL != ep.APIURL || ep2.WebRTCAddr != ep.WebRTCAddr {
		t.Errorf("ports changed across restart: %s -> %s", ep.APIURL, ep2.APIURL)
	}
	if ep2.Password == ep.Password {
		t.Error("credentials not rotated")
	}
	list, err = newAPIClient(ep2).list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := list["d1c2s"]; !ok || len(list) != 1 {
		t.Fatalf("after restart streams = %v", list)
	}
	// Old credentials are dead.
	if _, err := newAPIClient(Endpoint{APIURL: ep2.APIURL, Username: ep.Username, Password: ep.Password}).list(ctx); err == nil {
		t.Fatal("old credentials still accepted")
	}

	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Endpoint(); err != ErrNotRunning {
		t.Fatal("endpoint after stop")
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
}

func TestSidecarStartFails(t *testing.T) {
	s := fakeSidecar(t)
	t.Setenv("STREAM_FAKE_FAIL", "1")
	if err := s.Start(context.Background()); err == nil {
		t.Fatal("start succeeded with a failing binary")
	}
	s2 := NewSidecar(Options{Binary: "/nonexistent/go2rtc"})
	if err := s2.Start(context.Background()); err == nil {
		t.Fatal("start succeeded without a binary")
	}
	s2.Stop()
	s3 := NewSidecar(Options{Binary: "/nonexistent/go2rtc"})
	s3.Stop() // stop before start returns
	s3.Stop()
}
