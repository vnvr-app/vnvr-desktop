package app_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link/dahuap2p"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// fakeCloud stands in for link/dahuap2p: it hands out loopback ports and
// fails Check for made-up serials.
type fakeCloud struct {
	mu        sync.Mutex
	endpoints map[string]int
	forgotten []string
}

const (
	cloudSerial   = "ABCD1234EFGH5678"
	unknownSerial = "ZZZZ0000ZZZZ0000"
	offlineSerial = "OFFL0000OFFL0000"
)

func (f *fakeCloud) ID() model.Link       { return model.LinkDahuaP2P }
func (f *fakeCloud) Vendor() model.Vendor { return model.VendorDahua }
func (f *fakeCloud) Close()               {}
func (f *fakeCloud) Normalize(s string) (string, error) {
	return (&dahuap2p.Manager{}).Normalize(s)
}

func (f *fakeCloud) Target(serial string, c model.Credentials) (drivers.Target, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.endpoints == nil {
		f.endpoints = map[string]int{}
	}
	f.endpoints[serial]++
	return drivers.Target{Host: "127.0.0.1", Port: 41080, RTSPPort: 41554, Creds: c}, nil
}

func (f *fakeCloud) Check(serial string, c model.Credentials) error {
	switch {
	case serial == unknownSerial:
		return dahuap2p.ErrNotFound
	case serial == offlineSerial:
		return fmt.Errorf("%w: timeout", dahuap2p.ErrNoPath)
	case c.Password != password:
		return fmt.Errorf("%w: handshake", drivers.ErrAuth)
	}
	return nil
}

func (f *fakeCloud) Forget(serial string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgotten = append(f.forgotten, serial)
}

func TestDahuaP2PAdd(t *testing.T) {
	cloud := &fakeCloud{}
	e := newEnv(t, func(d *app.Deps) {
		d.Links = &link.Registry{}
		d.Links.Register(cloud)
	})
	c := e.connect()

	var res rpc.DeviceResult
	err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Link: model.LinkDahuaP2P, Serial: " abcd1234efgh5678 ", Username: "admin", Password: password}, &res)
	if err != nil {
		t.Fatal(err)
	}
	d := res.Device
	if d.Link != model.LinkDahuaP2P || d.CloudSerial != cloudSerial || d.Host != "" || d.Port != 0 ||
		d.Info.Vendor != model.VendorDahua || len(d.Channels) != 4 || d.Name != "FAKE-DAHUA" {
		t.Fatalf("device %+v", d)
	}

	// Stored and listed with the link and serial.
	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || len(list.Devices) != 1 ||
		list.Devices[0].Link != model.LinkDahuaP2P || list.Devices[0].CloudSerial != cloudSerial {
		t.Fatalf("list %+v %v", list, err)
	}

	// Live view goes through the loopback endpoint.
	var live rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: model.StreamSub}, &live); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, src := range e.manager.Sources() {
		found = found || strings.Contains(src, "127.0.0.1")
	}
	if !found {
		t.Fatalf("live source does not use the tunnel endpoint")
	}

	// Same serial again, in any case: duplicate.
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Link: model.LinkDahuaP2P, Serial: strings.ToLower(cloudSerial), Username: "admin", Password: password}, nil), rpc.CodeInvalid)

	// Errors get their own messages.
	for _, tc := range []struct {
		serial, pw string
		code       int
		msg        string
	}{
		{unknownSerial, password, rpc.CodeUnreachable, "does not know this serial"},
		{offlineSerial, password, rpc.CodeUnreachable, "through P2P"},
		{"QQQQ1111QQQQ1111", "nope", rpc.CodeDeviceAuth, ""},
		{"short", password, rpc.CodeInvalid, "serial"},
		{"has-dash-123456", password, rpc.CodeInvalid, "serial"},
	} {
		err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Link: model.LinkDahuaP2P, Serial: tc.serial, Username: "admin", Password: tc.pw}, nil)
		wantCode(t, err, tc.code)
		if tc.msg != "" && !strings.Contains(err.Error(), tc.msg) {
			t.Errorf("%s: message %q", tc.serial, err)
		}
	}
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Link: model.LinkDahuaP2P, Serial: "QQQQ1111QQQQ1111", Vendor: model.VendorHikvision, Username: "admin", Password: password}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Link: "acme-cloud", Serial: "QQQQ1111QQQQ1111", Username: "admin", Password: password}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.70", Serial: "QQQQ1111QQQQ1111", Username: "admin", Password: password}, nil), rpc.CodeInvalid)

	// A LAN device and the cloud device do not collide.
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, nil); err != nil {
		t.Fatal(err)
	}

	// Remove stops serving the serial.
	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: d.ID}, nil); err != nil {
		t.Fatal(err)
	}
	cloud.mu.Lock()
	forgot := strings.Join(cloud.forgotten, ",")
	cloud.mu.Unlock()
	if !strings.Contains(forgot, cloudSerial) {
		t.Fatalf("forgotten %q", forgot)
	}

	// The serial is never logged in full.
	if strings.Contains(e.logs.String(), cloudSerial) {
		t.Fatal("serial in logs")
	}
	if strings.Contains(e.logs.String(), password) {
		t.Fatal("password in logs")
	}
}

func TestDahuaP2POff(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Link: model.LinkDahuaP2P, Serial: cloudSerial, Username: "admin", Password: password}, nil)
	wantCode(t, err, rpc.CodeUnsupported)
}

func TestValidSerial(t *testing.T) {
	for s, want := range map[string]bool{cloudSerial: true, "6J0A1234567890A": true, "short": false, "with-dash-12345": false, "": false} {
		if dahuap2p.ValidSerial(s) != want {
			t.Errorf("%q: want %v", s, want)
		}
	}
	if m := dahuap2p.Mask(cloudSerial); strings.Contains(m, "1234EFGH") || !strings.HasPrefix(m, "ABC") {
		t.Errorf("mask %q", m)
	}
}

// A device reached by serial number can take another serial; the old one is
// forgotten. Host and stream fields are refused for it.
func TestDahuaP2PEditSerial(t *testing.T) {
	cloud := &fakeCloud{}
	e := newEnv(t, func(d *app.Deps) {
		d.Links = &link.Registry{}
		d.Links.Register(cloud)
	})
	c := e.connect()
	var res rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Link: model.LinkDahuaP2P, Serial: cloudSerial, Username: "admin", Password: password}, &res); err != nil {
		t.Fatal(err)
	}
	id := res.Device.ID
	other := "QQQQ1111QQQQ1111"
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: id, Serial: &other}, &res); err != nil || res.Device.CloudSerial != other {
		t.Fatalf("edit serial %+v %v", res.Device, err)
	}
	cloud.mu.Lock()
	forgot := strings.Join(cloud.forgotten, ",")
	cloud.mu.Unlock()
	if !strings.Contains(forgot, cloudSerial) {
		t.Fatalf("old serial not forgotten: %s", forgot)
	}
	host := "192.168.1.9"
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: id, Host: &host}, nil), rpc.CodeInvalid)
	bad := "x"
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: id, Serial: &bad}, nil), rpc.CodeInvalid)
}
