package app_test

import (
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestSiteAddToComputer(t *testing.T) {
	dir := t.TempDir()
	e := newEnv(t, func(d *app.Deps) { d.SiteDir = dir })
	c := e.connect()

	save := func(fields map[string]any) string {
		t.Helper()
		var res struct {
			Device struct {
				ID string `json:"id"`
			} `json:"device"`
		}
		d := map[string]any{"name": "Gate", "link": "address", "vendor": "hikvision", "host": "192.168.1.64", "user": "admin"}
		for k, v := range fields {
			d[k] = v
		}
		if err := call(c, "site.device.save", d, &res); err != nil {
			t.Fatal(err)
		}
		return res.Device.ID
	}
	add := func(id string, out any) error {
		return call(c, "site.device.addToComputer", map[string]string{"id": id}, out)
	}

	wantCode(t, add("nothing", nil), rpc.CodeNotFound)
	wantCode(t, add(save(map[string]any{"host": "192.168.1.65"}), nil), rpc.CodeInvalid) // no password
	wantCode(t, add(save(map[string]any{"host": "192.168.1.66", "vendor": "xmeye", "password": password}), nil), rpc.CodeUnsupported)

	id := save(map[string]any{"password": password})
	var res rpc.DeviceResult
	if err := add(id, &res); err != nil {
		t.Fatal(err)
	}
	if res.Device.Name != "Gate" || res.Device.Host != "192.168.1.64" {
		t.Fatalf("added %+v", res.Device)
	}
	wantCode(t, add(id, nil), rpc.CodeInvalid) // already added

	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Devices) != 1 {
		t.Fatalf("devices: %d", len(list.Devices))
	}
	if strings.Contains(e.wire.String(), password) || strings.Contains(e.logs.String(), password) {
		t.Fatal("the password left the core")
	}
}
