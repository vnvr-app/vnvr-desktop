package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// password is unique enough that finding it anywhere is a leak.
const password = "Pw-UNIQUE-7c1e9a"

// syncBuffer is a goroutine-safe bytes.Buffer.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type env struct {
	t       *testing.T
	cfg     ipc.Config
	token   string
	srv     *rpc.Server
	app     *app.App
	vault   *fakes.MemVault
	manager *fakes.Manager
	gateway *fakes.Gateway
	hik     *fakes.Driver
	logs    *syncBuffer
	wire    *syncBuffer // every line the server sent to every client
	audit   *audit.Log
	store   *store.SQLite
}

func newEnv(t *testing.T, opts ...func(*app.Deps)) *env {
	t.Helper()
	// Unix socket paths are limited to ~104 bytes: keep the directory short.
	dir, err := os.MkdirTemp("", "vnvr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })

	e := &env{t: t, logs: &syncBuffer{}, wire: &syncBuffer{},
		vault: fakes.NewMemVault(), manager: fakes.NewManager(), gateway: fakes.NewGateway()}
	e.cfg = ipc.Config{DataDir: dir, PipeName: fmt.Sprintf("vnvr-core-test-%d", time.Now().UnixNano())}
	// Plain handler (no redaction): the code itself must never log secrets.
	log := slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	st, err := store.OpenSQLite(context.Background(), dir+"/core.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })

	e.hik = &fakes.Driver{VendorName: model.VendorHikvision, Username: "admin", Password: password, Codec: "h265", OnlyHosts: []string{"192.168.1.64"}}
	reg := fakes.NewRegistry(
		e.hik,
		&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password, ChannelCount: 4},
		&fakes.Driver{VendorName: model.VendorRTSP, Password: password},
	)
	deps := app.Deps{
		Drivers: reg, Scan: fakes.Scan, Streams: e.manager, Gateway: e.gateway,
		Vault: e.vault, Store: st, Logger: log,
		IdleTimeout: 150 * time.Millisecond,
		CallDir:     dir + "/calls",
		MediaDir:    dir + "/media",
		EventDir:    dir + "/events",
		Pictures:    picdir.New(context.Background(), picdir.Options{Store: st, Default: dir, Logger: log}),
	}
	e.store = st
	e.audit = audit.New(audit.Options{Store: st, Vault: fakes.NewMemVault(), Logger: log})
	deps.Audit = e.audit.Record
	for _, o := range opts {
		o(&deps)
	}
	e.app = app.New(deps)
	t.Cleanup(e.app.Close)

	e.token, err = ipc.WriteToken(e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.srv = rpc.NewServer(rpc.ServerOptions{Token: e.token, CoreVersion: "test", Logger: log})
	e.app.Register(e.srv)
	e.audit.Register(e.srv, audit.ExportDir(dir+"/export"))
	e.audit.Instrument(e.srv, st)
	l, err := ipc.Listen(e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	go e.srv.Serve(l)
	t.Cleanup(func() { e.srv.Close() })
	return e
}

// dial connects without saying hello.
func (e *env) dial() *rpc.Client {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := ipc.Dial(ctx, e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	c := rpc.NewClient(conn, e.wire)
	e.t.Cleanup(func() { c.Close() })
	return c
}

// connect dials and authenticates with the token file, as the UI does.
func (e *env) connect() *rpc.Client {
	e.t.Helper()
	c := e.dial()
	tok, err := ipc.ReadToken(e.cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	var res rpc.HelloResult
	if err := call(c, rpc.MethodHello, rpc.HelloParams{Proto: 1, Client: "test/0", Token: tok}, &res); err != nil {
		e.t.Fatalf("hello: %v", err)
	}
	if res.Proto != 1 || res.Role != "standalone" || res.CoreVersion != "test" {
		e.t.Fatalf("hello result %+v", res)
	}
	return c
}

func call(c *rpc.Client, method string, params, result any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.Call(ctx, method, params, result)
}

func wantCode(t *testing.T, err error, code int) {
	t.Helper()
	var re *rpc.Error
	if !errors.As(err, &re) || re.Code != code {
		t.Fatalf("got error %v, want code %d", err, code)
	}
}

func waitClosed(t *testing.T, c *rpc.Client) {
	t.Helper()
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("connection not closed by the server")
	}
}

func waitNotify(t *testing.T, c *rpc.Client, method string) rpc.Notification {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case n, ok := <-c.Notifications:
			if !ok {
				t.Fatalf("connection closed waiting for %s", method)
			}
			if n.Method == method {
				return n
			}
		case <-timeout:
			t.Fatalf("no %s notification", method)
		}
	}
}

func (e *env) addHik(c *rpc.Client) model.Device {
	e.t.Helper()
	var res rpc.DeviceResult
	err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.64", Vendor: model.VendorHikvision, Username: "admin", Password: password}, &res)
	if err != nil {
		e.t.Fatalf("devices.add: %v", err)
	}
	return res.Device
}

func TestWrongTokenRejected(t *testing.T) {
	e := newEnv(t)

	c := e.dial()
	err := call(c, rpc.MethodHello, rpc.HelloParams{Proto: 1, Client: "x", Token: strings.Repeat("0", 64)}, nil)
	wantCode(t, err, rpc.CodeUnauthorized)
	waitClosed(t, c)

	c = e.dial()
	err = call(c, rpc.MethodDevicesList, nil, nil)
	wantCode(t, err, rpc.CodeUnauthorized)
	waitClosed(t, c)

	c = e.dial()
	err = call(c, rpc.MethodHello, rpc.HelloParams{Proto: 1, Client: "x"}, nil)
	wantCode(t, err, rpc.CodeUnauthorized)
	waitClosed(t, c)

	// The right token still works afterwards.
	c = e.connect()
	if err := call(c, rpc.MethodDevicesList, nil, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.logs.String(), e.token) {
		t.Fatal("token found in logs")
	}
}

func TestProtocolErrors(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	wantCode(t, call(c, "no.such.method", nil, nil), rpc.CodeMethodNotFound)
	wantCode(t, call(c, rpc.MethodDevicesRemove, json.RawMessage(`{"deviceId": 5}`), nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodHello, rpc.HelloParams{Proto: 99, Token: e.token}, nil), rpc.CodeInvalid)
}

func TestDevicesAddListRemove(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	watcher := e.connect()

	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || list.Devices == nil || len(list.Devices) != 0 {
		t.Fatalf("empty list: %+v %v", list, err)
	}

	d := e.addHik(c)
	waitNotify(t, watcher, rpc.NotifyDevicesChanged)
	if len(d.ID) != 6 || d.Info.Vendor != model.VendorHikvision || len(d.Channels) != 16 || d.Port != 80 || d.Name != "FAKE-HIKVISION" {
		t.Fatalf("device %+v", d)
	}
	if keys := e.vault.Keys(); len(keys) != 1 || keys[0] != "device/"+d.ID {
		t.Fatalf("vault keys %v", keys)
	}

	// Vendor auto-detection: the Hikvision fake only knows .64, so .108 is Dahua.
	var res rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Username: "admin", Password: password, Name: "Shop"}, &res); err != nil {
		t.Fatal(err)
	}
	if res.Device.Info.Vendor != model.VendorDahua || res.Device.Name != "Shop" || len(res.Device.Channels) != 4 {
		t.Fatalf("auto-detected %+v", res.Device)
	}

	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || len(list.Devices) != 2 || list.Devices[0].ID != d.ID {
		t.Fatalf("list: %+v %v", list, err)
	}

	// Errors.
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.64", Vendor: model.VendorHikvision, Username: "admin", Password: password}, nil), rpc.CodeInvalid) // duplicate
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.70", Vendor: model.VendorDahua, Username: "admin", Password: "nope"}, nil), rpc.CodeDeviceAuth)
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.70", Vendor: model.VendorDahua, Username: "admin", Password: "locked"}, nil), rpc.CodeDeviceLocked)
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "unreachable.lan", Username: "admin", Password: password}, nil), rpc.CodeUnreachable)
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "", Username: "admin", Password: password}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "h", Vendor: "acme", Password: password}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: "zzzzzz"}, nil), rpc.CodeNotFound)
	if len(e.vault.Keys()) != 2 {
		t.Fatalf("failed adds left vault entries: %v", e.vault.Keys())
	}

	// Refresh.
	if err := call(c, rpc.MethodDevicesRefresh, rpc.DeviceIDParams{DeviceID: d.ID}, &res); err != nil || res.Device.ID != d.ID || len(res.Device.Channels) != 16 {
		t.Fatalf("refresh: %+v %v", res, err)
	}

	// Remove.
	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: d.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || len(list.Devices) != 1 {
		t.Fatalf("after remove: %+v %v", list, err)
	}
	if keys := e.vault.Keys(); len(keys) != 1 || keys[0] == "device/"+d.ID {
		t.Fatalf("vault after remove %v", keys)
	}
}

func TestRTSPDeviceCredentialsStripped(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	var res rpc.DeviceResult
	err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{RTSPURL: "rtsp://viewer:" + password + "@192.168.1.20:8554/live/ch1"}, &res)
	if err != nil {
		t.Fatal(err)
	}
	d := res.Device
	if d.Info.Vendor != model.VendorRTSP || d.RTSPURL != "rtsp://192.168.1.20:8554/live/ch1" || d.Host != "192.168.1.20" || d.Port != 8554 || len(d.Channels) != 1 {
		t.Fatalf("rtsp device %+v", d)
	}
	var lo rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.wire.String(), password) {
		t.Fatal("password on the wire")
	}
}

func TestLiveOpenClose(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)

	var lo rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 3, Stream: model.StreamSub}, &lo); err != nil {
		t.Fatal(err)
	}
	name := "d" + d.ID + "c3s"
	if lo.TrackID == "" || lo.Token == "" || lo.WebRTCURL == "" || lo.MSEURL == "" || !lo.ExpiresAt.After(time.Now()) {
		t.Fatalf("ticket %+v", lo)
	}
	if lo.Codec != "h264" {
		t.Fatalf("codec %q", lo.Codec)
	}
	if !e.manager.Has(name) || e.gateway.Open()[lo.TrackID] != name {
		t.Fatalf("stream %s not ensured/issued: %v %v", name, e.manager.Names(), e.gateway.Open())
	}

	// Main stream codec comes from the manager.
	e.manager.SetCodec("d"+d.ID+"c3m", "h265")
	var lo2 rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 3, Stream: model.StreamMain}, &lo2); err != nil || lo2.Codec != "h265" {
		t.Fatalf("main: %+v %v", lo2, err)
	}

	// A second viewer of the same stream does not re-add it.
	ensures := e.manager.Ensures()
	var lo3 rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 3, Stream: model.StreamSub}, &lo3); err != nil {
		t.Fatal(err)
	}
	if e.manager.Ensures() != ensures || lo3.TrackID == lo.TrackID {
		t.Fatalf("second open: ensures %d→%d", ensures, e.manager.Ensures())
	}

	// With check, a login the device now refuses is reported as such;
	// without it the stream is opened as before (the player finds out).
	var loc rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 3, Stream: model.StreamSub, Check: true}, &loc); err != nil {
		t.Fatalf("check with the right login: %v", err)
	}
	if err := call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: loc.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.hik.ChangePassword(context.Background(), drivers.Target{Host: "192.168.1.64", Creds: model.Credentials{Username: "admin", Password: password}}, "changed-on-camera"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 3, Stream: model.StreamSub, Check: true}, nil), rpc.CodeDeviceAuth)
	if err := e.hik.ChangePassword(context.Background(), drivers.Target{Host: "192.168.1.64", Creds: model.Credentials{Username: "admin", Password: "changed-on-camera"}}, password); err != nil {
		t.Fatal(err)
	}

	// Errors.
	wantCode(t, call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 17, Stream: model.StreamSub}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: "hd"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: "nope", Channel: 1, Stream: model.StreamSub}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: "nope"}, nil), rpc.CodeNotFound)

	// Another client cannot close our track.
	other := e.connect()
	wantCode(t, call(other, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: lo.TrackID}, nil), rpc.CodeNotFound)

	// Closing one of two viewers keeps the stream; closing both idles it out.
	if err := call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: lo.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !e.manager.Has(name) {
		t.Fatal("stream removed while still watched")
	}
	if err := call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: lo3.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	if !e.manager.Has(name) {
		t.Fatal("stream removed before the idle timeout")
	}
	// Reopening within the idle window cancels removal.
	var lo4 rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 3, Stream: model.StreamSub}, &lo4); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !e.manager.Has(name) {
		t.Fatal("stream removed although reopened")
	}
	if err := call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: lo4.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if e.manager.Has(name) {
		t.Fatal("idle stream not removed")
	}

	// Disconnecting closes the client's tracks.
	c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for len(e.gateway.Open()) > 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if open := e.gateway.Open(); len(open) != 0 {
		t.Fatalf("tracks left open after disconnect: %v", open)
	}
}

func TestRemoveDeviceClosesTracks(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	var lo rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: d.ID}, nil); err != nil {
		t.Fatal(err)
	}
	n := waitNotify(t, c, rpc.NotifyStreamState)
	var st rpc.StreamStateNotice
	b, _ := json.Marshal(n.Params)
	_ = json.Unmarshal(b, &st)
	if st.TrackID != lo.TrackID || st.State != "closed" {
		t.Fatalf("stream.state %+v", st)
	}
	if len(e.manager.Names()) != 0 || len(e.gateway.Open()) != 0 {
		t.Fatalf("leftovers: %v %v", e.manager.Names(), e.gateway.Open())
	}
}

func TestSnapshotScanSettings(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)

	var snap rpc.SnapshotResult
	if err := call(c, rpc.MethodSnapshotGet, rpc.SnapshotParams{DeviceID: d.ID, Channel: 2}, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Mime != "image/jpeg" || len(snap.Data) < 4 || snap.Data[0] != 0xFF {
		t.Fatalf("snapshot %+v", snap)
	}

	var scan rpc.DiscoveryScanResult
	if err := call(c, rpc.MethodDiscoveryScan, rpc.DiscoveryScanParams{TimeoutMs: 500}, &scan); err != nil || len(scan.Found) != 3 {
		t.Fatalf("scan %+v %v", scan, err)
	}
	wantCode(t, call(c, rpc.MethodDiscoveryScan, rpc.DiscoveryScanParams{TimeoutMs: -1}, nil), rpc.CodeInvalid)

	var sv rpc.SettingResult
	if err := call(c, rpc.MethodSettingsGet, rpc.SettingsGetParams{Key: "ui.theme"}, &sv); err != nil || sv.Value != "" {
		t.Fatalf("unset setting %+v %v", sv, err)
	}
	for k, v := range map[string]string{"ui.theme": "dark", "ui.language": "vi", "ui.wall.layout": "16", "ui.wall.tourSeconds": "0", "ui.custom.thing": "x"} {
		if err := call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: k, Value: v}, nil); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
		if err := call(c, rpc.MethodSettingsGet, rpc.SettingsGetParams{Key: k}, &sv); err != nil || sv.Value != v {
			t.Fatalf("get %s: %+v %v", k, sv, err)
		}
	}
	for k, v := range map[string]string{"ui.theme": "pink", "ui.wall.layout": "5", "ui.wall.tourSeconds": "-1", "Bad Key": "x"} {
		wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: k, Value: v}, nil), rpc.CodeInvalid)
	}
}

// TestPasswordNeverLeaks drives every method that touches credentials and
// checks the password is absent from every byte sent to clients and every log line.
func TestPasswordNeverLeaks(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	_ = call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.70", Vendor: model.VendorDahua, Username: "admin", Password: password + "x"}, nil)
	_ = call(c, rpc.MethodDevicesList, nil, nil)
	_ = call(c, rpc.MethodDevicesRefresh, rpc.DeviceIDParams{DeviceID: d.ID}, nil)
	var lo rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: model.StreamMain}, &lo); err != nil {
		t.Fatal(err)
	}
	_ = call(c, rpc.MethodSnapshotGet, rpc.SnapshotParams{DeviceID: d.ID, Channel: 1}, nil)
	_ = call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: lo.TrackID}, nil)
	_ = call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: d.ID}, nil)

	// The fake source URL really does hold the password, so this is a real check.
	wire, logs := e.wire.String(), e.logs.String()
	if wire == "" || logs == "" {
		t.Fatal("nothing captured")
	}
	if strings.Contains(wire, password) {
		t.Fatal("password found in a response or notification")
	}
	if strings.Contains(logs, password) {
		t.Fatal("password found in logs")
	}
	if strings.Contains(wire, "rtsp://admin") || strings.Contains(logs, "rtsp://admin") {
		t.Fatal("credentialed source URL leaked")
	}
}

func ptrI(n int) *int { return &n }

// Every kind of device can be edited after it is added: name, address,
// stream address, login and camera group.
func TestDevicesEditEveryKind(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	watcher := e.connect()

	// A recorder reached by host and port: move it to another address.
	e.hik.SetOnlyHosts([]string{"192.168.1.64", "192.168.1.65"})
	nvr := e.addHik(c)
	var res rpc.DeviceResult
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: nvr.ID, Host: ptrS("192.168.1.65:8080"), Name: ptrS("Kho")}, &res); err != nil {
		t.Fatal(err)
	}
	waitNotify(t, watcher, rpc.NotifyDevicesChanged)
	if res.Device.Host != "192.168.1.65" || res.Device.Port != 8080 || res.Device.Name != "Kho" || len(res.Device.Channels) != 16 {
		t.Fatalf("moved recorder %+v", res.Device)
	}
	// An address that does not answer is refused and nothing changes.
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: nvr.ID, Host: ptrS("unreachable.lan")}, nil), rpc.CodeUnreachable)
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: nvr.ID, Port: ptrI(70000)}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: nvr.ID, RTSPURL: ptrS("rtsp://x/y")}, nil), rpc.CodeInvalid)
	if d, _ := e.store.GetDevice(context.Background(), nvr.ID); d.Host != "192.168.1.65" || d.Port != 8080 {
		t.Fatalf("failed edit changed the device %+v", d)
	}

	// An RTSP camera: its single channel carries the camera's own name.
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{RTSPURL: "rtsp://192.168.1.20:554/Streaming/Channels/101", Username: "admin", Password: password, Name: "Cổng trước"}, &res); err != nil {
		t.Fatal(err)
	}
	cam := res.Device
	if len(cam.Channels) != 1 || cam.Channels[0].Name != "Cổng trước" {
		t.Fatalf("camera channel %+v", cam.Channels)
	}
	// New stream address, with a login typed into it: the login goes to
	// the vault, never into the stored address.
	url := "rtsp://viewer:" + password + "@192.168.1.21:8554/Streaming/Channels/102"
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: cam.ID, RTSPURL: &url, Name: ptrS("Cổng sau")}, &res); err != nil {
		t.Fatal(err)
	}
	if d := res.Device; d.RTSPURL != "rtsp://192.168.1.21:8554/Streaming/Channels/102" || d.Host != "192.168.1.21" || d.Port != 8554 || d.Channels[0].Name != "Cổng sau" {
		t.Fatalf("edited camera %+v", d)
	}
	if b, _ := e.vault.Get("device/" + cam.ID); !strings.Contains(string(b), `"viewer"`) {
		t.Fatalf("vault login not updated: %s", b)
	}
	if strings.Contains(e.wire.String(), password) || strings.Contains(e.logs.String(), password) {
		t.Fatal("password leaked")
	}
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: cam.ID, RTSPURL: ptrS("http://192.168.1.21/")}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: cam.ID, Host: ptrS("192.168.1.22")}, nil), rpc.CodeInvalid)

	// A second camera may not take the first one's address.
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{RTSPURL: "rtsp://192.168.1.30/live", Password: password}, &res); err != nil {
		t.Fatal(err)
	}
	cam2 := res.Device
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: cam2.ID, RTSPURL: ptrS("rtsp://192.168.1.21:8554/Streaming/Channels/102")}, nil), rpc.CodeInvalid)

	// A rename of a camera renames its channel.
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: cam2.ID, Name: ptrS("Sân")}, &res); err != nil || res.Device.Channels[0].Name != "Sân" {
		t.Fatalf("rename camera %+v %v", res.Device, err)
	}
}

// Cameras gather in groups; a recorder cannot join one; removing a group
// keeps its cameras.
func TestCameraGroups(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	nvr := e.addHik(c)
	var res rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{RTSPURL: "rtsp://192.168.1.20/a", Password: password, Name: "A"}, &res); err != nil {
		t.Fatal(err)
	}
	a := res.Device

	var g app.GroupResult
	if err := call(c, app.MethodGroupsAdd, app.GroupParams{Name: "  Nhà kho  ", DeviceIDs: []string{a.ID}}, &g); err != nil || g.Group.Name != "Nhà kho" || g.Group.ID == "" {
		t.Fatalf("groups.add %+v %v", g, err)
	}
	wantCode(t, call(c, app.MethodGroupsAdd, app.GroupParams{Name: " "}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, app.MethodGroupsAdd, app.GroupParams{Name: "X", DeviceIDs: []string{nvr.ID}}, nil), rpc.CodeInvalid)

	// Added straight into the group.
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{RTSPURL: "rtsp://192.168.1.21/b", Password: password, Name: "B", GroupID: g.Group.ID}, &res); err != nil || res.Device.GroupID != g.Group.ID {
		t.Fatalf("add into group %+v %v", res.Device, err)
	}
	b := res.Device
	wantCode(t, call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{RTSPURL: "rtsp://192.168.1.22/c", Password: password, GroupID: "nope00"}, nil), rpc.CodeNotFound)
	// A recorder cannot join; nothing is left behind by the refused add.
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: nvr.ID, GroupID: &g.Group.ID}, nil), rpc.CodeInvalid)

	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || len(list.Groups) != 1 || list.Groups[0].ID != g.Group.ID || len(list.Devices) != 3 {
		t.Fatalf("list %+v %v", list, err)
	}
	for _, d := range list.Devices {
		if want := map[string]string{a.ID: g.Group.ID, b.ID: g.Group.ID, nvr.ID: ""}[d.ID]; d.GroupID != want {
			t.Fatalf("%s in group %q, want %q", d.Name, d.GroupID, want)
		}
	}

	// Out of the group, then rename and remove it.
	empty := ""
	var left rpc.DeviceResult
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: a.ID, GroupID: &empty}, &left); err != nil || left.Device.GroupID != "" || left.Device.ID != a.ID {
		t.Fatalf("leave group %+v %v", left.Device, err)
	}
	if err := call(c, app.MethodGroupsUpdate, app.GroupParams{GroupID: g.Group.ID, Name: "Kho"}, &g); err != nil || g.Group.Name != "Kho" {
		t.Fatalf("rename %+v %v", g, err)
	}
	if err := call(c, app.MethodGroupsRemove, app.GroupIDParams{GroupID: g.Group.ID}, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, call(c, app.MethodGroupsRemove, app.GroupIDParams{GroupID: g.Group.ID}, nil), rpc.CodeNotFound)
	list = rpc.DevicesListResult{}
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || len(list.Groups) != 0 || len(list.Devices) != 3 {
		t.Fatalf("after remove %+v %v", list, err)
	}
	for _, d := range list.Devices {
		if d.GroupID != "" {
			t.Fatalf("%s kept a removed group", d.Name)
		}
	}
}
