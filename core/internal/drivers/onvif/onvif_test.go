package onvif_test

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/onvif"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

const (
	user = "admin"
	pass = "Test#Pass:1&<x>"
)

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0, 0xFF, 0xD9}

func fx(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "onvif", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// device is a fake ONVIF camera. Its clock runs skew ahead of ours and it
// rejects WS-Security timestamps more than 5 s off its clock.
type device struct {
	t      *testing.T
	skew   time.Duration
	wsAuth bool // require WS-UsernameToken
	noCaps bool // GetCapabilities not supported
	port   string
	// streamURI overrides what GetStreamUri answers.
	streamURI string
	mu        sync.Mutex
	actions   []string
	failures  int
}

func (d *device) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	b := string(body)
	if r.URL.Path == "/onvif/snapshot" {
		if r.URL.RawQuery != "channel=1&type=jpeg" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(jpeg)
		return
	}
	action := ""
	for _, a := range []string{"GetSystemDateAndTime", "GetDeviceInformation", "GetCapabilities", "GetProfiles", "GetSnapshotUri", "GetStreamUri"} {
		if strings.Contains(b, "<"+a) {
			action = a
		}
	}
	d.mu.Lock()
	d.actions = append(d.actions, r.URL.Path+" "+action)
	d.mu.Unlock()

	w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
	wantPath := "/onvif/device_service"
	if action == "GetProfiles" || action == "GetSnapshotUri" || action == "GetStreamUri" {
		wantPath = "/onvif/Media"
		if d.noCaps {
			wantPath = "/onvif/device_service"
		}
	}
	if r.URL.Path != wantPath {
		w.WriteHeader(400)
		io.WriteString(w, fx(d.t, "fault_action_not_supported.xml"))
		return
	}
	if action != "GetSystemDateAndTime" && d.wsAuth && !d.checkToken(b) {
		d.mu.Lock()
		d.failures++
		d.mu.Unlock()
		w.WriteHeader(400)
		io.WriteString(w, fx(d.t, "fault_not_authorized.xml"))
		return
	}
	switch action {
	case "GetSystemDateAndTime":
		now := time.Now().Add(d.skew).UTC()
		io.WriteString(w, strings.NewReplacer(
			"{{Y}}", strconv.Itoa(now.Year()), "{{M}}", strconv.Itoa(int(now.Month())), "{{D}}", strconv.Itoa(now.Day()),
			"{{h}}", strconv.Itoa(now.Hour()), "{{m}}", strconv.Itoa(now.Minute()), "{{s}}", strconv.Itoa(now.Second()),
		).Replace(fx(d.t, "system_date_time.xml")))
	case "GetDeviceInformation":
		io.WriteString(w, fx(d.t, "device_information.xml"))
	case "GetCapabilities":
		if d.noCaps {
			w.WriteHeader(400)
			io.WriteString(w, fx(d.t, "fault_action_not_supported.xml"))
			return
		}
		io.WriteString(w, fx(d.t, "capabilities.xml"))
	case "GetProfiles":
		io.WriteString(w, fx(d.t, "profiles.xml"))
	case "GetStreamUri":
		// Another host than the one reached, as behind NAT.
		token := "1"
		if strings.Contains(b, "<ProfileToken>Profile_1</ProfileToken>") {
			token = "0"
		}
		uri := d.streamURI
		if uri == "" {
			uri = "rtsp://10.9.9.9:8554/stream?subtype=" + token
		}
		io.WriteString(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><GetStreamUriResponse><MediaUri><Uri>`+uri+`</Uri></MediaUri></GetStreamUriResponse></s:Body></s:Envelope>`)
	case "GetSnapshotUri":
		if !strings.Contains(b, "<ProfileToken>Profile_1</ProfileToken>") {
			w.WriteHeader(400)
			io.WriteString(w, fx(d.t, "fault_action_not_supported.xml"))
			return
		}
		io.WriteString(w, strings.ReplaceAll(fx(d.t, "snapshot_uri.xml"), "{{PORT}}", d.port))
	default:
		w.WriteHeader(400)
		io.WriteString(w, fx(d.t, "fault_action_not_supported.xml"))
	}
}

func (d *device) checkToken(body string) bool {
	var env struct {
		Token struct {
			Username string `xml:"Username"`
			Password string `xml:"Password"`
			Nonce    string `xml:"Nonce"`
			Created  string `xml:"Created"`
		} `xml:"Header>Security>UsernameToken"`
	}
	if xml.Unmarshal([]byte(body), &env) != nil {
		return false
	}
	tk := env.Token
	created, err := time.Parse(time.RFC3339Nano, tk.Created)
	if err != nil {
		return false
	}
	if diff := created.Sub(time.Now().Add(d.skew)); diff > 5*time.Second || diff < -5*time.Second {
		return false
	}
	nonce, err := base64.StdEncoding.DecodeString(tk.Nonce)
	if err != nil {
		return false
	}
	h := sha1.New()
	h.Write(nonce)
	h.Write([]byte(tk.Created))
	h.Write([]byte(pass))
	return tk.Username == user && tk.Password == base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func serve(t *testing.T, h http.Handler, d *device) drivers.Target {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	d.port = port
	p, _ := strconv.Atoi(port)
	return drivers.Target{Host: host, Port: p, Creds: model.Credentials{Username: user, Password: pass}}
}

func TestRegistered(t *testing.T) {
	if _, ok := drivers.Get(model.VendorONVIF); !ok {
		t.Fatal("not registered")
	}
}

func TestWSSecurityWithClockSkew(t *testing.T) {
	d := &device{t: t, skew: -3 * time.Hour, wsAuth: true}
	tg := serve(t, d, d)
	drv := onvif.Driver{}

	info, err := drv.Probe(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := &model.DeviceInfo{Vendor: model.VendorONVIF, Model: "ExampleCam EC-4MP-Bullet", Serial: "TESTSERIAL000ONVIF",
		Firmware: "V2.6.1 build 230101", ChannelCount: 1}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("probe:\n got %+v\nwant %+v", info, want)
	}

	chans, err := drv.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	wantCh := []model.Channel{{Index: 1, Name: "Front Yard", Online: true, HasPTZ: true, HasAudio: true,
		Main: model.StreamInfo{Codec: "h265", Width: 2560, Height: 1440}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}}}
	if !reflect.DeepEqual(chans, wantCh) {
		t.Fatalf("channels:\n got %+v\nwant %+v", chans, wantCh)
	}

	img, err := drv.Snapshot(context.Background(), tg, 1)
	if err != nil || !reflect.DeepEqual(img, jpeg) {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := drv.Snapshot(context.Background(), tg, 2); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatalf("snapshot 2: %v", err)
	}
	if d.failures != 0 {
		t.Fatalf("%d failed logins", d.failures)
	}
}

func TestWrongPassword(t *testing.T) {
	d := &device{t: t, wsAuth: true}
	tg := serve(t, d, d)
	tg.Creds.Password = "wrong"
	if _, err := (onvif.Driver{}).Probe(context.Background(), tg); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("got %v", err)
	}
	if d.failures != 1 {
		t.Fatalf("%d failed logins, want 1", d.failures)
	}
}

func TestHTTPDigestAndNoCapabilities(t *testing.T) {
	// A device that ignores WS-Security and uses HTTP Digest instead, and does
	// not implement GetCapabilities (media calls go to the device service).
	d := &device{t: t, noCaps: true}
	h := &authtest.Handler{User: user, Pass: pass, Next: d}
	tg := serve(t, h, d)
	chans, err := onvif.Driver{}.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 1 || chans[0].Main.Codec != "h265" {
		t.Fatalf("%+v", chans)
	}
	tg.Creds.Password = "wrong"
	if _, err := (onvif.Driver{}).Probe(context.Background(), tg); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("got %v", err)
	}
}

func TestUnreachable(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	_, err := onvif.Driver{}.Probe(context.Background(), drivers.Target{Host: "127.0.0.1", Port: port})
	if !errors.Is(err, drivers.ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

func TestLiveSource(t *testing.T) {
	tg := drivers.Target{Host: "192.168.1.30", Creds: model.Credentials{Username: "admin", Password: "a@b:c"}}
	for kind, want := range map[model.StreamKind]string{
		model.StreamMain: "onvif://admin:a%40b%3Ac@192.168.1.30:80?subtype=0",
		model.StreamSub:  "onvif://admin:a%40b%3Ac@192.168.1.30:80?subtype=1",
	} {
		got, err := onvif.Driver{}.LiveSource(tg, 1, kind)
		if err != nil || got != want {
			t.Errorf("%s: %v %s", kind, err, got)
		}
	}
	if _, err := (onvif.Driver{}).LiveSource(tg, 2, model.StreamMain); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatal(err)
	}
}

func TestResolveLive(t *testing.T) {
	d := &device{t: t, wsAuth: true}
	srv := httptest.NewServer(d)
	defer srv.Close()
	host, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	tg := drivers.Target{Host: host, Port: n, Creds: model.Credentials{Username: user, Password: pass}}
	for kind, subtype := range map[model.StreamKind]string{model.StreamMain: "0", model.StreamSub: "1"} {
		got, err := drivers.LiveAddress(context.Background(), onvif.Driver{}, tg, 1, kind)
		if err != nil {
			t.Fatal(kind, err)
		}
		u, err := url.Parse(got)
		if err != nil || u.Scheme != "rtsp" || u.Host != net.JoinHostPort(host, "8554") || u.Query().Get("subtype") != subtype {
			t.Fatalf("%s: %v %s", kind, err, got)
		}
		if p, _ := u.User.Password(); u.User.Username() != user || p != pass {
			t.Fatalf("%s: login lost", kind)
		}
	}
	// An address that is not RTSP never reaches the video engine.
	d.streamURI = "exec:calc.exe"
	if got, err := (onvif.Driver{}).ResolveLive(context.Background(), tg, 1, model.StreamMain); !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatalf("%q %v", got, err)
	}
}
