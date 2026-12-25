package app_test

import (
	"bufio"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/onvif"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Every private value holds "canary", so one search finds any leak.
const (
	canaryUser = "CanaryUser9x"
	canaryPass = "canary-Pass#77!"
)

// canaries are what no report may hold, in any letter case.
var canaries = []string{"canary", "127.0.0.1", "10.9.8.7", "aa:bb:cc:dd:ee:ff", "aabbccddeeff", "nonce=", "realm="}

func noLeak(t *testing.T, text string) {
	t.Helper()
	low := strings.ToLower(text)
	for _, bad := range canaries {
		if i := strings.Index(low, bad); i >= 0 {
			t.Errorf("report leaks %q:\n%s", bad, text)
			return
		}
	}
}

func has(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("report lacks %q:\n%s", p, text)
		}
	}
}

// hikCamera is an ISAPI device that puts private values everywhere a device
// can. While broken, its channel list fails.
func hikCamera(t *testing.T, broken *atomic.Bool) (string, int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "App-webs/ CANARYSERIAL0042 cam.canary.example.com 10.9.8.7 AABBCCDDEEFF")
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Digest ") {
			w.Header().Set("WWW-Authenticate", `Digest qop="auth", realm="canaryrealm", nonce="canarynonce"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/ISAPI/System/deviceInfo":
			fmt.Fprint(w, `<DeviceInfo><deviceName>CanaryDeviceName</deviceName><model>DS-2CD-TEST CANARYSERIAL0042</model><serialNumber>CANARYSERIAL0042</serialNumber><macAddress>aa:bb:cc:dd:ee:ff</macAddress><firmwareVersion>V5.5.0</firmwareVersion><firmwareReleasedDate>build 200101</firmwareReleasedDate><hardwareVersion>0x0</hardwareVersion></DeviceInfo>`)
		case "/ISAPI/ContentMgmt/InputProxy/channels":
			if broken.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, `<ResponseStatus><statusString>Device Error</statusString><subStatusCode>deviceError</subStatusCode><description>canary text</description></ResponseStatus>`)
				return
			}
			fmt.Fprint(w, `<InputProxyChannelList><InputProxyChannel><id>1</id><name>CanaryDoor</name></InputProxyChannel></InputProxyChannelList>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	host, p, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(p)
	return host, port
}

func realDrivers(d *app.Deps) {
	d.Drivers = app.GlobalRegistry()
	d.Version = "1.2.3"
}

func report(t *testing.T, c *rpc.Client, p rpc.DiagReportParams) rpc.DiagReportResult {
	t.Helper()
	var res rpc.DiagReportResult
	if err := call(c, rpc.MethodDiagReport, p, &res); err != nil {
		t.Fatalf("diag.report: %v", err)
	}
	return res
}

func TestReportOfFailedAddLeaksNothing(t *testing.T) {
	e := newEnv(t, realDrivers)
	c := e.connect()
	wantCode(t, call(c, rpc.MethodDiagReport, rpc.DiagReportParams{}, nil), rpc.CodeNotFound)

	var broken atomic.Bool
	broken.Store(true)
	host, port := hikCamera(t, &broken)
	add := rpc.DevicesAddParams{Host: host, Port: port, Vendor: model.VendorHikvision, Username: canaryUser, Password: canaryPass,
		Name: "CanaryKitchen", Source: "scan"}
	if err := call(c, rpc.MethodDevicesAdd, add, nil); err == nil {
		t.Fatal("added a broken camera")
	}
	r := report(t, c, rpc.DiagReportParams{AppVersion: "9.9.9"})
	noLeak(t, r.Text)
	has(t, r.Text, "App: 9.9.9 · Core: 1.2.3", "How: scan", "Type chosen: hikvision", "User name: other", "this computer",
		"HTTP port: "+strconv.Itoa(port), "[hikvision] HTTP GET /ISAPI/System/deviceInfo → 401", "offered: Digest qop=auth", "sent: Digest",
		"/ISAPI/ContentMgmt/InputProxy/channels → 500", "codes: Device Error, deviceError", "App-webs/", "[onvif]", "Result: ")

	// What the technician types is scrubbed like the rest.
	again := report(t, c, rpc.DiagReportParams{ReportID: r.ReportID, LabelModel: "DS-7608",
		Symptom: "no picture at 10.9.8.7 with " + canaryPass + "\nrtsp://a:canary@cam.canary.net/x"})
	noLeak(t, again.Text)
	has(t, again.Text, "Model on the label: DS-7608", "What goes wrong: no picture at [ip] with [password]")
	if strings.Contains(e.logs.String(), canaryPass) {
		t.Error("password in the log")
	}
}

// rtspCamera answers DESCRIBE with a Digest login and an SDP full of private
// values.
func rtspCamera(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	sdp := "v=0\r\no=- 1 1 IN IP4 10.9.8.7\r\ns=CanarySession\r\nc=IN IP4 10.9.8.7\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H265/90000\r\na=control:rtsp://10.9.8.7/CanaryPath/trackID=1\r\n"
	answered := regexp.MustCompile(`uri="([^"]+)", response="([0-9a-f]+)"`)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				tp := textproto.NewReader(bufio.NewReader(conn))
				for {
					if _, err := tp.ReadLine(); err != nil {
						return
					}
					h, err := tp.ReadMIMEHeader()
					if err != nil {
						return
					}
					m := answered.FindStringSubmatch(h.Get("Authorization"))
					if m == nil || m[2] != md(md(canaryUser+":canaryrealm:"+canaryPass)+":canarynonce:"+md("DESCRIBE:"+m[1])) {
						fmt.Fprintf(conn, "RTSP/1.0 401 Unauthorized\r\nCSeq: %s\r\nWWW-Authenticate: Digest realm=\"canaryrealm\", nonce=\"canarynonce\"\r\n\r\n", h.Get("Cseq"))
						continue
					}
					fmt.Fprintf(conn, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nServer: Canary-Kitchen-cam.canary.lan\r\nContent-Length: %d\r\n\r\n%s", h.Get("Cseq"), len(sdp), sdp)
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func TestReportOfDeviceLeaksNothing(t *testing.T) {
	e := newEnv(t, realDrivers)
	c := e.connect()
	url := "rtsp://" + rtspCamera(t) + "/CanaryFolder/stream1?user=" + canaryUser + "&password=canaryQueryPw"
	var added rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{RTSPURL: url, Username: canaryUser, Password: canaryPass, Name: "CanaryKitchen"}, &added); err != nil {
		t.Fatalf("add: %v", err)
	}
	// An operation that fails shows up under recent errors.
	err := call(c, rpc.MethodPTZMove, map[string]any{"deviceId": added.Device.ID, "channel": 1, "pan": 0.5}, nil)
	if err == nil {
		t.Fatal("ptz on a plain stream")
	}
	r := report(t, c, rpc.DiagReportParams{DeviceID: added.Device.ID})
	noLeak(t, r.Text)
	has(t, r.Text, "Kind: device in the list", "Driver: rtsp", "[Asked now] answered", "RTSP DESCRIBE /*/stream1?user=***&password=*** → 200",
		"m=video 0 RTP/AVP 96", "a=rtpmap:96 H265/90000", "codec: h265", "[Recent errors]", "ptz.move:", "[Adding the device]", "Result: added")

	wantCode(t, call(c, rpc.MethodDiagReport, rpc.DiagReportParams{DeviceID: "nothere"}, nil), rpc.CodeNotFound)
}

func TestDebugMode(t *testing.T) {
	var on atomic.Bool
	e := newEnv(t, func(d *app.Deps) { d.SetDebug = on.Store })
	c := e.connect()
	var res rpc.DiagDebugResult
	if err := call(c, rpc.MethodDiagDebugSet, rpc.DiagDebugSetParams{On: true}, &res); err != nil {
		t.Fatal(err)
	}
	if !res.On || res.Until == "" || !on.Load() {
		t.Fatalf("on: %+v %v", res, on.Load())
	}
	// Only diag.debug.set writes it.
	wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "debug.until", Value: "2999-01-01T00:00:00Z"}, nil), rpc.CodeInvalid)
	if err := call(c, rpc.MethodDiagDebugSet, rpc.DiagDebugSetParams{On: false}, &res); err != nil {
		t.Fatal(err)
	}
	if res.On || on.Load() {
		t.Fatalf("off: %+v", res)
	}
}
