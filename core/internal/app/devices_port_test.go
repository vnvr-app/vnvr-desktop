package app_test

import (
	"context"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// movedPort is a recorder whose API is on port 8081. On any other port only
// its first channel is seen, as over RTSP. It tells its port when tells is set.
type movedPort struct {
	*fakes.Driver
	tells bool
}

func (m *movedPort) Probe(ctx context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	i, err := m.Driver.Probe(ctx, t)
	if err == nil && t.Port != 8081 {
		i = &model.DeviceInfo{Vendor: i.Vendor, ChannelCount: 1, NoAPI: true}
	}
	return i, err
}

func (m *movedPort) Channels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	c, err := m.Driver.Channels(ctx, t)
	if err == nil && t.Port != 8081 {
		c = c[:1]
	}
	return c, err
}

func (m *movedPort) FindPort(context.Context, drivers.Target) int {
	if m.tells {
		return 8081
	}
	return 0
}

func TestRecorderOnAnotherPort(t *testing.T) {
	drv := &movedPort{Driver: &fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password, ChannelCount: 4}, tells: true}
	e := newEnv(t, func(d *app.Deps) { d.Drivers = fakes.NewRegistry(drv) })
	c := e.connect()
	add := func(host string, port int) (model.Device, error) {
		var res rpc.DeviceResult
		err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: host, Port: port, Vendor: model.VendorDahua, Username: "admin", Password: password}, &res)
		return res.Device, err
	}

	// By IP alone: every channel, and the right port is kept.
	d, err := add("192.168.1.20", 0)
	if err != nil || len(d.Channels) != 4 || d.Port != 8081 || d.Info.NoAPI {
		t.Fatalf("added %+v, %v", d, err)
	}
	// Again, at the wrong port: the same recorder.
	_, err = add("192.168.1.20", 0)
	wantCode(t, err, rpc.CodeInvalid)

	// One that does not tell its port is added with what is seen, and says so.
	drv.tells = false
	d, err = add("192.168.1.21", 0)
	if err != nil || len(d.Channels) != 1 || d.Port != 80 || !d.Info.NoAPI {
		t.Fatalf("added %+v, %v", d, err)
	}
	// Reading it again later finds the rest.
	drv.tells = true
	var res rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesRefresh, rpc.DeviceIDParams{DeviceID: d.ID}, &res); err != nil {
		t.Fatal(err)
	}
	if d = res.Device; len(d.Channels) != 4 || d.Port != 8081 || d.Info.NoAPI {
		t.Fatalf("read again %+v", d)
	}
}
