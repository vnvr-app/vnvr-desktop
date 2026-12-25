package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
)

func TestPlaybackSpeedValidation(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	start := time.Now().Add(-time.Hour)
	for _, s := range []int{-1, 3, 16} {
		err := call(c, rpc.MethodPlaybackOpen, rpc.PlaybackOpenParams{DeviceID: d.ID, Channel: 1, Start: start, Speed: s}, nil)
		wantCode(t, err, rpc.CodeInvalid)
	}
	// This env has no speed proxy: faster playback is unsupported.
	err := call(c, rpc.MethodPlaybackOpen, rpc.PlaybackOpenParams{DeviceID: d.ID, Channel: 1, Start: start, Speed: 4}, nil)
	wantCode(t, err, rpc.CodeUnsupported)
}

// recorder is the fake Dahua driver plus playback.
type recorder struct{ *fakes.Driver }

func (recorder) Recordings(context.Context, drivers.Target, int, time.Time, time.Time) ([]model.Recording, error) {
	return nil, nil
}

func (recorder) PlaybackSource(_ context.Context, t drivers.Target, ch int, _ time.Time, _ model.StreamKind) (string, error) {
	return "rtsp://admin:" + password + "@" + t.Host + ":554/cam/playback?channel=1", nil
}

func TestPlaybackSpeedGoesThroughProxy(t *testing.T) {
	proxy := rtspscale.New(nil)
	t.Cleanup(proxy.Close)
	e := newEnv(t, func(d *app.Deps) {
		d.Drivers = fakes.NewRegistry(recorder{&fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: password}})
		d.Speed = proxy
	})
	c := e.connect()
	var res rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.108", Vendor: model.VendorDahua, Username: "admin", Password: password}, &res); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(res.Device.Capabilities, model.CapSpeed) || !slices.Contains(res.Device.Capabilities, model.CapPlayback) {
		t.Fatalf("capabilities %v", res.Device.Capabilities)
	}
	start := time.Now().Add(-time.Hour)
	for _, speed := range []int{0, 4} {
		before := e.manager.Sources()
		if err := call(c, rpc.MethodPlaybackOpen, rpc.PlaybackOpenParams{DeviceID: res.Device.ID, Channel: 1, Start: start, Speed: speed}, nil); err != nil {
			t.Fatalf("speed %d: %v", speed, err)
		}
		var src string
		for name, s := range e.manager.Sources() {
			if _, ok := before[name]; !ok {
				src = s
			}
		}
		local := strings.HasPrefix(src, "rtsp://127.0.0.1:")
		if speed == 4 && (!local || strings.Contains(src, password) || strings.Contains(src, "admin")) {
			t.Fatalf("speed 4 source %q", src)
		}
		if speed == 0 && local {
			t.Fatalf("speed 1 went through the proxy: %q", src)
		}
	}
}
