package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Channels of two recorders gather in groups and stay in their recorders.
func TestGroupsOfRecorderChannels(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	a := e.addHik(c)
	add := func(p rpc.DevicesAddParams) model.Device {
		t.Helper()
		p.Password = password
		var res rpc.DeviceResult
		if err := call(c, rpc.MethodDevicesAdd, p, &res); err != nil {
			t.Fatal(err)
		}
		return res.Device
	}
	b := add(rpc.DevicesAddParams{Host: "192.168.1.30", Vendor: model.VendorDahua, Username: "admin"})
	cam := add(rpc.DevicesAddParams{RTSPURL: "rtsp://192.168.1.20/a", Name: "Cam"})

	list := func() rpc.DevicesListResult {
		t.Helper()
		var l rpc.DevicesListResult
		if err := call(c, rpc.MethodDevicesList, nil, &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	in := func(d model.Device, ns ...int) (out []model.GroupChannel) {
		for _, n := range ns {
			out = append(out, model.GroupChannel{DeviceID: d.ID, Channel: n})
		}
		return out
	}
	want := func(i int, cs []model.GroupChannel) {
		t.Helper()
		if l := list(); len(l.Groups) <= i || !slices.Equal(l.Groups[i].Channels, cs) {
			t.Fatalf("groups %+v, want %+v in %d", l.Groups, cs, i)
		}
	}
	update := func(id string, cs []model.GroupChannel) error {
		return call(c, app.MethodGroupsUpdate, app.GroupParams{GroupID: id, Name: "Doors", Channels: &cs}, nil)
	}

	// Two channels of one recorder, one of the other, and a camera.
	mixed := append(in(a, 1, 3), in(b, 2)...)
	var g app.GroupResult
	if err := call(c, app.MethodGroupsAdd, app.GroupParams{Name: "Doors", DeviceIDs: []string{cam.ID}, Channels: &mixed}, &g); err != nil {
		t.Fatal(err)
	}
	want(0, mixed)
	for _, d := range list().Devices {
		if d.ID == a.ID && len(d.Channels) != 16 || d.ID == b.ID && len(d.Channels) != 4 {
			t.Fatalf("%s lost channels: %d", d.Name, len(d.Channels))
		}
	}
	// The same channel in a second group.
	first := in(a, 1)
	if err := call(c, app.MethodGroupsAdd, app.GroupParams{Name: "Yard", Channels: &first}, nil); err != nil {
		t.Fatal(err)
	}
	want(1, first)

	// Not there, or a separate camera, which moves in as a device: refused, nothing changes.
	wantCode(t, update(g.Group.ID, in(b, 9)), rpc.CodeNotFound)
	wantCode(t, update(g.Group.ID, in(cam, 1)), rpc.CodeNotFound)
	want(0, mixed)

	// Renaming alone keeps the channels.
	if err := call(c, app.MethodGroupsUpdate, app.GroupParams{GroupID: g.Group.ID, Name: "Gates"}, nil); err != nil {
		t.Fatal(err)
	}
	want(0, mixed)

	// Arranged like any unit, across recorders.
	unit := "g:" + g.Group.ID
	keys := []string{b.ID + ":2", cam.ID + ":1", a.ID + ":3"}
	if err := call(c, rpc.MethodDevicesOrderSet, rpc.DevicesOrderSetParams{UnitID: unit, Keys: keys}, nil); err != nil {
		t.Fatal(err)
	}
	if got := list().Order[unit]; !slices.Equal(got, keys) {
		t.Fatalf("order %v", got)
	}

	// A channel taken out of its recorder leaves the group, also over an edit
	// of the group, and comes back with it.
	if err := call(c, rpc.MethodDevicesChannelsSet, rpc.DevicesChannelsSetParams{DeviceID: a.ID, Remove: []int{3}}, nil); err != nil {
		t.Fatal(err)
	}
	seen := append(in(a, 1), in(b, 2)...)
	want(0, seen)
	if err := update(g.Group.ID, append(in(b, 2, 4), in(a, 1)...)); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodDevicesChannelsSet, rpc.DevicesChannelsSetParams{DeviceID: a.ID, Restore: true}, nil); err != nil {
		t.Fatal(err)
	}
	want(0, append(in(b, 2, 4), in(a, 1, 3)...))

	// Removing a recorder takes its channels along; removing a group keeps the rest.
	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: a.ID}, nil); err != nil {
		t.Fatal(err)
	}
	want(0, in(b, 2, 4))
	want(1, nil)
	if err := call(c, app.MethodGroupsRemove, app.GroupIDParams{GroupID: g.Group.ID}, nil); err != nil {
		t.Fatal(err)
	}
	l := list()
	if len(l.Groups) != 1 || len(l.Devices) != 2 {
		t.Fatalf("after remove %+v", l)
	}
	for _, d := range l.Devices {
		if d.GroupID != "" || d.ID == b.ID && len(d.Channels) != 4 {
			t.Fatalf("after remove %+v", d)
		}
	}
}

// serialByHost is a recorder whose serial number depends on its address.
type serialByHost struct{ *fakes.Driver }

func (d serialByHost) Probe(ctx context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	i, err := d.Driver.Probe(ctx, t)
	if err == nil && t.Host == "192.168.1.99" {
		i.Serial = "OTHER"
	}
	return i, err
}

// A recorder that moved keeps its groups; another one at the new address does not take them over.
func TestGroupChannelsFollowTheRecorder(t *testing.T) {
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(serialByHost{&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password, ChannelCount: 4}})
	})
	c := e.connect()
	var res rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.20", Vendor: model.VendorDahua, Username: "admin", Password: password}, &res); err != nil {
		t.Fatal(err)
	}
	chans := []model.GroupChannel{{DeviceID: res.Device.ID, Channel: 2}}
	if err := call(c, app.MethodGroupsAdd, app.GroupParams{Name: "G", Channels: &chans}, nil); err != nil {
		t.Fatal(err)
	}
	pw := password
	for _, m := range []struct {
		host string
		want int
	}{{"192.168.1.21", 1}, {"192.168.1.99", 0}} {
		if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: res.Device.ID, Host: &m.host, Password: &pw}, nil); err != nil {
			t.Fatal(err)
		}
		var l rpc.DevicesListResult
		if err := call(c, rpc.MethodDevicesList, nil, &l); err != nil || len(l.Groups) != 1 || len(l.Groups[0].Channels) != m.want {
			t.Fatalf("at %s: %+v %v", m.host, l.Groups, err)
		}
	}
}
