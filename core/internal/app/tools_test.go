package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func toolsEnv(t *testing.T) *env { return cfgEnv(t) }

func TestToolsScanMarksAddedDevices(t *testing.T) {
	e := newEnv(t, func(d *app.Deps) { d.ScanHosts = fakes.ScanHosts })
	c := e.connect()
	d := e.addHik(c)
	var r app.ToolsScanResult
	if err := call(c, app.MethodToolsScan, app.ToolsScanParams{}, &r); err != nil {
		t.Fatal(err)
	}
	var cam, router *app.ToolHost
	for i := range r.Hosts {
		switch r.Hosts[i].IP {
		case "192.168.1.64":
			cam = &r.Hosts[i]
		case "192.168.1.1":
			router = &r.Hosts[i]
		}
	}
	if cam == nil || cam.DeviceID != d.ID || cam.Kind != model.KindCamera {
		t.Fatalf("camera row: %+v", cam)
	}
	if router == nil || router.DeviceID != "" || router.Kind != model.KindRouter {
		t.Fatalf("router row: %+v", router)
	}
}

func TestToolsConfigureDeviceNotAdded(t *testing.T) {
	e := toolsEnv(t)
	c := e.connect()

	// Wrong login: refused, nothing kept.
	wantCode(t, call(c, app.MethodToolsConnect, app.ToolsConnectParams{Host: "192.168.1.64", Username: "admin", Password: "nope"}, nil), rpc.CodeDeviceAuth)
	wantCode(t, call(c, app.MethodToolsConnect, app.ToolsConnectParams{Host: "not-an-ip", Username: "admin", Password: password}, nil), rpc.CodeInvalid)

	var conn app.ToolsConnectResult
	if err := call(c, app.MethodToolsConnect, app.ToolsConnectParams{Host: "192.168.1.64", Username: "admin", Password: password}, &conn); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(conn.ID, "tool-") || conn.Vendor != model.VendorHikvision || !conn.Caps.Network || conn.DeviceID != "" {
		t.Fatalf("connect: %+v", conn)
	}

	// The config methods take the tool id; channel sections stay hidden.
	var cfg app.DeviceConfig
	if err := call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: conn.ID}, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Network == nil || cfg.Network.Address != "192.168.1.64" || cfg.Caps.Encoding || cfg.Caps.ChannelTitle {
		t.Fatalf("config %+v", cfg)
	}
	if r := setCfg(t, c, conn.ID, 0, app.SecName, "Cổng", false); !r.Applied || e.hik.Config().Name != "Cổng" {
		t.Fatalf("name: %+v", r)
	}

	// A new password updates the tool login, not the vault or the store.
	np := "Moi-Pass2026"
	if err := call(c, app.MethodDevicesPassword, app.PasswordChangeParams{DeviceID: conn.ID, Password: np}, nil); err != nil {
		t.Fatal(err)
	}
	if err := call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: conn.ID, Sections: []string{app.SecName}}, &cfg); err != nil {
		t.Fatalf("tool login not updated to the new password: %v", err)
	}
	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || len(list.Devices) != 0 {
		t.Fatalf("a tool login must not add a device: %+v %v", list.Devices, err)
	}

	// Closed: the id no longer works.
	if err := call(c, app.MethodToolsClose, map[string]string{"id": conn.ID}, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: conn.ID}, nil), rpc.CodeInvalid)
}

func TestToolsConnectAddedDeviceReturnsItsID(t *testing.T) {
	e := toolsEnv(t)
	c := e.connect()
	d := e.addHik(c)
	var conn app.ToolsConnectResult
	if err := call(c, app.MethodToolsConnect, app.ToolsConnectParams{Host: "192.168.1.64", Username: "x", Password: "y"}, &conn); err != nil {
		t.Fatal(err)
	}
	if conn.DeviceID != d.ID || conn.ID != "" {
		t.Fatalf("want the added device, got %+v", conn)
	}
}

func TestToolsNetworkFollowsToolLogin(t *testing.T) {
	e := toolsEnv(t)
	c := e.connect()
	e.hik.OnlyHosts = nil
	var conn app.ToolsConnectResult
	if err := call(c, app.MethodToolsConnect, app.ToolsConnectParams{Host: "192.168.1.64", Vendor: model.VendorHikvision, Username: "admin", Password: password}, &conn); err != nil {
		t.Fatal(err)
	}
	n := e.hik.Config().Net
	n.Address = "192.168.1.70"
	r := setCfg(t, c, conn.ID, 0, app.SecNetwork, n, true)
	if !r.Applied || r.Follow == nil {
		t.Fatalf("network: %+v", r)
	}
	s := waitFollow(t, c, "back")
	if s.DeviceID != conn.ID || s.Host != "192.168.1.70" {
		t.Fatalf("follow: %+v", s)
	}
	var cfg app.DeviceConfig
	if err := call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: conn.ID, Sections: []string{app.SecNetwork}}, &cfg); err != nil || cfg.Network.Address != "192.168.1.70" {
		t.Fatalf("tool login should follow to the new address: %+v %v", cfg.Network, err)
	}
}

func TestToolsActivate(t *testing.T) {
	var kinds []string
	e := newEnv(t, func(d *app.Deps) {
		d.Activate = fakes.Activate
		d.Audit = func(_ context.Context, _ rpc.Actor, kind, target string, detail map[string]any) {
			if _, leaked := detail["password"]; leaked {
				t.Error("audit holds the password")
			}
			kinds = append(kinds, kind+" "+target)
		}
	})
	c := e.connect()
	var r app.ToolsActivateResult
	if err := call(c, app.MethodToolsActivate, app.ToolsActivateParams{Host: "192.168.1.65", Vendor: model.VendorHikvision, Password: "Cam-pass42"}, &r); err != nil {
		t.Fatal(err)
	}
	if r.Username != "admin" {
		t.Fatalf("username %q", r.Username)
	}
	wantCode(t, call(c, app.MethodToolsActivate, app.ToolsActivateParams{Host: "192.168.1.65", Vendor: model.VendorHikvision, Password: "short"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, app.MethodToolsActivate, app.ToolsActivateParams{Host: "192.168.1.64", Vendor: model.VendorHikvision, Password: "Cam-pass42"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, app.MethodToolsActivate, app.ToolsActivateParams{Host: "192.168.1.65", Vendor: model.VendorONVIF, Password: "Cam-pass42"}, nil), rpc.CodeUnsupported)
	if len(kinds) != 3 || kinds[0] != "tools.activate 192.168.1.65" {
		t.Fatalf("audit %v", kinds)
	}
}
