package app_test

// Packages here are built by the installer core (the code the phone runs),
// sent over the real TLS port and accepted through the RPC.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// phone is the installer's side: the real site store.
type phone struct {
	t    *testing.T
	s    *installer.Service
	proj string
}

func newPhone(t *testing.T) *phone {
	p := &phone{t: t, s: &installer.Service{}}
	p.call(installer.MethodOpen, map[string]any{"dir": t.TempDir(), "key": proto.B64(make([]byte, 32))}, nil)
	var c struct{ ID string }
	p.call(installer.MethodCustomerSave, map[string]any{"name": "Anh Trần Văn Nam"}, &c)
	var pr struct{ ID string }
	p.call(installer.MethodProjectSave, map[string]any{"customerId": c.ID, "name": "Nhà anh Nam"}, &pr)
	p.proj = pr.ID
	return p
}

func (p *phone) call(method string, params, out any) {
	p.t.Helper()
	b, _ := json.Marshal(params)
	res, err := p.s.Call(method, string(b))
	if err != nil {
		p.t.Fatalf("%s: %v", method, err)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(res), out); err != nil {
			p.t.Fatal(err)
		}
	}
}

// fingerprint is what the phone shows and has confirmed before sealing.
func (p *phone) fingerprint(link string) string {
	p.t.Helper()
	var r struct{ Fingerprint string }
	p.call(installer.MethodReadCode, map[string]any{"receiveLink": link}, &r)
	return r.Fingerprint
}

// save adds or changes a camera of the project and returns its id.
func (p *phone) save(d map[string]any) string {
	p.t.Helper()
	full := map[string]any{"link": "address", "vendor": "hikvision", "port": 80, "user": "admin", "password": password, "projectId": p.proj}
	for k, v := range d {
		full[k] = v
	}
	var r struct {
		Device struct{ ID string } `json:"device"`
	}
	full["force"] = true
	p.call(installer.MethodDeviceSave, full, &r)
	return r.Device.ID
}

func (p *phone) build(link string, withPassword bool) string {
	p.t.Helper()
	var r struct{ Packet string }
	p.call(installer.MethodBuild, map[string]any{
		"projectIds": []string{p.proj}, "receiveLink": link, "receiverFingerprint": p.fingerprint(link), "withPassword": withPassword,
		"installer": map[string]any{"name": "Thợ Tú", "phone": "0900000000"},
	}, &r)
	return r.Packet
}

func receiveEnv(t *testing.T) (*env, *rpc.Client) {
	e := newEnv(t, func(d *app.Deps) {
		d.HandoverAddrs = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("127.0.0.1")} }
	})
	e.hik.ChannelCount = 1 // a single camera
	return e, e.connect()
}

func start(t *testing.T, c *rpc.Client, p app.HandoverStartParams) app.HandoverCode {
	t.Helper()
	var code app.HandoverCode
	if err := call(c, app.MethodReceiveStart, p, &code); err != nil {
		t.Fatal(err)
	}
	return code
}

// send posts a package to the waiting desktop as the phone would.
func send(t *testing.T, code app.HandoverCode, packet string) error {
	t.Helper()
	l, err := handover.ParseReceiveLink(code.Link, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	l.LAN = []string{"127.0.0.1:" + strconv.Itoa(code.Port)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return handover.Send(ctx, l, []byte(packet))
}

func pendingPreview(t *testing.T, c *rpc.Client) app.HandoverPreview {
	t.Helper()
	var r app.HandoverPreviewResult
	if err := call(c, app.MethodReceivePreview, nil, &r); err != nil || r.Preview == nil {
		t.Fatalf("preview: %+v %v", r, err)
	}
	return *r.Preview
}

func open(c *rpc.Client, packet string) (app.HandoverPreview, error) {
	var pv app.HandoverPreview
	err := call(c, app.MethodReceiveOpen, app.HandoverOpenParams{Data: packet}, &pv)
	return pv, err
}

func apply(t *testing.T, e *env, c *rpc.Client, pv app.HandoverPreview, include ...string) app.HandoverApplyResult {
	t.Helper()
	var r app.HandoverApplyResult
	if err := call(c, app.MethodReceiveApply, app.HandoverApplyParams{ImportID: pv.ImportID, Plan: pv.Plan, Include: include}, &r); err != nil {
		t.Fatal(err)
	}
	e.app.WaitImports()
	return r
}

func devices(t *testing.T, c *rpc.Client) rpc.DevicesListResult {
	t.Helper()
	var r rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func byHost(t *testing.T, list []model.Device, host string) model.Device {
	t.Helper()
	i := slices.IndexFunc(list, func(d model.Device) bool { return d.Host == host })
	if i < 0 {
		t.Fatalf("no device at %s in %+v", host, list)
	}
	return list[i]
}

func item(t *testing.T, pv app.HandoverPreview, action, name string) app.HandoverItem {
	t.Helper()
	for _, p := range pv.Projects {
		for _, it := range p.Items {
			if it.Action == action && it.Name == name {
				return it
			}
		}
	}
	t.Fatalf("no %s item %q in %+v", action, name, pv.Projects)
	return app.HandoverItem{}
}

func vaultLogin(t *testing.T, e *env, id string) string {
	t.Helper()
	b, err := e.vault.Get("device/" + id)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReceiveOverLANThenUpdate(t *testing.T) {
	e, c := receiveEnv(t)
	ph := newPhone(t)
	gate := ph.save(map[string]any{"name": "Cổng", "host": "192.168.1.64"})
	ph.save(map[string]any{"name": "Đầu ghi", "vendor": "dahua", "host": "192.168.1.108"})

	code := start(t, c, app.HandoverStartParams{})
	if !code.Listening || code.Port == 0 || code.QR == "" || code.Long {
		t.Fatalf("code %+v", code)
	}
	if again := start(t, c, app.HandoverStartParams{}); again.Link != code.Link {
		t.Fatal("opening the screen again must show the same code")
	}
	packet := ph.build(code.Link, true)
	if err := send(t, code, packet); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, c, app.NotifyReceive)
	if err := send(t, code, packet); err != nil {
		t.Fatalf("the same package again: %v", err)
	}
	if err := send(t, code, ph.build(code.Link, false)); !errors.Is(err, handover.ErrBusy) {
		t.Fatalf("another package while one waits: %v", err)
	}
	if err := send(t, code, `{"v":1}`); err == nil {
		t.Fatal("junk accepted")
	}

	pv := pendingPreview(t, c)
	if pv.Installer.Name != "Thợ Tú" || len(pv.Fingerprint) != 24 || pv.ReceiverFingerprint != code.Fingerprint || pv.Known || pv.KeyChanged {
		t.Fatalf("preview %+v", pv)
	}
	if pv.Projects[0].State != handover.StateNew || len(pv.Projects[0].Items) != 2 {
		t.Fatalf("project %+v", pv.Projects[0])
	}
	if n := len(devices(t, c).Devices); n != 0 {
		t.Fatalf("%d devices before accepting", n)
	}

	// A list the person did not see is not applied.
	err := call(c, app.MethodReceiveApply, app.HandoverApplyParams{ImportID: pv.ImportID, Plan: "0"}, nil)
	wantCode(t, err, rpc.CodeInvalid)
	r := apply(t, e, c, pv)
	if r.Added != 2 || r.Changed != 0 || r.Removed != 0 || len(r.NeedPassword) != 0 {
		t.Fatalf("result %+v", r)
	}
	list := devices(t, c)
	cam, nvr := byHost(t, list.Devices, "192.168.1.64"), byHost(t, list.Devices, "192.168.1.108")
	if cam.Name != "Cổng" || len(list.Groups) != 1 || list.Groups[0].Name != "Nhà anh Nam" || cam.GroupID != list.Groups[0].ID {
		t.Fatalf("camera %+v groups %+v", cam, list.Groups)
	}
	if len(nvr.Channels) != 4 || nvr.GroupID != "" {
		t.Fatalf("recorder %+v", nvr)
	}
	if !strings.Contains(vaultLogin(t, e, cam.ID), password) {
		t.Fatal("login not stored")
	}
	// The code is used up: the port is closed and its key is gone.
	if err := send(t, code, packet); err == nil {
		t.Fatal("port still open")
	}
	if _, err := e.vault.Get("handover/receive"); err == nil {
		t.Fatal("receive key kept")
	}

	// The owner renames the camera and adds one of their own.
	name := "Cổng nhà"
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: cam.ID, Name: &name}, nil); err != nil {
		t.Fatal(err)
	}
	var own rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.90", Vendor: model.VendorDahua, Username: "admin", Password: password, Name: "Của tôi"}, &own); err != nil {
		t.Fatal(err)
	}

	// The installer moves the camera, renames it, replaces the recorder and
	// lists a camera at the owner's own address.
	ph.save(map[string]any{"id": gate, "name": "Cổng chính", "host": "192.168.1.65"})
	var snap struct {
		Devices []struct{ ID, Host string }
	}
	ph.call(installer.MethodSnapshot, nil, &snap)
	for _, d := range snap.Devices {
		if d.Host == "192.168.1.108" {
			ph.call(installer.MethodDeviceDel, map[string]any{"id": d.ID}, nil)
		}
	}
	ph.save(map[string]any{"name": "Kho", "vendor": "dahua", "host": "192.168.1.90"})

	code = start(t, c, app.HandoverStartParams{Long: true})
	if !code.Long || code.Exp-time.Now().Unix() < 23*3600 {
		t.Fatalf("long code %+v", code)
	}
	pv, err = open(c, ph.build(code.Link, true))
	if err != nil {
		t.Fatal(err)
	}
	if !pv.Known || pv.KeyChanged || pv.Projects[0].State != handover.StateUpdate {
		t.Fatalf("update %+v", pv)
	}
	ch := item(t, pv, app.ItemChange, "Cổng nhà")
	if len(ch.Changes) != 1 || ch.Changes[0] != (app.HandoverChange{Field: "address", From: "192.168.1.64:80", To: "192.168.1.65:80"}) {
		t.Fatalf("changes %+v (the owner's name must stay)", ch.Changes)
	}
	if !slices.Contains(ch.Notes, app.NoteKeptByOwner) {
		t.Fatalf("notes %v", ch.Notes)
	}
	item(t, pv, app.ItemRemove, "Đầu ghi")
	dup := item(t, pv, app.ItemDuplicate, "Kho")
	if dup.Existing != "Của tôi" {
		t.Fatalf("duplicate %+v", dup)
	}
	r = apply(t, e, c, pv)
	if r.Added != 0 || r.Changed != 1 || r.Removed != 1 {
		t.Fatalf("result %+v", r)
	}
	list = devices(t, c)
	if len(list.Devices) != 2 {
		t.Fatalf("devices %+v", list.Devices)
	}
	if d := byHost(t, list.Devices, "192.168.1.65"); d.ID != cam.ID || d.Name != "Cổng nhà" {
		t.Fatalf("moved %+v", d)
	}
	if d := byHost(t, list.Devices, "192.168.1.90"); d.ID != own.Device.ID || d.Name != "Của tôi" {
		t.Fatalf("the owner's camera was touched: %+v", d)
	}

	// The same revision again changes nothing.
	code = start(t, c, app.HandoverStartParams{})
	pv, err = open(c, ph.build(code.Link, true))
	if err != nil {
		t.Fatal(err)
	}
	if pv.Projects[0].State != handover.StateOld || len(pv.Projects[0].Items) != 0 {
		t.Fatalf("old %+v", pv.Projects[0])
	}
	if err := call(c, app.MethodReceiveDiscard, nil, nil); err != nil {
		t.Fatal(err)
	}

	// A camera the owner removed comes back only when asked.
	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: cam.ID}, nil); err != nil {
		t.Fatal(err)
	}
	ph.save(map[string]any{"id": gate, "name": "Cổng chính", "host": "192.168.1.66"})
	pv, err = open(c, ph.build(code.Link, true))
	if err != nil {
		t.Fatal(err)
	}
	back := item(t, pv, app.ItemReadd, "Cổng chính")
	r = apply(t, e, c, pv, back.Key, dup.Key)
	if r.Added < 1 {
		t.Fatalf("readd %+v", r)
	}
	byHost(t, devices(t, c).Devices, "192.168.1.66")

	for _, secret := range []string{password} {
		if strings.Contains(e.logs.String(), secret) || strings.Contains(e.wire.String(), secret) {
			t.Fatal("a password reached a log or the app")
		}
	}
}

// forge seals a payload with any installer key, as a hostile sender would.
func forge(t *testing.T, code app.HandoverCode, key ed25519.PrivateKey, projectID string, revision int, devs []handover.Device, removed []string) string {
	t.Helper()
	l, err := handover.ParseReceiveLink(code.Link, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pkt, err := handover.Seal(key, l.Pub, &handover.Payload{
		V: handover.Version, Type: handover.Type, TS: time.Now().Unix(), Exp: time.Now().Add(time.Hour).Unix(),
		Installer: handover.Installer{Name: "Thợ Tú"},
		Projects:  []handover.Project{{ID: projectID, Name: "Nhà", Revision: revision, Devices: devs, Removed: removed}},
	}, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(pkt)
	return string(b)
}

func dev(id, host, pw string) handover.Device {
	port := 80
	return handover.Device{ID: id, Name: "Cổng", Link: "address", Vendor: "hikvision", Host: &host, Port: &port, User: "admin", Password: pw}
}

func TestReceiveOnlyTouchesItsOwn(t *testing.T) {
	e, c := receiveEnv(t)
	_, first, _ := ed25519.GenerateKey(rand.Reader)
	_, second, _ := ed25519.GenerateKey(rand.Reader)

	code := start(t, c, app.HandoverStartParams{})
	pv, err := open(c, forge(t, code, first, "p1", 1, []handover.Device{dev("d1", "192.168.1.64", password)}, nil))
	if err != nil {
		t.Fatal(err)
	}
	apply(t, e, c, pv)
	mine := devices(t, c).Devices[0]

	// Another key naming the same project and device ids cannot change or
	// remove it.
	code = start(t, c, app.HandoverStartParams{})
	pv, err = open(c, forge(t, code, second, "p1", 9, []handover.Device{dev("d2", "192.168.1.99", "x")}, []string{"d1"}))
	if err != nil {
		t.Fatal(err)
	}
	if !pv.KeyChanged || pv.Known || pv.Projects[0].State != handover.StateOtherInstaller || len(pv.Projects[0].Items) != 1 {
		t.Fatalf("other installer %+v", pv)
	}
	apply(t, e, c, pv)
	list := devices(t, c).Devices
	if len(list) != 2 || byHost(t, list, "192.168.1.64").ID != mine.ID {
		t.Fatalf("devices %+v", list)
	}

	// Hosts that are this computer, or not a host, are refused.
	code = start(t, c, app.HandoverStartParams{})
	bad := []handover.Device{dev("a", "127.0.0.1", "x"), dev("b", "localhost", "x"), dev("c", "0.0.0.0", "x")}
	pv, err = open(c, forge(t, code, second, "p9", 1, bad, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range pv.Projects[0].Items {
		if it.Action != app.ItemUnsupported {
			t.Fatalf("accepted %+v", it)
		}
	}

	if err := call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "handover.received", Value: "{}"}, nil); err == nil {
		t.Fatal("settings.set wrote the record of packages")
	}
}

// A package without passwords never moves a saved password to a new address
// or account.
func TestReceiveSavedPasswordStays(t *testing.T) {
	e, c := receiveEnv(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	code := start(t, c, app.HandoverStartParams{})
	pv, err := open(c, forge(t, code, key, "p1", 1, []handover.Device{dev("d1", "192.168.1.64", password)}, nil))
	if err != nil {
		t.Fatal(err)
	}
	apply(t, e, c, pv)
	id := devices(t, c).Devices[0].ID

	// Same address, no password: the saved one stays.
	code = start(t, c, app.HandoverStartParams{})
	pv, err = open(c, forge(t, code, key, "p1", 2, []handover.Device{dev("d1", "192.168.1.64", "")}, nil))
	if err != nil {
		t.Fatal(err)
	}
	if r := apply(t, e, c, pv); r.Changed != 0 || len(r.NeedPassword) != 0 || !strings.Contains(vaultLogin(t, e, id), password) {
		t.Fatalf("kept: %+v", r)
	}

	code = start(t, c, app.HandoverStartParams{})
	pv, err = open(c, forge(t, code, key, "p1", 3, []handover.Device{dev("d1", "203.0.113.7", "")}, nil))
	if err != nil {
		t.Fatal(err)
	}
	it := item(t, pv, app.ItemChange, "Cổng")
	if !slices.Contains(it.Notes, app.NoteNoPassword) {
		t.Fatalf("notes %v", it.Notes)
	}
	r := apply(t, e, c, pv)
	if len(r.NeedPassword) != 1 || strings.Contains(vaultLogin(t, e, id), password) {
		t.Fatalf("the saved password followed the camera: %+v", r)
	}
}

func TestReceiveWithoutPassword(t *testing.T) {
	e, c := receiveEnv(t)
	ph := newPhone(t)
	ph.save(map[string]any{"name": "Cổng", "host": "192.168.1.64"})
	code := start(t, c, app.HandoverStartParams{})
	pv, err := open(c, ph.build(code.Link, false))
	if err != nil {
		t.Fatal(err)
	}
	if it := item(t, pv, app.ItemAdd, "Cổng"); !slices.Contains(it.Notes, app.NoteNoPassword) {
		t.Fatalf("notes %v", it.Notes)
	}
	r := apply(t, e, c, pv)
	if !slices.Equal(r.NeedPassword, []string{"Cổng"}) {
		t.Fatalf("result %+v", r)
	}
	id := devices(t, c).Devices[0].ID
	// No attempt is made with an empty password.
	err = call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: id, Channel: 1, Stream: model.StreamSub}, nil)
	wantCode(t, err, rpc.CodeDeviceAuth)
	pw := password
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: id, Password: &pw}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: id, Channel: 1, Stream: model.StreamSub}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestReceiveCodeExpiryAndPort(t *testing.T) {
	now := time.Now()
	clock := &now
	e := newEnv(t, func(d *app.Deps) {
		d.HandoverAddrs = func() []netip.Addr { return []netip.Addr{netip.MustParseAddr("127.0.0.1")} }
		d.Now = func() time.Time { return *clock }
	})
	c := e.connect()
	ph := newPhone(t)
	ph.save(map[string]any{"name": "Cổng", "host": "192.168.1.64"})
	code := start(t, c, app.HandoverStartParams{})
	packet := ph.build(code.Link, true)

	// Closing the screen closes the port, and so does the app going away.
	if err := call(c, app.MethodReceiveStop, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := send(t, code, packet); !errors.Is(err, handover.ErrUnreachable) {
		t.Fatalf("after stop: %v", err)
	}
	other := e.connect()
	code = start(t, other, app.HandoverStartParams{})
	other.Close()
	deadline := time.Now().Add(3 * time.Second)
	for send(t, code, `{}`) == nil || !errors.Is(send(t, code, `{}`), handover.ErrUnreachable) {
		if time.Now().After(deadline) {
			t.Fatal("port left open after the app closed")
		}
		time.Sleep(20 * time.Millisecond)
	}

	later := now.Add(11 * time.Minute)
	clock = &later
	_, err := open(c, packet)
	wantCode(t, err, rpc.CodeInvalid)
	if _, err := e.vault.Get("handover/receive"); err == nil {
		t.Fatal("expired receive key kept")
	}
}
