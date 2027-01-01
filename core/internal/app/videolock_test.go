package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
)

const videoKey = "S3cretKey"

// sealedProxy answers Look for a device whose encryption password is key;
// "" for a device that does not encrypt.
type sealedProxy struct {
	*rtspscale.Proxy
	mu    sync.Mutex
	key   string
	looks int
}

func (p *sealedProxy) set(key string) { p.mu.Lock(); p.key = key; p.mu.Unlock() }

func (p *sealedProxy) count() int { p.mu.Lock(); defer p.mu.Unlock(); return p.looks }

func (p *sealedProxy) Look(_ context.Context, _, key string) (rtspscale.Seal, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.looks++
	switch {
	case p.key == "":
		return rtspscale.Seal{Clear: true}, nil
	case p.key == "srtp":
		return rtspscale.Seal{Foreign: true}, nil
	case key == "":
		return rtspscale.Seal{Video: true}, nil
	case key == p.key:
		return rtspscale.Seal{Video: true, Key: rtspscale.KeyFits}, nil
	}
	return rtspscale.Seal{Video: true, Key: rtspscale.KeyWrong}, nil
}

func sealedEnv(t *testing.T, key string) (*env, *sealedProxy) {
	p := &sealedProxy{Proxy: rtspscale.New(nil), key: key}
	t.Cleanup(p.Close)
	return newEnv(t, func(d *app.Deps) { d.Speed = p }), p
}

func TestAddEncryptedDevice(t *testing.T) {
	e, _ := sealedEnv(t, videoKey)
	c := e.connect()
	p := rpc.DevicesAddParams{Host: "192.168.1.64", Vendor: model.VendorHikvision, Username: "admin", Password: password, AskVideoKey: true}
	add := func() (model.Device, error) {
		var res rpc.DeviceResult
		err := call(c, rpc.MethodDevicesAdd, p, &res)
		return res.Device, err
	}
	_, err := add()
	wantCode(t, err, rpc.CodeVideoKey)
	p.VideoKey = "wrong"
	_, err = add()
	wantCode(t, err, rpc.CodeVideoKey)
	p.VideoKey = videoKey
	d, err := add()
	if err != nil || d.Info.VideoLock != model.VideoLockOpen {
		t.Fatalf("%+v, %v", d.Info, err)
	}
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: model.StreamMain}, nil); err != nil {
		t.Fatal(err)
	}
	for name, src := range e.manager.Sources() {
		if !strings.HasPrefix(src, "rtsp://127.0.0.1:") {
			t.Fatalf("%s does not go through the proxy", name)
		}
	}
	if s := e.logs.String() + e.wireAnswers(); strings.Contains(s, videoKey) {
		t.Fatal("the video password was logged or answered")
	}
}

// wireAnswers is what the core sent, without what the client sent.
func (e *env) wireAnswers() string {
	var b strings.Builder
	for _, l := range strings.Split(e.wire.String(), "\n") {
		if !strings.Contains(l, `"method":"devices.`) {
			b.WriteString(l)
		}
	}
	return b.String()
}

func TestSkippedKeyIsAskedForOnLiveAndSetLater(t *testing.T) {
	e, p := sealedEnv(t, videoKey)
	c := e.connect()
	var res rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesAdd, rpc.DevicesAddParams{Host: "192.168.1.64", Vendor: model.VendorHikvision, Username: "admin", Password: password}, &res); err != nil {
		t.Fatal(err)
	}
	if res.Device.Info.VideoLock != model.VideoLockNeeded {
		t.Fatalf("%+v", res.Device.Info)
	}
	id := res.Device.ID
	open := func(check bool) error {
		return call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: id, Channel: 1, Stream: model.StreamMain, Check: check}, nil)
	}
	before := p.count()
	for range 5 {
		wantCode(t, open(false), rpc.CodeVideoKey)
	}
	if n := p.count() - before; n != 1 {
		t.Fatalf("looked %d times for five tiles", n)
	}
	wrong, right, none := "wrong", videoKey, ""
	wantCode(t, call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: id, VideoKey: &wrong}, nil), rpc.CodeVideoKey)
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: id, VideoKey: &right}, &res); err != nil {
		t.Fatal(err)
	}
	if res.Device.Info.VideoLock != model.VideoLockOpen {
		t.Fatalf("%+v", res.Device.Info)
	}
	if err := open(false); err != nil {
		t.Fatal(err)
	}
	// Another login keeps the video password.
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: id, VideoKey: &none}, &res); err != nil {
		t.Fatal(err)
	}
	if res.Device.Info.VideoLock != model.VideoLockNeeded {
		t.Fatalf("%+v", res.Device.Info)
	}
}

func TestEncryptionTurnedOnAndOffAtTheDevice(t *testing.T) {
	e, p := sealedEnv(t, "")
	c := e.connect()
	d := e.addHik(c)
	if d.Info.VideoLock != model.VideoLockNone {
		t.Fatalf("%+v", d.Info)
	}
	open := func(check bool) error {
		return call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: model.StreamMain, Check: check}, nil)
	}
	before := p.count()
	if err := open(false); err != nil || p.count() != before {
		t.Fatalf("a first open looked at the video: %v", err)
	}
	p.set(videoKey)
	wantCode(t, open(true), rpc.CodeVideoKey)
	waitNotify(t, c, rpc.NotifyDevicesChanged)
	got, err := e.store.GetDevice(context.Background(), d.ID)
	if err != nil || got.Info.VideoLock != model.VideoLockNeeded {
		t.Fatalf("%+v, %v", got, err)
	}
	p.set("srtp")
	e.app.ForgetVideoLock(d.ID)
	wantCode(t, open(false), rpc.CodeUnsupported)
	p.set("")
	e.app.ForgetVideoLock(d.ID)
	if err := open(false); err != nil {
		t.Fatalf("encryption turned off, still shut: %v", err)
	}
}

func sealedRecorder() app.Registry {
	return fakes.NewRegistry(recorder{&fakes.Driver{VendorName: model.VendorHikvision, Username: "admin", Password: password}})
}

func TestEncryptedRecording(t *testing.T) {
	p := &sealedProxy{Proxy: rtspscale.New(nil)}
	t.Cleanup(p.Close)
	e := newEnv(t, func(d *app.Deps) { d.Drivers = sealedRecorder(); d.Speed = p })
	c := e.connect()
	d := e.addHik(c)
	open := func(check bool) error {
		return call(c, rpc.MethodPlaybackOpen, rpc.PlaybackOpenParams{DeviceID: d.ID, Channel: 1, Start: time.Now().Add(-time.Hour), Check: check}, nil)
	}
	if err := open(false); err != nil {
		t.Fatal(err)
	}
	// Recorded while the encryption was on, which is off now.
	p.set(videoKey)
	wantCode(t, open(true), rpc.CodeVideoKey)
	if got, _ := e.store.GetDevice(context.Background(), d.ID); got.Info.VideoLock != model.VideoLockNone {
		t.Fatalf("an old recording marked the device: %+v", got.Info)
	}
	key := videoKey
	if err := call(c, app.MethodDevicesUpdate, app.DevicesUpdateParams{DeviceID: d.ID, VideoKey: &key}, nil); err != nil {
		t.Fatal(err)
	}
	if err := open(true); err != nil {
		t.Fatal(err)
	}
}
