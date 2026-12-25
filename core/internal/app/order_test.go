package app_test

import (
	"reflect"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestDevicesOrder(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	put := func(d model.Device) {
		t.Helper()
		if err := e.store.PutDevice(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	put(model.Device{ID: "n1", Name: "NVR", Channels: []model.Channel{{Index: 1}, {Index: 2}, {Index: 3}}})
	put(model.Device{ID: "c1", Name: "A", Channels: []model.Channel{{Index: 1}}})
	put(model.Device{ID: "c2", Name: "B", Channels: []model.Channel{{Index: 1}}})
	var g app.GroupResult
	if err := call(c, app.MethodGroupsAdd, app.GroupParams{Name: "Kho", DeviceIDs: []string{"c1", "c2"}}, &g); err != nil {
		t.Fatal(err)
	}
	set := func(unit string, keys ...string) error {
		return call(c, rpc.MethodDevicesOrderSet, rpc.DevicesOrderSetParams{UnitID: unit, Keys: keys}, nil)
	}
	order := func() map[string][]string {
		t.Helper()
		var r rpc.DevicesListResult
		if err := call(c, rpc.MethodDevicesList, struct{}{}, &r); err != nil {
			t.Fatal(err)
		}
		return r.Order
	}
	if o := order(); len(o) != 0 {
		t.Fatalf("never arranged: %v", o)
	}
	gid := "g:" + g.Group.ID
	if err := set("n1", "n1:3", "n1:1"); err != nil {
		t.Fatal(err)
	}
	if err := set(gid, "c2:1", "c1:1"); err != nil {
		t.Fatal(err)
	}
	if o := order(); !reflect.DeepEqual(o, map[string][]string{"n1": {"n1:3", "n1:1"}, gid: {"c2:1", "c1:1"}}) {
		t.Fatalf("order %v", o)
	}
	wantCode(t, set("n1", "c1:1"), rpc.CodeInvalid)
	wantCode(t, set("nope", "c1:1"), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodSettingsSet, rpc.SettingsSetParams{Key: "devices.order", Value: "{}"}, nil), rpc.CodeInvalid)

	// A camera that is removed leaves the order; no keys clears one unit's.
	if err := e.store.DeleteDevice(t.Context(), "c2"); err != nil {
		t.Fatal(err)
	}
	if err := set("n1"); err != nil {
		t.Fatal(err)
	}
	if o := order(); !reflect.DeepEqual(o, map[string][]string{gid: {"c1:1"}}) {
		t.Fatalf("order %v", o)
	}
}
