package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func secureDahua() *fakes.SecureDriver {
	return fakes.NewSecureDriver(
		&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password, ChannelCount: 4},
		drivers.SecurityReport{
			P2P:        &drivers.Toggle{Service: "Easy4IP", Enabled: true},
			UPnP:       &drivers.UPnPState{Enabled: true, Mappings: []drivers.PortMapping{{Service: "HTTP", Protocol: "TCP", Internal: 80, External: 8080, Active: true}}},
			Firmware:   "4.001.0000000.4.R,build:2021-03-10",
			DeviceType: "nvr",
		})
}

// telnetOpen answers the port check: only port 23 accepts.
func telnetOpen(dialed *atomic.Int32) app.SecurityProbes {
	return app.SecurityProbes{
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			dialed.Add(1)
			if strings.HasSuffix(addr, ":23") {
				a, b := net.Pipe()
				b.Close()
				return a, nil
			}
			return nil, errors.New("refused")
		},
		ONVIF: func(ctx context.Context, base string) (bool, bool) { return false, true },
	}
}

func ids(fs []model.SecurityFinding) string {
	var s []string
	for _, f := range fs {
		s = append(s, string(f.Severity)+":"+f.ID)
	}
	return strings.Join(s, ",")
}

func findingByID(fs []model.SecurityFinding, id string) *model.SecurityFinding {
	for i := range fs {
		if fs[i].ID == id {
			return &fs[i]
		}
	}
	return nil
}

func TestSecurityAuditFixAck(t *testing.T) {
	dh := secureDahua()
	var dialed atomic.Int32
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(dh)
		d.SecurityProbes = telnetOpen(&dialed)
		d.SecurityEvery = -1
	})
	c := e.connect()

	var res rpc.SecurityResult
	if err := call(c, rpc.MethodSecurityReport, nil, &res); err != nil || len(res.Devices) != 0 || res.LastRunAt != nil {
		t.Fatalf("empty report: %v %+v", err, res)
	}
	var add rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &add); err != nil {
		t.Fatal(err)
	}
	id := add.Device.ID

	if err := call(c, rpc.MethodSecurityAudit, nil, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Devices) != 1 || res.LastRunAt == nil {
		t.Fatalf("audit %+v", res)
	}
	r := res.Devices[0]
	want := "critical:firmware.CVE-2021-33045,warn:upnp,warn:telnet,info:p2p,info:http"
	if r.DeviceID != id || r.Error != "" || ids(r.Findings) != want {
		t.Fatalf("findings %s (error %q), want %s", ids(r.Findings), r.Error, want)
	}
	if strings.Join(r.Checked, ",") != "p2p,upnp,password,firmware,ports,onvif" {
		t.Errorf("checked %v", r.Checked)
	}
	if f := findingByID(r.Findings, "upnp"); f.Action != model.ActionUPnPOff || f.Params["ports"] != "8080→80 (HTTP)" {
		t.Errorf("upnp %+v", f)
	}
	if f := findingByID(r.Findings, "p2p"); f.Action != model.ActionP2POff {
		t.Errorf("p2p %+v", f)
	}
	if dialed.Load() != 3 {
		t.Errorf("port checks %d", dialed.Load())
	}
	if len(dh.Fixes()) != 0 {
		t.Fatal("a check changed the device")
	}
	// security.changed went out.
	waitNotify(t, c, rpc.NotifySecurityChanged)

	// Fix on the user's click.
	var one rpc.SecurityDeviceResult
	if err := call(c, rpc.MethodSecurityFix, rpc.SecurityFixParams{DeviceID: id, Action: model.ActionUPnPOff}, &one); err != nil {
		t.Fatal(err)
	}
	if fx := dh.Fixes(); len(fx) != 1 || fx[0] != model.ActionUPnPOff || findingByID(one.Device.Findings, "upnp") != nil {
		t.Fatalf("after fix %v %s", fx, ids(one.Device.Findings))
	}
	wantCode(t, call(c, rpc.MethodSecurityFix, rpc.SecurityFixParams{DeviceID: id, Action: "reboot"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodSecurityFix, rpc.SecurityFixParams{DeviceID: "nope", Action: model.ActionP2POff}, nil), rpc.CodeNotFound)

	// Keep as is.
	if err := call(c, rpc.MethodSecurityAck, rpc.SecurityAckParams{DeviceID: id, FindingID: "p2p", Ack: true}, &one); err != nil {
		t.Fatal(err)
	}
	if f := findingByID(one.Device.Findings, "p2p"); f == nil || !f.Acknowledged {
		t.Fatalf("ack %+v", f)
	}
	if err := call(c, rpc.MethodSecurityReport, rpc.SecurityParams{DeviceID: id}, &res); err != nil || !findingByID(res.Devices[0].Findings, "p2p").Acknowledged {
		t.Fatalf("ack not kept: %v", err)
	}
	// The ack survives a new check while the finding is the same.
	if err := call(c, rpc.MethodSecurityAudit, rpc.SecurityParams{DeviceID: id}, &res); err != nil || !findingByID(res.Devices[0].Findings, "p2p").Acknowledged {
		t.Fatalf("ack lost on re-check: %v", err)
	}
	wantCode(t, call(c, rpc.MethodSecurityAck, rpc.SecurityAckParams{DeviceID: id, FindingID: "nope", Ack: true}, nil), rpc.CodeNotFound)
	// The stored results cannot be written around the checks.
	wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "security.ack." + id, Value: "[]"}, nil), rpc.CodeInvalid)

	// Device unreachable: the error is reported and earlier findings stay.
	dh.SetReport(drivers.SecurityReport{})
	e.vault.Put("device/"+id, mustJSON(t, map[string]string{"u": "admin", "p": "wrong"}))
	if err := call(c, rpc.MethodSecurityAudit, rpc.SecurityParams{DeviceID: id}, &res); err != nil {
		t.Fatal(err)
	}
	if r := res.Devices[0]; r.Error != "Wrong username or password" || findingByID(r.Findings, "p2p") == nil {
		t.Fatalf("failed check %+v", r)
	}

	// Removing the device forgets its results.
	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: id}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodSecurityReport, nil, &res); err != nil || len(res.Devices) != 0 {
		t.Fatalf("after remove %+v", res)
	}
	if strings.Contains(e.wire.String(), password) || strings.Contains(e.logs.String(), password) {
		t.Fatal("password leaked")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSecurityP2POffRefusedThroughCloud(t *testing.T) {
	// P2P off is offered only for devices reached directly; the check of a
	// cloud device is covered in package security. Here: no fix for a device
	// whose driver has none.
	e := newEnv(t, func(d *app.Deps) { d.SecurityEvery = -1 })
	c := e.connect()
	dev := e.addHik(c)
	wantCode(t, call(c, rpc.MethodSecurityFix, rpc.SecurityFixParams{DeviceID: dev.ID, Action: model.ActionUPnPOff}, nil), rpc.CodeUnsupported)
}

func TestSecurityDailyCheckAlerts(t *testing.T) {
	dh := secureDahua()
	var dialed atomic.Int32
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(dh)
		d.SecurityProbes = telnetOpen(&dialed)
		d.SecurityDelay = 100 * time.Millisecond
		d.SecurityEvery = 300 * time.Millisecond
	})
	c := e.connect()
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	// First run: every warn/critical finding is new.
	got := map[string]bool{}
	for len(got) < 3 {
		n := waitNotify(t, c, rpc.NotifySecurityAlert)
		var a rpc.SecurityAlert
		if err := json.Unmarshal(mustJSON(t, n.Params), &a); err != nil {
			t.Fatal(err)
		}
		if a.Finding.Severity == model.SeverityInfo {
			t.Fatalf("info alert %+v", a)
		}
		got[a.Finding.ID] = true
	}
	if !got["upnp"] || !got["telnet"] || !got["firmware.CVE-2021-33045"] {
		t.Fatalf("alerts %v", got)
	}
	// Next run: nothing new, so no alert; then a new finding raises one.
	waitNotify(t, c, rpc.NotifySecurityChanged)
	drain(c)
	time.Sleep(400 * time.Millisecond)
	if n := countNotify(c, rpc.NotifySecurityAlert); n != 0 {
		t.Fatalf("%d repeated alerts", n)
	}
	dh.SetReport(drivers.SecurityReport{UPnP: &drivers.UPnPState{Enabled: true, Mappings: []drivers.PortMapping{{Internal: 554, External: 554, Active: true}}}})
	n := waitNotify(t, c, rpc.NotifySecurityAlert)
	var a rpc.SecurityAlert
	_ = json.Unmarshal(mustJSON(t, n.Params), &a)
	if a.Finding.ID != "upnp" || a.Finding.Params["ports"] != "554" {
		t.Fatalf("alert %+v", a)
	}
	if !strings.Contains(e.logs.String(), "security: new finding") {
		t.Error("alert not logged")
	}
}

func drain(c *rpc.Client) {
	for {
		select {
		case <-c.Notifications:
		default:
			return
		}
	}
}

func countNotify(c *rpc.Client, method string) int {
	n := 0
	for {
		select {
		case x := <-c.Notifications:
			if x.Method == method {
				n++
			}
		default:
			return n
		}
	}
}

func TestSecurityAuditAnswersBeforeTheUIGivesUp(t *testing.T) {
	dh := secureDahua()
	release := make(chan struct{})
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(dh)
		d.SecurityEvery = -1
		d.SecurityAuditWait = 100 * time.Millisecond
		d.SecurityProbes = app.SecurityProbes{
			Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
				<-release
				return nil, errors.New("refused")
			},
			ONVIF: func(ctx context.Context, base string) (bool, bool) { return false, false },
		}
	})
	c := e.connect()
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, nil); err != nil {
		t.Fatal(err)
	}
	var res rpc.SecurityResult
	if err := call(c, rpc.MethodSecurityAudit, nil, &res); err != nil || len(res.Devices) != 0 {
		t.Fatalf("slow audit: %v %+v", err, res)
	}
	close(release)
	n := waitNotify(t, c, rpc.NotifySecurityChanged)
	var r rpc.SecurityResult
	_ = json.Unmarshal(mustJSON(t, n.Params), &r)
	if len(r.Devices) != 1 || findingByID(r.Devices[0].Findings, "upnp") == nil {
		t.Fatalf("late result %+v", r)
	}
}
