package stream

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// realBinary is the fetched go2rtc for this platform, or "" (test skipped).
// Fetch it with: go -C scripts/fetch-go2rtc run .
func realBinary(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test")
	}
	name := "go2rtc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p, _ := filepath.Abs(filepath.Join("..", "..", "third_party", "bin", runtime.GOOS+"_"+runtime.GOARCH, name))
	if _, err := os.Stat(p); err != nil {
		t.Skipf("go2rtc binary not found at %s; run: go -C scripts/fetch-go2rtc run .", p)
	}
	return p
}

// mediaServer serves the test patterns as endless raw Annex B streams, one
// loop per second, like a camera's HTTP stream.
func mediaServer(t *testing.T) *httptest.Server {
	t.Helper()
	files := map[string][]byte{}
	for _, n := range []string{"testsrc.h264", "testsrc.h265"} {
		b, err := os.ReadFile(filepath.Join("testdata", n))
		if err != nil {
			t.Fatal(err)
		}
		files["/"+n] = b
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		for {
			if _, err := w.Write(b); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
			}
		}
	}))
	t.Cleanup(srv.CloseClientConnections)
	t.Cleanup(srv.Close)
	return srv
}

func startReal(t *testing.T, bin string) (*Sidecar, string, *logBuf) {
	t.Helper()
	dir := t.TempDir()
	logs := &logBuf{}
	s := NewSidecar(Options{Binary: bin, Dir: dir, Logger: newTestLogger(logs)})
	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("start: %v\n%s", err, logs.String())
	}
	t.Cleanup(func() { s.Stop() })
	return s, dir, logs
}

func TestIntegrationGo2rtc(t *testing.T) {
	bin := realBinary(t)
	media := mediaServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	core, coreDir, coreLogs := startReal(t, bin)
	ep, _ := core.Endpoint()

	// The API refuses unauthenticated loopback clients (local_auth) and
	// serves nothing outside allow_paths.
	for _, c := range []struct {
		path string
		auth bool
		want int
	}{
		{"/api/streams", false, http.StatusUnauthorized},
		{"/api/config", true, http.StatusNotFound},
		{"/api/exit", true, http.StatusNotFound},
		{"/onvif/device_service", true, http.StatusNotFound},
		{"/", true, http.StatusNotFound},
	} {
		req, _ := http.NewRequest(http.MethodGet, ep.APIURL+c.path, nil)
		if c.auth {
			req.SetBasicAuth(ep.Username, ep.Password)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: status %d, want %d", c.path, resp.StatusCode, c.want)
		}
	}

	// A source with credentials, to check they never reach disk or logs.
	if err := core.Ensure(ctx, "d1c1s", "rtsp://admin:hunter2@127.0.0.1:1/x"); err != nil {
		t.Fatal(err)
	}
	if err := core.Ensure(ctx, "t264", media.URL+"/testsrc.h264"); err != nil {
		t.Fatal(err)
	}
	if err := core.Ensure(ctx, "t265", media.URL+"/testsrc.h265"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"t264": "h264", "t265": "h265"} {
		got, err := core.Codec(ctx, name)
		if err != nil || got != want {
			t.Fatalf("Codec(%s) = %q, %v; want %q", name, got, err, want)
		}
	}

	gw, err := NewGateway(core, GatewayOptions{Logger: newTestLogger(coreLogs)})
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Shutdown(context.Background())

	t.Run("MSE", func(t *testing.T) {
		tk, _ := gw.Issue("t265", 0)
		path := strings.TrimPrefix(tk.MSEURL, "ws://"+gw.Addr()) + "?token=" + tk.Token
		ws, st, err := dialWS(gw.Addr(), path, "tauri://localhost")
		if err != nil || ws == nil {
			t.Fatalf("dial: %d %v", st, err)
		}
		defer ws.close()
		ws.writeText(`{"type":"mse","value":"avc1.640029,hvc1.1.6.L153.B0,mp4a.40.2,opus"}`)
		ws.c.SetReadDeadline(time.Now().Add(10 * time.Second))
		var sawInit, sawData bool
		for !sawData {
			op, p, err := ws.readFrame()
			if err != nil {
				t.Fatalf("read: %v (init=%v)", err, sawInit)
			}
			switch op {
			case 1:
				var m struct{ Type, Value string }
				json.Unmarshal(p, &m)
				if m.Type == "error" {
					t.Fatalf("go2rtc: %s", m.Value)
				}
				if m.Type == "mse" {
					sawInit = strings.Contains(m.Value, "hvc1")
				}
			case 2:
				sawData = true
			}
		}
		if !sawInit {
			t.Fatal("no HEVC MSE init message")
		}
		// MSE only: go2rtc has no socket off loopback at all.
		checkSockets(t, core.pid(), false)
		checkNoFilesWritten(t, core.pid())
		gw.Close(tk.TrackID)
		ws.c.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			if _, _, err := ws.readFrame(); err != nil {
				if strings.Contains(err.Error(), "timeout") {
					t.Fatal("MSE session still open after Close")
				}
				break
			}
		}
	})

	t.Run("WebRTC", func(t *testing.T) {
		// A second go2rtc plays the WebRTC client: its WHEP client POSTs the
		// offer through a shim that adds the Bearer token, as the webview does.
		viewer, _, _ := startReal(t, bin)
		tk, _ := gw.Issue("t264", 0)
		shim := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			req, _ := http.NewRequest(http.MethodPost, tk.WebRTCURL, r.Body)
			req.Header.Set("Content-Type", r.Header.Get("Content-Type"))
			req.Header.Set("Authorization", "Bearer "+tk.Token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			w.WriteHeader(resp.StatusCode)
			io.Copy(w, resp.Body)
		}))
		defer shim.Close()
		vep, _ := viewer.Endpoint()
		vapi := newAPIClient(vep)
		if err := vapi.put(ctx, "view", "webrtc:"+shim.URL+"/whep"); err != nil {
			t.Fatal(err)
		}
		// Pull MSE from the viewer: data arriving there crossed
		// go2rtc -> relay -> viewer over WebRTC.
		auth := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(vep.Username+":"+vep.Password))
		vaddr := strings.TrimPrefix(vep.APIURL, "http://")
		ws, st, err := dialWS(vaddr, "/api/ws?src=view", "", auth)
		if err != nil || ws == nil {
			t.Fatalf("viewer ws: %d %v", st, err)
		}
		defer ws.close()
		ws.writeText(`{"type":"mse","value":"avc1.640029,mp4a.40.2,opus"}`)
		ws.c.SetReadDeadline(time.Now().Add(15 * time.Second))
		got := 0
		for got < 3 {
			op, p, err := ws.readFrame()
			if err != nil {
				t.Fatalf("no media through WebRTC: %v (frames %d)", err, got)
			}
			if op == 1 && bytes.Contains(p, []byte(`"error"`)) {
				t.Fatalf("viewer: %s", p)
			}
			if op == 2 {
				got++
			}
		}
		if n := gw.relay.flowCount(tk.TrackID); n == 0 {
			t.Fatal("WebRTC did not go through the relay")
		}

		// While a WebRTC session is live, go2rtc listens only on 127.0.0.1,
		// except for the mDNS sockets pion opens per PeerConnection (see
		// docs/reference/media.md). The viewer is test scaffolding: go2rtc's
		// WebRTC client side is not filtered, so it is not checked.
		checkSockets(t, core.pid(), true)
		checkNoFilesWritten(t, core.pid())

		gw.Close(tk.TrackID)
		if gw.relay.flowCount(tk.TrackID) != 0 {
			t.Fatal("relay flow survives Close")
		}
		// Media stops: after draining what was in flight, nothing more comes.
		ws.c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
		for {
			if _, _, err := ws.readFrame(); err != nil {
				break
			}
		}
		ws.c.SetReadDeadline(time.Now().Add(3 * time.Second))
		for {
			op, _, err := ws.readFrame()
			if err != nil {
				break
			}
			if op == 2 {
				t.Fatal("media still flowing after Close")
			}
		}

		// go2rtc has no API to drop a WHEP consumer: it notices when ICE
		// consent fails and closes the PeerConnection, and with it the mDNS
		// sockets. Slow (~30 s), so opt-in.
		if os.Getenv("STREAM_SLOW") == "" {
			return
		}
		start := time.Now()
		for {
			n := 0
			for _, l := range lsofLines(t, "-a", "-p", strconv.Itoa(core.pid()), "-i", "UDP") {
				if strings.Contains(l, "*:") {
					n++
				}
			}
			if n == 0 {
				t.Logf("go2rtc closed the session %v after Close", time.Since(start).Round(time.Second))
				break
			}
			if time.Since(start) > 60*time.Second {
				t.Fatal("go2rtc kept the WebRTC session open 60 s after Close")
			}
			time.Sleep(time.Second)
		}
	})

	assertEmptyDir(t, coreDir)
	if strings.Contains(coreLogs.String(), "hunter2") || strings.Contains(coreLogs.String(), ep.Password) {
		t.Fatal("secret in logs")
	}
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 0 {
		t.Fatalf("go2rtc wrote to its working dir: %v", ents)
	}
}

// lsofLines lists a process's open files, or skips when lsof is missing.
func lsofLines(t *testing.T, args ...string) []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Log("socket check: use Resource Monitor / Get-NetUDPEndpoint on Windows")
		return nil
	}
	lsof, err := exec.LookPath("lsof")
	if err != nil {
		t.Log("lsof not found: socket check skipped")
		return nil
	}
	out, _ := exec.Command(lsof, append([]string{"-nP"}, args...)...).Output()
	return strings.Split(strings.TrimSpace(string(out)), "\n")
}

// checkSockets fails on any socket of pid not on 127.0.0.1. With mdns, the
// wildcard UDP sockets of pion's mDNS querier (0.0.0.0:5353 and its unicast
// v4/v6 sockets) are tolerated and logged; nothing bound to a LAN address
// and no TCP socket off loopback is.
func checkSockets(t *testing.T, pid int, mdns bool) {
	t.Helper()
	lines := lsofLines(t, "-a", "-p", strconv.Itoa(pid), "-i")
	if len(lines) < 2 {
		return
	}
	for _, l := range lines[1:] {
		f := strings.Fields(l)
		// NAME is "addr", "addr->peer" or "addr (STATE)".
		name := f[len(f)-1]
		if strings.HasPrefix(name, "(") {
			name = f[len(f)-2]
		}
		if mdns && f[len(f)-2] == "UDP" && strings.HasPrefix(name, "*:") {
			t.Logf("pid %d: mDNS wildcard socket (known, pion QueryOnly): %s", pid, name)
			continue
		}
		for _, a := range strings.Split(name, "->") {
			if !strings.HasPrefix(a, "127.0.0.1:") {
				t.Errorf("pid %d has a non-loopback socket: %s", pid, l)
			}
		}
	}
}

// checkNoFilesWritten fails on any regular file the process holds open
// other than its own executable and system libraries.
func checkNoFilesWritten(t *testing.T, pid int) {
	t.Helper()
	lines := lsofLines(t, "-a", "-p", strconv.Itoa(pid))
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) < 5 || f[4] != "REG" {
			continue
		}
		fd := f[3]
		if fd == "txt" || fd == "cwd" || fd == "rtd" || strings.HasPrefix(fd, "mem") {
			continue
		}
		t.Errorf("pid %d holds a regular file open: %s", pid, l)
	}
}
