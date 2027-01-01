package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/outage"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// TestOutagesEndToEnd runs the whole core (real drivers, real time) against a
// made-up recorder on this computer and reads the messages a webhook gets:
// one camera lost and back, then the whole recorder lost, VNVR restarted in
// the middle, and the recorder back; last a refused login. About 15 minutes:
//
//	VNVR_OUTAGES_E2E=1 VNVR_GO2RTC=path go test ./cmd/vnvr-core -run OutagesEndToEnd -v -timeout 30m
func TestOutagesEndToEnd(t *testing.T) {
	if os.Getenv("VNVR_OUTAGES_E2E") == "" {
		t.Skip("set VNVR_OUTAGES_E2E=1 and VNVR_GO2RTC")
	}
	nvr := &fakeNVR{t: t}
	nvr.up()
	defer nvr.down()
	host, port, _ := net.SplitHostPort(nvr.addr)

	got := make(chan notify.WebhookPayload, 50)
	hook, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hook.Close()
	go func() {
		_ = http.Serve(hook, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			var p notify.WebhookPayload
			if json.Unmarshal(b, &p) == nil {
				t.Logf("%s message: %s", time.Now().Format(time.TimeOnly), strings.ReplaceAll(p.Text, "\n", " | "))
				got <- p
			}
		}))
	}()
	expect := func(what, state string, items int) notify.WebhookPayload {
		t.Helper()
		select {
		case p := <-got:
			if p.Type != "vnvr.outage" || p.Outage == nil || p.Outage.State != state || len(p.Outage.Items) != items {
				t.Fatalf("%s: got %+v %+v", what, p, p.Outage)
			}
			return p
		case <-time.After(5 * time.Minute):
			t.Fatalf("%s: no message", what)
		}
		return notify.WebhookPayload{}
	}
	silent := func(what string, d time.Duration) {
		t.Helper()
		select {
		case p := <-got:
			t.Fatalf("%s: unexpected message %q", what, p.Text)
		case <-time.After(d):
		}
	}

	dir := t.TempDir()
	call, stop := startCore(t, dir)
	var port16 int
	_, _ = fmt.Sscan(port, &port16)
	var added struct {
		Device struct {
			ID       string `json:"id"`
			Channels []any  `json:"channels"`
		} `json:"device"`
	}
	add := map[string]any{"host": host, "port": port16, "vendor": "hikvision", "username": "viewer", "password": "example-only", "name": "Shop"}
	if err := call(rpc.MethodDevicesAdd, add, &added); err != nil || len(added.Device.Channels) != 4 {
		t.Fatalf("add: %+v %v", added, err)
	}
	if err := call(rpc.MethodNotifyConfigSet, map[string]any{"webhook": map[string]any{"enabled": true, "url": "http://" + hook.Addr().String()}}, nil); err != nil {
		t.Fatal(err)
	}
	cfg := outage.Default()
	cfg.WaitSec, cfg.Send, cfg.To = 60, true, []outage.Target{{Account: notify.WebhookID}}
	if err := call("outages.config.set", cfg, nil); err != nil {
		t.Fatal(err)
	}
	silent("all is well", 95*time.Second)

	nvr.camera(3, false)
	if p := expect("camera lost", "lost", 1); p.Outage.Items[0].Kind != "camera" || p.Outage.Items[0].Channel != 3 {
		t.Fatalf("items %+v", p.Outage.Items)
	}
	nvr.camera(3, true)
	if p := expect("camera back", "back", 1); p.Outage.Items[0].End == nil {
		t.Fatal("no end")
	}

	nvr.down()
	if p := expect("recorder lost", "lost", 1); p.Outage.Items[0].Kind != "device" {
		t.Fatalf("items %+v", p.Outage.Items)
	}
	stop()
	call, stop = startCore(t, dir)
	silent("restarted while it is lost", 100*time.Second)
	nvr.up()
	if p := expect("recorder back", "back", 1); p.Outage.Items[0].Kind != "device" {
		t.Fatalf("items %+v", p.Outage.Items)
	}

	nvr.refuse()
	silent("refused login", 150*time.Second)
	if n := nvr.refusals(); n > 4 {
		t.Errorf("a refused login was tried %d times", n)
	} else {
		t.Logf("requests after the login was refused: %d", n)
	}
	var h struct {
		Items []map[string]any `json:"items"`
	}
	if err := call("outages.history", map[string]any{}, &h); err != nil {
		t.Fatal(err)
	}
	for _, i := range h.Items {
		t.Logf("history: %v", i)
	}
	stop()
}

func startCore(t *testing.T, dir string) (func(string, any, any) error, func()) {
	t.Helper()
	ready := make(chan struct{})
	c := config{DataDir: dir, Go2rtc: os.Getenv("VNVR_GO2RTC"), AI: "off", MediaDir: dir, fileVault: true,
		PipeName: fmt.Sprintf("vnvr-core-outages-%d", time.Now().UnixNano()), ready: func() { close(ready) }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, c, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	}()
	select {
	case <-ready:
	case err := <-done:
		cancel()
		t.Fatalf("run: %v", err)
	case <-time.After(30 * time.Second):
		cancel()
		t.Fatal("not ready")
	}
	icfg := ipc.Config{DataDir: dir, PipeName: c.PipeName}
	tok, _ := ipc.ReadToken(icfg)
	conn, err := ipc.Dial(ctx, icfg)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	cl := rpc.NewClient(conn, nil)
	go func() {
		for range cl.Notifications {
		}
	}()
	call := func(m string, p, r any) error {
		cctx, ccancel := context.WithTimeout(ctx, time.Minute)
		defer ccancel()
		return cl.Call(cctx, m, p, r)
	}
	if err := call(rpc.MethodHello, rpc.HelloParams{Proto: 1, Client: "outages-e2e", Token: tok}, nil); err != nil {
		cancel()
		t.Fatal(err)
	}
	return call, sync.OnceFunc(func() {
		cl.Close()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("stop: %v", err)
		}
	})
}

// fakeNVR answers the few requests the Hikvision driver makes.
type fakeNVR struct {
	t       *testing.T
	mu      sync.Mutex
	addr    string
	srv     *http.Server
	offline map[int]bool
	no      bool
	refused int
}

func (f *fakeNVR) up() {
	addr := f.addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		f.t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	f.srv = &http.Server{Handler: f}
	go f.srv.Serve(ln)
}

func (f *fakeNVR) down() { f.srv.Close() }

func (f *fakeNVR) camera(ch int, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.offline == nil {
		f.offline = map[int]bool{}
	}
	f.offline[ch] = !on
}

func (f *fakeNVR) refuse() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.no = true
}

func (f *fakeNVR) refusals() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refused
}

func (f *fakeNVR) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/ISAPI/Event/notification/alertStream" {
		http.NotFound(w, r)
		return
	}
	if f.no {
		f.refused++
		w.Header().Set("WWW-Authenticate", `Digest realm="x", nonce="1", qop="auth"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var b strings.Builder
	switch r.URL.Path {
	case "/ISAPI/System/deviceInfo":
		b.WriteString("<DeviceInfo><model>EXAMPLE</model><serialNumber>EXAMPLE0001</serialNumber></DeviceInfo>")
	case "/ISAPI/ContentMgmt/InputProxy/channels":
		b.WriteString("<InputProxyChannelList>")
		for i := 1; i <= 4; i++ {
			fmt.Fprintf(&b, "<InputProxyChannel><id>%d</id><name>Camera %d</name></InputProxyChannel>", i, i)
		}
		b.WriteString("</InputProxyChannelList>")
	case "/ISAPI/ContentMgmt/InputProxy/channels/status":
		b.WriteString("<InputProxyChannelStatusList>")
		for i := 1; i <= 4; i++ {
			fmt.Fprintf(&b, "<InputProxyChannelStatus><id>%d</id><online>%t</online></InputProxyChannelStatus>", i, !f.offline[i])
		}
		b.WriteString("</InputProxyChannelStatusList>")
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	_, _ = io.WriteString(w, b.String())
}
