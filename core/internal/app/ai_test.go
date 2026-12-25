package app_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

type fakeAI struct {
	changed  int
	restarts int
	status   ai.Status
	chans    []ai.ChannelState

	mu    sync.Mutex
	held  [][]ai.HoldChannel // every Hold call
	holds int                // holds not released yet
}

func (f *fakeAI) liveHolds() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.holds
}

func (f *fakeAI) Changed()                    { f.changed++ }
func (f *fakeAI) Status() ai.Status           { return f.status }
func (f *fakeAI) Channels() []ai.ChannelState { return f.chans }
func (f *fakeAI) Restart()                    { f.restarts++ }
func (f *fakeAI) Hold(chans []ai.HoldChannel) func() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.held = append(f.held, chans)
	f.holds++
	return func() {
		f.mu.Lock()
		f.holds--
		f.mu.Unlock()
	}
}

func TestAISettings(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)

	// No detector on this core: settings still work, available is false.
	var res rpc.AISettingsResult
	if err := call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 1}, &res); err != nil {
		t.Fatal(err)
	}
	if res.Enabled || res.Available || res.Error == "" {
		t.Fatalf("default %+v", res)
	}

	f := &fakeAI{status: ai.Status{Running: true, Provider: "coreml"}}
	e.app.SetAI(f)
	if err := call(c, rpc.MethodAISettingsSet, rpc.AISettingsSetParams{DeviceID: d.ID, Channel: 1, Enabled: true}, &res); err != nil {
		t.Fatal(err)
	}
	if !res.Enabled || !res.Available || !res.Running || res.Provider != "coreml" || f.changed != 1 {
		t.Fatalf("after set %+v (changed %d)", res, f.changed)
	}
	if err := call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 1}, &res); err != nil || !res.Enabled {
		t.Fatalf("get after set %+v %v", res, err)
	}
	// Other channels stay off.
	if err := call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 2}, &res); err != nil || res.Enabled {
		t.Fatalf("channel 2 %+v %v", res, err)
	}
	wantCode(t, call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 0}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 99}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodAISettingsSet, rpc.AISettingsSetParams{DeviceID: "nope", Channel: 1}, nil), rpc.CodeNotFound)
}

type fakeAssets struct {
	ready, supported bool
	installs         int
	removed          int
}

func (f *fakeAssets) Ready() bool     { return f.ready }
func (f *fakeAssets) Supported() bool { return f.supported }
func (f *fakeAssets) Install()        { f.installs++ }
func (f *fakeAssets) Remove() error   { f.ready = false; f.removed++; return nil }
func (f *fakeAssets) Progress() rpc.AIDownload {
	if f.installs > 0 {
		return rpc.AIDownload{State: "downloading", Received: 10, Total: 100}
	}
	return rpc.AIDownload{State: "idle"}
}

// Turning AI on where the models are missing starts the download; the
// missing files are reported as a download, not as an error.
func TestAIDownloadOnFirstUse(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	e.app.SetAI(&fakeAI{status: ai.Status{Error: ai.ErrNoAssets}})
	fa := &fakeAssets{supported: true}
	e.app.SetAIAssets(fa)

	var res rpc.AISettingsResult
	if err := call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 1}, &res); err != nil {
		t.Fatal(err)
	}
	if fa.installs != 0 || res.Download == nil || res.Download.State != "idle" || !res.Available || res.Error != "" {
		t.Fatalf("before %+v (installs %d)", res, fa.installs)
	}
	if err := call(c, rpc.MethodAISettingsSet, rpc.AISettingsSetParams{DeviceID: d.ID, Channel: 1, Enabled: true}, &res); err != nil {
		t.Fatal(err)
	}
	if fa.installs != 1 || res.Download == nil || res.Download.State != "downloading" {
		t.Fatalf("after enable %+v (installs %d)", res, fa.installs)
	}
	// Turning it off does not download; ai.download retries on demand.
	_ = call(c, rpc.MethodAISettingsSet, rpc.AISettingsSetParams{DeviceID: d.ID, Channel: 2, Enabled: false}, &res)
	var p rpc.AIDownload
	if err := call(c, rpc.MethodAIDownload, struct{}{}, &p); err != nil || fa.installs != 2 || p.State != "downloading" {
		t.Fatalf("ai.download %+v %v (installs %d)", p, err, fa.installs)
	}
	fa.ready = true
	res = rpc.AISettingsResult{}
	if err := call(c, rpc.MethodAISettingsGet, rpc.AIChannelParams{DeviceID: d.ID, Channel: 1}, &res); err != nil || res.Download != nil {
		t.Fatalf("ready %+v %v", res, err)
	}
	fa.supported, fa.ready = false, false
	wantCode(t, call(c, rpc.MethodAIDownload, struct{}{}, nil), rpc.CodeUnsupported)
}

// The AI holds a channel's sub stream like a viewer without a ticket: it
// stays in go2rtc while held and idles out after release.
func TestAIStreamsHoldTheStream(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	s := e.app.AIStreams()
	name, release, err := s.Acquire(context.Background(), d.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if name != "d"+d.ID+"c1s" || !e.manager.Has(name) {
		t.Fatalf("stream %q not in go2rtc", name)
	}
	// A viewer opening and closing the same stream does not remove it.
	var tk rpc.LiveOpenResult
	if err := call(c, rpc.MethodLiveOpen, rpc.LiveOpenParams{DeviceID: d.ID, Channel: 1, Stream: "sub"}, &tk); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodLiveClose, rpc.LiveCloseParams{TrackID: tk.Ticket.TrackID}, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond) // > IdleTimeout
	if !e.manager.Has(name) {
		t.Fatal("stream removed while the AI holds it")
	}
	release()
	release() // twice is harmless
	waitFor(t, "idle removal", func() bool { return !e.manager.Has(name) })
	if _, _, err := s.Acquire(context.Background(), d.ID, 99); err == nil {
		t.Fatal("acquired a channel that does not exist")
	}
}
