package app_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestSiteFieldChecksAndChanges(t *testing.T) {
	e := newEnv(t, cfgDeps, func(d *app.Deps) { d.SiteDir = t.TempDir() })
	c := e.connect()
	added := e.addHik(c)

	save := func(host, pw string) string {
		t.Helper()
		var r struct {
			Device struct {
				ID string `json:"id"`
			} `json:"device"`
		}
		err := call(c, "site.device.save", map[string]any{"name": "Gate " + host, "link": "address", "vendor": "hikvision",
			"host": host, "user": "admin", "password": pw}, &r)
		if err != nil || r.Device.ID == "" {
			t.Fatalf("save: %+v %v", r, err)
		}
		return r.Device.ID
	}
	id := save("192.168.1.64", password)
	bare := save("192.168.1.65", "")

	answer := func(method string, params map[string]any) (string, error) {
		t.Helper()
		var raw json.RawMessage
		err := call(c, method, params, &raw)
		for _, secret := range []string{password, "Moi-Pass2026"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("%s answered a password: %s", method, raw)
			}
		}
		return string(raw), err
	}

	out, err := answer(app.MethodSiteCheck, map[string]any{"deviceId": id})
	if err != nil || !strings.Contains(out, `"reachable":true`) {
		t.Fatalf("check: %v %s", err, out)
	}
	// No saved password: nothing is tried against the device.
	out, err = answer(app.MethodSiteCheck, map[string]any{"deviceId": bare})
	if err != nil || !strings.Contains(out, `"code":"no_password"`) {
		t.Fatalf("check without a password: %v %s", err, out)
	}
	_, err = answer(app.MethodSiteCheck, map[string]any{"deviceId": "nope"})
	wantCode(t, err, rpc.CodeNotFound)

	out, err = answer(app.MethodSiteConnect, map[string]any{"deviceId": id})
	if err != nil || !strings.Contains(out, `"password":true`) || !strings.Contains(out, `"viewer":false`) {
		t.Fatalf("connect: %v %s", err, out)
	}
	_, err = answer(app.MethodSiteViewer, map[string]any{"deviceId": id, "newUser": "xem", "newPassword": "View-Pass2026"})
	wantCode(t, err, rpc.CodeUnsupported)

	out, err = answer(app.MethodSitePassword, map[string]any{"deviceId": id, "newPassword": "Moi-Pass2026"})
	if err != nil || out != `{"verified":true}` {
		t.Fatalf("password: %v %s", err, out)
	}
	// The book and the camera of this computer both follow.
	if out, err = answer(app.MethodSiteCheck, map[string]any{"deviceId": id}); err != nil || !strings.Contains(out, `"reachable":true`) {
		t.Fatalf("check after the change: %v %s", err, out)
	}
	if err := call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: added.ID, Sections: []string{app.SecName}}, nil); err != nil {
		t.Fatalf("added device kept the old password: %v", err)
	}

	var cfg app.DeviceConfig
	if err := call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: added.ID, Sections: []string{app.SecNetwork}}, &cfg); err != nil {
		t.Fatal(err)
	}
	n := *cfg.Network
	e.hik.SetOnlyHosts(nil) // the fake moves
	n.Address = "192.168.1.90"
	out, err = answer(app.MethodSiteNetwork, map[string]any{"deviceId": id, "network": n})
	if err != nil || out != `{"host":"192.168.1.90","state":"back"}` {
		t.Fatalf("network: %v %s", err, out)
	}
	if out, err = answer("site.store.snapshot", nil); err != nil || !strings.Contains(out, `"host":"192.168.1.90"`) {
		t.Fatalf("book: %v %s", err, out)
	}
	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || list.Devices[0].Host != "192.168.1.90" {
		t.Fatalf("added device: %+v %v", list.Devices, err)
	}
	for _, secret := range []string{password, "Moi-Pass2026"} {
		if strings.Contains(e.logs.String(), secret) {
			t.Fatal("a password was logged")
		}
	}
}
