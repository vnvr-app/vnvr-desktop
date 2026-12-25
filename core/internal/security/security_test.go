package security

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestPasswordStrength(t *testing.T) {
	cases := []struct {
		v          model.Vendor
		user, pass string
		want       string
	}{
		{model.VendorHikvision, "admin", "12345", "default"},
		{model.VendorDahua, "admin", "admin", "default"},
		{model.VendorDahua, "888888", "888888", "default"},
		{model.VendorONVIF, "admin", "", "default"},
		{model.VendorDahua, "admin", "abc12", "weak"},
		{model.VendorDahua, "admin", "12345678", "weak"},
		{model.VendorDahua, "admin", "Password1", "weak"},
		{model.VendorDahua, "cameraman", "cameraman", "weak"},
		{model.VendorDahua, "admin", "aaaaaaaaaa", "weak"},
		{model.VendorDahua, "admin", "Kho-Q7-cam:2026", ""},
		{model.VendorHikvision, "admin", "1234567890123", ""},
	}
	for _, c := range cases {
		if got := PasswordStrength(c.v, model.Credentials{Username: c.user, Password: c.pass}); got != c.want {
			t.Errorf("%s %s/%q: %q, want %q", c.v, c.user, c.pass, got, c.want)
		}
	}
}

func TestBuildDate(t *testing.T) {
	cases := map[string]string{
		"4.001.0000000.4.R,build:2021-03-10": "2021-03-10",
		"2.800.0000000.29.R.210630":          "2021-06-30",
		"V5.5.0 build 170725":                "2017-07-25",
		"V4.30.085 build 200916":             "2020-09-16",
		"V4.30.085":                          "",
		"":                                   "",
	}
	for in, want := range cases {
		d, ok := BuildDate(in)
		got := ""
		if ok {
			got = d.Format(time.DateOnly)
		}
		if got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestBundledVulns(t *testing.T) {
	if len(Vulns) < 5 {
		t.Fatalf("%d entries", len(Vulns))
	}
	for _, v := range Vulns {
		if !strings.HasPrefix(v.ID, "CVE-") || v.Summary == "" || v.CVSS <= 0 {
			t.Errorf("%+v", v)
		}
		for _, l := range v.Links {
			if !strings.HasPrefix(l.URL, "https://") {
				t.Errorf("%s: link %q", v.ID, l.URL)
			}
		}
	}
}

func ids(ms []VulnMatch) string {
	var s []string
	for _, m := range ms {
		s = append(s, m.ID)
	}
	return strings.Join(s, ",")
}

func TestMatchVulns(t *testing.T) {
	if got := ids(MatchVulns(Vulns, model.VendorDahua, "nvr", "4.001.0000000.4.R,build:2021-03-10")); got != "CVE-2021-33045" {
		t.Errorf("dahua nvr 2021-03: %s", got)
	}
	if got := ids(MatchVulns(Vulns, model.VendorDahua, "nvr", "4.001.0000005.1.R.210713")); got != "CVE-2021-33045" {
		t.Errorf("dahua nvr 210713 (in the uncertain window): %s", got)
	}
	if got := ids(MatchVulns(Vulns, model.VendorDahua, "nvr", "4.001.0000000.6.R,build:2022-01-10")); got != "" {
		t.Errorf("dahua nvr 2022: %s", got)
	}
	if got := ids(MatchVulns(Vulns, model.VendorHikvision, "ipc", "V5.4.0 build 160401")); got != "CVE-2021-36260,CVE-2017-7921" {
		t.Errorf("hik ipc 2016: %s", got)
	}
	if got := ids(MatchVulns(Vulns, model.VendorHikvision, "nvr", "V4.30.085 build 200916")); got != "" {
		t.Errorf("hik nvr: %s", got)
	}
	// Unknown type: matches typed entries, as uncertain.
	ms := MatchVulns(Vulns, model.VendorHikvision, "", "V5.5.0 build 200101")
	if ids(ms) != "CVE-2021-36260" || !ms[0].Uncertain {
		t.Errorf("unknown type: %+v", ms)
	}
	if MatchVulns(Vulns, model.VendorDahua, "nvr", "no build date") != nil {
		t.Error("no build date must not match")
	}
}

func find(fs []model.SecurityFinding, id string) *model.SecurityFinding {
	for i := range fs {
		if fs[i].ID == id {
			return &fs[i]
		}
	}
	return nil
}

func TestAudit(t *testing.T) {
	yes := true
	in := Input{
		Vendor:  model.VendorDahua,
		Creds:   model.Credentials{Username: "admin", Password: "admin"},
		CredsOK: true,
		Report: &drivers.SecurityReport{
			P2P:        &drivers.Toggle{Service: "Easy4IP", Enabled: true},
			UPnP:       &drivers.UPnPState{Enabled: true, Mappings: []drivers.PortMapping{{Service: "HTTP", Internal: 80, External: 8080, Active: true}, {Service: "RTSP", Internal: 554, External: 554}}},
			Firmware:   "4.001.0000000.4.R,build:2021-03-10",
			DeviceType: "nvr",
		},
		Open:           map[string]bool{"telnet": true, "ssh": false, "https": false},
		ONVIFAnonymous: &yes,
		CanFix:         []model.SecurityAction{model.ActionUPnPOff, model.ActionP2POff},
	}
	fs, checked := Audit(in, Vulns)
	if strings.Join(checked, ",") != "p2p,upnp,password,firmware,ports,onvif" {
		t.Errorf("checked %v", checked)
	}
	var got []string
	for _, f := range fs {
		got = append(got, string(f.Severity)+":"+f.ID)
	}
	want := "critical:password.default,critical:firmware.CVE-2021-33045,warn:upnp,warn:telnet,warn:onvif.anonymous,info:p2p,info:http"
	if strings.Join(got, ",") != want {
		t.Errorf("findings\n%s\nwant\n%s", strings.Join(got, ","), want)
	}
	if f := find(fs, "p2p"); f.Action != model.ActionP2POff || f.Params["service"] != "Easy4IP" {
		t.Errorf("p2p %+v", f)
	}
	if f := find(fs, "upnp"); f.Action != model.ActionUPnPOff || f.Params["ports"] != "8080→80 (HTTP)" {
		t.Errorf("upnp %+v", f)
	}
	if f := find(fs, "firmware.CVE-2021-33045"); !f.Uncertain || f.Params["build"] != "2021-03-10" || f.Params["kev"] != "true" || len(f.Links) == 0 {
		t.Errorf("firmware %+v", f)
	}

	// Added through the vendor cloud: P2P is info without a fix.
	in.ViaVendorCloud = true
	in.Open, in.ONVIFAnonymous = nil, nil
	fs, checked = Audit(in, Vulns)
	if f := find(fs, "p2p"); f == nil || f.Action != "" || !strings.Contains(f.Detail, "VNVR reaches") {
		t.Errorf("p2p via cloud %+v", f)
	}
	if find(fs, "http") != nil || strings.Contains(strings.Join(checked, ","), "ports") {
		t.Error("no port findings without a port check")
	}

	// Nothing learnt: no findings, nothing checked, no nil slices.
	fs, checked = Audit(Input{Vendor: model.VendorRTSP}, Vulns)
	if fs == nil || checked == nil || len(fs) != 0 || len(checked) != 0 {
		t.Errorf("%v %v", fs, checked)
	}
}

func TestFingerprint(t *testing.T) {
	a := model.SecurityFinding{ID: "upnp", Severity: model.SeverityWarn, Params: map[string]string{"ports": "80"}}
	b := a
	b.Params = map[string]string{"ports": "80, 554"}
	if Fingerprint(a) == Fingerprint(b) {
		t.Error("other ports must change the fingerprint")
	}
	c := a
	c.Detail = "other text"
	if Fingerprint(a) != Fingerprint(c) {
		t.Error("text must not change the fingerprint")
	}
}

func TestOpenPorts(t *testing.T) {
	var dialed []string
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialed = append(dialed, addr)
		if strings.HasSuffix(addr, ":23") {
			a, b := net.Pipe()
			b.Close()
			return a, nil
		}
		return nil, errors.New("refused")
	}
	got := OpenPorts(context.Background(), dial, "device.test", map[string]int{"telnet": 23})
	if !got["telnet"] || len(dialed) != 1 || dialed[0] != "device.test:23" {
		t.Errorf("%v %v", got, dialed)
	}
	// A real listener on loopback.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	got = OpenPorts(context.Background(), nil, "127.0.0.1", map[string]int{"open": port})
	if !got["open"] {
		t.Errorf("%v", got)
	}
}

func TestONVIFAnonymous(t *testing.T) {
	answer := func(status int, body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.URL.Path != "/onvif/device_service" {
				t.Errorf("unexpected request %s %q", r.URL.Path, r.Header.Get("Authorization"))
			}
			w.WriteHeader(status)
			w.Write([]byte(body))
		}))
	}
	open := answer(200, `<s:Envelope><s:Body><tds:GetDeviceInformationResponse><tds:Manufacturer>X</tds:Manufacturer></tds:GetDeviceInformationResponse></s:Body></s:Envelope>`)
	defer open.Close()
	if anon, ok := ONVIFAnonymous(context.Background(), nil, open.URL); !anon || !ok {
		t.Errorf("open: %v %v", anon, ok)
	}
	closed := answer(400, `<s:Envelope><s:Body><s:Fault><s:Code><s:Subcode><s:Value>ter:NotAuthorized</s:Value></s:Subcode></s:Code></s:Fault></s:Body></s:Envelope>`)
	defer closed.Close()
	if anon, ok := ONVIFAnonymous(context.Background(), nil, closed.URL); anon || !ok {
		t.Errorf("closed: %v %v", anon, ok)
	}
	none := answer(404, "not found")
	defer none.Close()
	if _, ok := ONVIFAnonymous(context.Background(), nil, none.URL); ok {
		t.Error("no ONVIF service must not be a result")
	}
}
