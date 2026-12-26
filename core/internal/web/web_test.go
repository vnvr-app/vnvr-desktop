package web

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

const password = "correct horse battery"

type env struct {
	t     *testing.T
	s     *Server
	dir   string
	media string
	url   string
	c     *http.Client
	audit []string
}

func start(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	e := &env{t: t, dir: filepath.Join(root, "data"), media: filepath.Join(root, "media")}
	for _, d := range []string{e.dir, e.media} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	srv := rpc.NewServer(rpc.ServerOptions{Token: "local-token"})
	ok := func(_ context.Context, x *rpc.Session, _ json.RawMessage) (any, error) {
		return map[string]any{"actor": x.Actor().Kind, "remote": x.Remote(),
			"mseUrl": "ws://127.0.0.1:1234/mse/abc", "webrtcUrl": "http://127.0.0.1:1234/webrtc/abc"}, nil
	}
	for _, m := range []string{"devices.list", "devices.exportQr", "ai.lab.open", "recording.config.set", "site.handover.build", "not.listed", "settings.set", "backup.set", "devices.config.set"} {
		srv.Handle(m, ok)
	}
	srv.Handle("devices.update", func(_ context.Context, x *rpc.Session, _ json.RawMessage) (any, error) {
		return map[string]any{}, x.Confirm("devices.update")
	})
	s, err := New(Options{Addr: "127.0.0.1:0", DataDir: e.dir, RPC: srv, MediaAddr: "127.0.0.1:1234", Roots: []string{e.media},
		Assets: fstest.MapFS{"index.html": {Data: []byte("<title>VNVR</title>")}},
		Audit: func(_ context.Context, _ rpc.Actor, kind, _ string, _ map[string]any) {
			e.audit = append(e.audit, kind)
		}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close(); s.Close() })
	jar, _ := cookiejar.New(nil)
	e.s, e.url = s, "https://"+s.Addr()
	e.c = &http.Client{Jar: jar, Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	return e
}

func (e *env) post(path string, body any, mod ...func(*http.Request)) (int, string) {
	e.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, e.url+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", e.url)
	for _, m := range mod {
		m(req)
	}
	res, err := e.c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

func (e *env) get(path string, mod ...func(*http.Request)) (*http.Response, string) {
	e.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, e.url+path, nil)
	for _, m := range mod {
		m(req)
	}
	res, err := e.c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res, string(out)
}

func (e *env) setUp() {
	e.t.Helper()
	code, err := e.s.auth.setupCode()
	if err != nil {
		e.t.Fatal(err)
	}
	if st, out := e.post("/api/setup", map[string]string{"code": strings.ToLower(code), "password": password}); st != 200 {
		e.t.Fatal(st, out)
	}
}

func TestSetupAndSignIn(t *testing.T) {
	e := start(t)
	if _, out := e.get("/api/status"); !strings.Contains(out, `"setup":true`) || strings.Contains(out, "roots") {
		t.Fatal(out)
	}
	if st, _ := e.post("/api/setup", map[string]string{"code": "AAAA-BBBB-CCCC", "password": password}); st != 403 {
		t.Fatal("wrong code accepted", st)
	}
	code, _ := e.s.auth.setupCode()
	if st, _ := e.post("/api/setup", map[string]string{"code": code, "password": "short"}); st != 400 {
		t.Fatal("weak password accepted", st)
	}
	e.setUp()
	if st, _ := e.post("/api/setup", map[string]string{"code": code, "password": password + "2"}); st != 409 {
		t.Fatal("second setup", st)
	}
	_, out := e.get("/api/status")
	if !strings.Contains(out, `"signedIn":true`) {
		t.Fatal(out)
	}
	e.post("/api/logout", struct{}{})
	if _, out := e.get("/api/status"); !strings.Contains(out, `"signedIn":false`) {
		t.Fatal(out)
	}
	res, _ := e.get("/rpc")
	if res.StatusCode != 401 {
		t.Fatal("socket without a session", res.StatusCode)
	}
	if st, _ := e.post("/api/login", map[string]string{"password": password}); st != 200 {
		t.Fatal(st)
	}
	b, err := os.ReadFile(filepath.Join(e.dir, "web", passwordFile))
	if err != nil || strings.Contains(string(b), password) {
		t.Fatal("password file", err)
	}
}

func TestLockout(t *testing.T) {
	e := start(t)
	e.setUp()
	for range 5 {
		if st, _ := e.post("/api/login", map[string]string{"password": "wrong password"}); st != 403 {
			t.Fatal(st)
		}
	}
	if st, _ := e.post("/api/login", map[string]string{"password": password}); st != 429 {
		t.Fatal("not locked", st)
	}
}

func TestGuard(t *testing.T) {
	e := start(t)
	res, _ := e.get("/", func(r *http.Request) { r.Host = "evil.example" })
	if res.StatusCode != 403 {
		t.Fatal("unknown host", res.StatusCode)
	}
	if res, out := e.get("/"); res.StatusCode != 200 || !strings.Contains(out, "VNVR") || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatal(res.StatusCode)
	}
	if st, _ := e.post("/api/login", struct{}{}, func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }); st != 403 {
		t.Fatal("foreign origin", st)
	}
	if st, _ := e.post("/api/login", struct{}{}, func(r *http.Request) { r.Header.Del("Origin") }); st != 403 {
		t.Fatal("no origin", st)
	}
	if st, _ := e.post("/api/login", struct{}{}, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }); st != 403 {
		t.Fatal("form post", st)
	}
	s := e.s
	for addr, want := range map[string]bool{"192.168.1.2": true, "10.0.0.1": true, "fd00::1": true, "127.0.0.1": true, "8.8.8.8": false, "100.64.1.1": false} {
		if s.allowedClient(netip.MustParseAddr(addr)) != want {
			t.Error(addr, "allowed =", !want)
		}
	}
	// X-Forwarded-For counts only from a trusted proxy.
	r := &http.Request{RemoteAddr: "8.8.8.8:1", Header: http.Header{"X-Forwarded-For": {"192.168.1.2"}}}
	if _, client, proxied := s.clientAddr(r); proxied || client.String() != "8.8.8.8" {
		t.Fatal(client, proxied)
	}
	s.o.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.5/32")}
	r = &http.Request{RemoteAddr: "10.0.0.5:1", Header: http.Header{"X-Forwarded-For": {"192.168.1.9, 8.8.4.4"}}}
	if _, client, _ := s.clientAddr(r); client.String() != "8.8.4.4" {
		t.Fatal("first hop believed", client)
	}
}

type ws struct {
	t *testing.T
	c *websocket.Conn
	n int
}

func (e *env) socket() *ws {
	e.t.Helper()
	h := http.Header{"Origin": {e.url}}
	c, _, err := websocket.Dial(context.Background(), "wss://"+e.s.Addr()+"/rpc", &websocket.DialOptions{HTTPClient: e.c, HTTPHeader: h})
	if err != nil {
		e.t.Fatal(err)
	}
	w := &ws{t: e.t, c: c}
	e.t.Cleanup(func() { c.CloseNow() })
	w.call("hello", map[string]any{"proto": 1})
	return w
}

func (w *ws) call(method string, params any) (string, int) {
	w.t.Helper()
	w.n++
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": w.n, "method": method, "params": params})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.c.Write(ctx, websocket.MessageText, append(b, '\n')); err != nil {
		w.t.Fatal(err)
	}
	_, out, err := w.c.Read(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	var r struct {
		Result json.RawMessage
		Error  *rpc.Error
	}
	if err := json.Unmarshal(out, &r); err != nil {
		w.t.Fatal(err)
	}
	if r.Error != nil {
		return r.Error.Message, r.Error.Code
	}
	return string(r.Result), 0
}

func TestSocket(t *testing.T) {
	e := start(t)
	e.setUp()
	w := e.socket()

	out, code := w.call("devices.list", nil)
	if code != 0 || !strings.Contains(out, `"actor":"web"`) || !strings.Contains(out, `"remote":false`) ||
		!strings.Contains(out, `"mseUrl":"/media/mse/abc"`) || !strings.Contains(out, `"webrtcUrl":""`) {
		t.Fatal(code, out)
	}
	if _, code := w.call("ai.lab.open", map[string]any{"path": "/etc/passwd"}); code != rpc.CodeInvalid {
		t.Fatal("any file of the server", code)
	}
	for _, m := range []string{"not.listed"} {
		if _, code := w.call(m, nil); code != rpc.CodeForbidden {
			t.Fatal(m, code)
		}
	}
	// A confirmation is good for one call of one method.
	if _, code := w.call("devices.exportQr", nil); code != rpc.CodeConfirm {
		t.Fatal(code)
	}
	if st, _ := e.post("/api/confirm", map[string]string{"password": "wrong password", "method": "devices.exportQr"}); st != 403 {
		t.Fatal(st)
	}
	if _, code := w.call("devices.exportQr", nil); code != rpc.CodeConfirm {
		t.Fatal(code)
	}
	if st, out := e.post("/api/confirm", map[string]string{"password": password, "method": "devices.exportQr"}); st != 200 {
		t.Fatal(st, out)
	}
	if _, code := w.call("devices.exportQr", nil); code != 0 {
		t.Fatal(code)
	}
	if _, code := w.call("devices.exportQr", nil); code != rpc.CodeConfirm {
		t.Fatal("confirmation used twice", code)
	}
	if _, code := w.call("site.handover.build", map[string]any{"WithPassword": true}); code != rpc.CodeConfirm {
		t.Fatal("passwords left without asking", code)
	}
	if _, code := w.call("site.handover.build", map[string]any{"withPassword": false}); code != 0 {
		t.Fatal(code)
	}
	if _, code := w.call("recording.config.set", map[string]any{"dir": e.dir}); code != rpc.CodeInvalid {
		t.Fatal("folder outside the roots", code)
	}
	if _, code := w.call("recording.config.set", map[string]any{"DIR": "/etc"}); code != rpc.CodeInvalid {
		t.Fatal("folder outside the roots", code)
	}
	if _, code := w.call("recording.config.set", map[string]any{"dir": filepath.Join(e.media, "new")}); code != 0 {
		t.Fatal(code)
	}
	// Signing out ends the socket's calls at once.
	e.post("/api/logout", struct{}{})
	if _, code := w.call("devices.list", nil); code != rpc.CodeUnauthorized {
		t.Fatal(code)
	}
}

func TestSocketNeedsOrigin(t *testing.T) {
	e := start(t)
	e.setUp()
	for _, origin := range []string{"", "https://evil.example"} {
		h := http.Header{}
		if origin != "" {
			h.Set("Origin", origin)
		}
		c, _, err := websocket.Dial(context.Background(), "wss://"+e.s.Addr()+"/rpc", &websocket.DialOptions{HTTPClient: e.c, HTTPHeader: h})
		if err == nil {
			c.CloseNow()
			t.Fatal("accepted origin", origin)
		}
	}
}

func TestDownload(t *testing.T) {
	e := start(t)
	e.setUp()
	clip := filepath.Join(e.media, "clip.mp4")
	book := filepath.Join(e.media, "site.vnvrbak")
	secret := filepath.Join(e.dir, "secret")
	for _, p := range []string{clip, book, secret} {
		if err := os.WriteFile(p, []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Windows lets only some accounts make links.
	if err := os.Symlink(secret, filepath.Join(e.media, "link")); err != nil && runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	if res, out := e.get("/files?path=" + url.QueryEscape(clip)); res.StatusCode != 200 || out != "data" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Fatal(res.StatusCode, out)
	}
	for _, p := range []string{secret, filepath.Join(e.media, "link"), e.media + "/../data/secret", "clip.mp4", e.media} {
		if res, _ := e.get("/files?path=" + url.QueryEscape(p)); res.StatusCode == 200 {
			t.Error("served", p)
		}
	}
	if res, _ := e.get("/files?path=" + url.QueryEscape(book)); res.StatusCode != 403 {
		t.Fatal("backup without the password", res.StatusCode)
	}
	e.post("/api/confirm", map[string]string{"password": password, "method": downloadMethod})
	if res, _ := e.get("/files?path=" + url.QueryEscape(book)); res.StatusCode != 200 {
		t.Fatal(res.StatusCode)
	}
}

func TestResetSignsOut(t *testing.T) {
	e := start(t)
	e.setUp()
	code, err := Reset(e.dir)
	if err != nil || code == "" {
		t.Fatal(err)
	}
	_, out := e.get("/api/status")
	if !strings.Contains(out, `"setup":true`) || !strings.Contains(out, `"signedIn":false`) {
		t.Fatal(out)
	}
}

func TestRootHoldingDataRefused(t *testing.T) {
	root := t.TempDir()
	if _, err := New(Options{Addr: "127.0.0.1:0", DataDir: filepath.Join(root, "data"), Roots: []string{root}}); err == nil {
		t.Fatal("accepted")
	}
}

// A stranger's guesses must not keep the owner out.
func TestLockoutSparesTheOwner(t *testing.T) {
	e := start(t)
	e.setUp()
	now := time.Now()
	e.s.auth.now = func() time.Time { return now }
	if _, err := e.s.auth.check("192.168.1.2", password); err != nil {
		t.Fatal(err)
	}
	for i := range 60 {
		done, err := e.s.auth.attempt(fmt.Sprintf("192.168.2.%d", i))
		if err == nil {
			done(false)
		}
	}
	if _, err := e.s.auth.attempt("192.168.3.1"); err != errLocked {
		t.Fatal("strangers not stopped", err)
	}
	stored := len(e.s.auth.fails)
	_, _ = e.s.auth.attempt("192.168.3.2")
	if len(e.s.auth.fails) != stored {
		t.Fatal("a locked server still grows")
	}
	if _, err := e.s.auth.check("192.168.1.2", password); err != nil {
		t.Fatal("owner locked out", err)
	}
	if source("fd00::1") != source("fd00::2") || source("192.168.1.1") == source("192.168.1.2") {
		t.Fatal("source")
	}
}

func TestWhatTheBrowserMayWrite(t *testing.T) {
	e := start(t)
	e.setUp()
	w := e.socket()
	for _, key := range []string{"rec.config", "ai.plugins", "ai.detector", "ai.channel.x.1"} {
		if _, code := w.call("settings.set", map[string]any{"KEY": key, "value": "x"}); code != rpc.CodeForbidden {
			t.Error("settings.set", key, code)
		}
	}
	for _, key := range []string{"ui.theme", "audit.retentionDays"} {
		if _, code := w.call("settings.set", map[string]any{"key": key, "value": "x"}); code != 0 {
			t.Error("settings.set", key, code)
		}
	}
	// The folder of backup.set is inside its config.
	e.post("/api/confirm", map[string]string{"password": password, "method": "backup.set"})
	if _, code := w.call("backup.set", map[string]any{"config": map[string]any{"folder": "/etc"}}); code != rpc.CodeInvalid {
		t.Fatal("backups outside the roots", code)
	}
	// A handler that asks takes the same confirmation.
	if _, code := w.call("devices.update", nil); code != rpc.CodeConfirm {
		t.Fatal(code)
	}
	if st, out := e.post("/api/confirm", map[string]string{"password": password, "method": "devices.update"}); st != 200 {
		t.Fatal(st, out)
	}
	if _, code := w.call("devices.update", nil); code != 0 {
		t.Fatal(code)
	}
	if _, code := w.call("devices.config.set", map[string]any{"Section": "network"}); code != rpc.CodeConfirm {
		t.Fatal("address change", code)
	}
}

// A player ends when its session does.
func TestMediaEndsAtSignOut(t *testing.T) {
	e := start(t)
	media := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("frame"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer media.Close()
	e.s.o.MediaAddr = strings.TrimPrefix(media.URL, "http://")
	e.setUp()
	res, err := e.c.Get(e.url + "/media/file/abc")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	e.post("/api/logout", struct{}{})
	done := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, res.Body); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * mediaCheck):
		t.Fatal("still playing after sign-out")
	}
}

// A key given twice must not make the folder check read something else than
// the handler does.
func TestPathsReadAsTheHandlerDoes(t *testing.T) {
	roots := []string{t.TempDir()}
	for method, params := range map[string]string{
		"ai.lab.open":          `{"path":"/etc/a.mp4","Path":null}`,
		"backup.inspect":       `{"path":"/etc/a","PATH":null}`,
		"backup.restore":       `{"path":"/etc/a","Path":null}`,
		"ai.detectors.addPack": `{"path":"/etc/a","Path":null}`,
		"backup.set":           `{"config":{"folder":"/etc","Folder":null}}`,
	} {
		if checkPaths(roots, method, json.RawMessage(params)) == nil {
			t.Error(method, params)
		}
	}
}

// A request body that never comes does not keep its connection.
func TestEndlessBody(t *testing.T) {
	was := bodyTimeout
	bodyTimeout = 200 * time.Millisecond
	t.Cleanup(func() { bodyTimeout = was })
	e := start(t)
	for _, line := range []string{"GET /health", "POST /api/logout"} {
		c, err := tls.Dial("tcp", e.s.Addr(), &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(c, "%s HTTP/1.1\r\nHost: localhost\r\nOrigin: https://localhost\r\nContent-Type: application/json\r\nContent-Length: 1000\r\n\r\n", line)
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := io.Copy(io.Discard, c); errors.Is(err, os.ErrDeadlineExceeded) {
			t.Error("still open:", line)
		}
		c.Close()
	}
}

func TestRejectingAPairingAsksNothing(t *testing.T) {
	if needsConfirm("hub.pair.confirm", json.RawMessage(`{"accept":false}`)) || !needsConfirm("hub.pair.confirm", json.RawMessage(`{"Accept":true}`)) {
		t.Fatal("hub.pair.confirm")
	}
}

func TestUploadBackup(t *testing.T) {
	e := start(t)
	send := func(name, kind string) (int, string) {
		return e.post("/api/upload?name="+url.QueryEscape(name), "data", func(r *http.Request) { r.Header.Set("Content-Type", kind) })
	}
	if st, _ := send("a.vnvrbak", uploadType); st != 401 {
		t.Fatal("upload without a session", st)
	}
	e.setUp()
	for _, name := range []string{"a.txt", "", ".vnvrbak", "../.x.vnvrbak"} {
		if st, _ := send(name, uploadType); st != 400 {
			t.Error("accepted", name, st)
		}
	}
	if st, _ := send("a.vnvrbak", "text/plain"); st != 403 {
		t.Fatal("form upload", st)
	}
	for i := range 5 {
		st, out := send(fmt.Sprintf("../../%d.vnvrbak", i), uploadType)
		var sent struct{ Path string }
		if err := json.Unmarshal([]byte(out), &sent); err != nil || st != 200 || filepath.Dir(sent.Path) != filepath.Join(e.media, uploadsDir) {
			t.Fatal(st, out, err)
		}
	}
	own := filepath.Join(e.media, uploadsDir, "vnvr-backup-mine.vnvrbak")
	if err := os.WriteFile(own, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, out := send("6.vnvrbak", uploadType); st != 200 {
		t.Fatal(st, out)
	}
	if _, err := os.Stat(own); err != nil {
		t.Fatal("removed a file that was not uploaded", err)
	}
	entries, err := os.ReadDir(filepath.Join(e.media, uploadsDir))
	if err != nil || len(entries) != keptUploads+1 {
		t.Fatal(len(entries), err)
	}
}
