package vnvrmobile

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestCameraBehind(t *testing.T) {
	d, _ := newDirect(t)
	add := func(id, name, host string, vendor model.Vendor, channels ...string) *directDevice {
		dd := &directDevice{dev: model.Device{ID: id, Name: name, Host: host, Link: model.LinkDirect, Info: model.DeviceInfo{Vendor: vendor}}}
		for i, n := range channels {
			dd.dev.Channels = append(dd.dev.Channels, model.Channel{Index: i + 1, Name: n})
		}
		d.devices[id] = dd
		return dd
	}
	rec := add("rec", "Home", "10.0.0.2", model.VendorDahua, "Gate", "Yard", "Roof")
	if d.cameraBehind(rec, drivers.Target{}, 1) != nil {
		t.Fatal("found a camera where there is none")
	}
	gate := add("a", "gate ", "10.0.0.9", model.VendorDahua, "Channel 1")
	add("b", "Yard", "10.0.0.8", model.VendorHikvision, "x")
	add("c", "Roof", "10.0.0.6", model.VendorDahua, "x")
	add("d", "Roof", "10.0.0.7", model.VendorDahua, "x")

	// The recorder says where they are: names do not count.
	rec.hosts = map[int]dahua.Behind{2: {Host: "10.0.0.9"}, 1: {Host: "10.0.0.50"}}
	if got := d.cameraBehind(rec, drivers.Target{}, 2); got != gate {
		t.Fatalf("by address: %+v", got)
	}
	if got := d.cameraBehind(rec, drivers.Target{}, 1); got != nil {
		t.Fatalf("another camera at that address: %+v", got)
	}
	// It does not say: by name, when it is certain.
	rec.hosts = map[int]dahua.Behind{}
	if got := d.cameraBehind(rec, drivers.Target{}, 1); got != gate {
		t.Fatalf("by name: %+v", got)
	}
	for ch := 2; ch <= 3; ch++ { // another maker's; two of that name
		if got := d.cameraBehind(rec, drivers.Target{}, ch); got != nil {
			t.Fatalf("channel %d: %+v", ch, got)
		}
	}
	if got := d.cameraBehind(gate, drivers.Target{}, 1); got != nil {
		t.Fatalf("a camera is no recorder: %+v", got)
	}
}
