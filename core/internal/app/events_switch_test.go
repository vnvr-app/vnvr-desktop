package app_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/flows"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	rec "github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/speech"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func (e *env) turnEvents(c *rpc.Client, id string, on bool) model.Device {
	e.t.Helper()
	var r rpc.DeviceResult
	if err := call(c, rpc.MethodDevicesEventsSet, rpc.DevicesEventsSetParams{DeviceID: id, On: on}, &r); err != nil {
		e.t.Fatalf("devices.events.set: %v", err)
	}
	if r.Device.EventsOff == on {
		e.t.Fatalf("answered %+v", r.Device)
	}
	return r.Device
}

func (e *env) storedEvents() []model.Event {
	e.t.Helper()
	l, err := e.store.ListEvents(context.Background(), store.EventQuery{})
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

// Off: no subscription, nothing stored; the open event is ended. On: as before.
func TestDeviceEventsOffAndOn(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	if d.EventsOff {
		t.Fatal("a new device starts with its events off")
	}
	waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	start := time.Now().UTC().Truncate(time.Millisecond)
	e.hik.Emit(model.Event{Channel: 2, Kind: model.EventIntrusion, Raw: "fielddetection", Start: start})
	first := eventNotice(t, c)
	if snap := eventNotice(t, c); !snap.Snapshot {
		t.Fatalf("picture notice %+v", snap)
	}
	// An open AI event is not the device's.
	ai, err := e.store.PutEvent(context.Background(), model.Event{DeviceID: d.ID, Channel: 2, Kind: model.EventPerson, Start: start, Source: model.SourceAI})
	if err != nil {
		t.Fatal(err)
	}

	e.turnEvents(c, d.ID, false)
	if n := e.hik.EventSubscribers(); n != 0 {
		t.Fatalf("%d subscriptions while off", n)
	}
	if end := eventNotice(t, c); end.ID != first.ID || end.End.IsZero() {
		t.Fatalf("the open event was not ended: %+v", end)
	}
	if x, err := e.store.GetEvent(context.Background(), ai.ID); err != nil || !x.End.IsZero() {
		t.Fatalf("the AI's event was touched: %+v %v", x, err)
	}
	e.hik.Emit(model.Event{Channel: 3, Kind: model.EventLine, Raw: "line", Start: start.Add(time.Second)})
	if l := e.storedEvents(); len(l) != 2 {
		t.Fatalf("stored while off: %+v", l)
	}
	e.app.NotifyEvent(ai)
	if n := eventNotice(t, c); n.ID != ai.ID {
		t.Fatalf("the AI's events stopped too: %+v", n)
	}

	e.turnEvents(c, d.ID, true)
	waitFor(t, "subscription again", func() bool { return e.hik.EventSubscribers() == 1 })
	e.hik.Emit(model.Event{Channel: 3, Kind: model.EventLine, Raw: "line", Start: start.Add(2 * time.Second)})
	if n := eventNotice(t, c); n.Channel != 3 || n.Kind != model.EventLine {
		t.Fatalf("after turning on: %+v", n)
	}
	if n := eventNotice(t, c); !n.Snapshot {
		t.Fatalf("no picture after turning on: %+v", n)
	}
	wantCode(t, call(c, rpc.MethodDevicesEventsSet, rpc.DevicesEventsSetParams{DeviceID: "nope"}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodDevicesEventsGet, rpc.DeviceIDParams{DeviceID: "nope"}, nil), rpc.CodeNotFound)
}

// A picture the device is still making when the switch goes off is dropped,
// and those waiting behind it are not asked for.
func TestDeviceEventsOffDropsLatePicture(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	asked, gate := make(chan struct{}, 8), make(chan struct{})
	var n atomic.Int32
	e.hik.OnSnapshot = func() { n.Add(1); asked <- struct{}{}; <-gate }
	now := time.Now()
	for ch := 1; ch <= 3; ch++ {
		e.hik.Emit(model.Event{Channel: ch, Kind: model.EventIntrusion, Raw: "fielddetection", Start: now})
		eventNotice(t, c)
	}
	<-asked
	e.turnEvents(c, d.ID, false) // does not wait for the picture
	close(gate)
	time.Sleep(300 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatalf("%d pictures asked for", n.Load())
	}
	for _, x := range e.storedEvents() {
		if x.Snapshot || x.End.IsZero() {
			t.Fatalf("late picture or open event: %+v", x)
		}
	}
	if l, _ := os.ReadDir(filepath.Join(e.cfg.DataDir, "events")); len(l) != 0 {
		t.Fatalf("picture files: %v", l)
	}
}

// The switch outlives edits, a refresh, a new password and a restart.
func TestDeviceEventsOffStays(t *testing.T) {
	var deps app.Deps
	e := newEnv(t, func(d *app.Deps) { deps = *d })
	c := e.connect()
	d := e.addHik(c)
	waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	e.turnEvents(c, d.ID, false)

	var r rpc.DeviceResult
	if err := call(c, "devices.update", map[string]any{"deviceId": d.ID, "name": "Warehouse", "port": 8080}, &r); err != nil || !r.Device.EventsOff {
		t.Fatalf("edit: %+v %v", r.Device, err)
	}
	if err := call(c, rpc.MethodDevicesRefresh, rpc.DeviceIDParams{DeviceID: d.ID}, &r); err != nil || !r.Device.EventsOff {
		t.Fatalf("refresh: %+v %v", r.Device, err)
	}
	// A copy read before the switch must not turn it back on.
	stale := d
	stale.EventsOff = false
	if err := e.store.PutDevice(context.Background(), stale); err != nil {
		t.Fatal(err)
	}
	if x, _ := e.store.GetDevice(context.Background(), d.ID); !x.EventsOff {
		t.Fatal("a stale copy turned events on")
	}

	e.app.Close()
	again := app.New(deps)
	t.Cleanup(again.Close)
	if err := again.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := e.hik.EventSubscribers(); n != 0 {
		t.Fatalf("%d subscriptions after a restart", n)
	}
}

// Switching while the subscription restarts never leaves one open.
func TestDeviceEventsSwitchRace(t *testing.T) {
	e := newEnv(t)
	c, c2 := e.connect(), e.connect()
	d := e.addHik(c)
	for i := range 20 {
		done := make(chan error, 1)
		go func() {
			done <- call(c2, "devices.update", map[string]any{"deviceId": d.ID, "port": 8000 + i}, nil)
		}()
		e.turnEvents(c, d.ID, false)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if n := e.hik.EventSubscribers(); n != 0 {
			t.Fatalf("round %d: %d subscriptions while off", i, n)
		}
		e.turnEvents(c, d.ID, true)
		waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	}
}

// What relies on the device's events is told before they are turned off, and
// does not run while they are.
func TestDeviceEventsUses(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	get := func() (x rpc.DeviceEventsInfo) {
		t.Helper()
		if err := call(c, rpc.MethodDevicesEventsGet, rpc.DeviceIDParams{DeviceID: d.ID}, &x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	if x := get(); !x.On || len(x.Recording)+len(x.Alerts)+len(x.Flows)+len(x.Clips) != 0 {
		t.Fatalf("nothing set up: %+v", x)
	}

	m := rec.New(rec.Options{Store: e.store, Streams: e.app.RecorderStreams(), DefaultDir: filepath.Join(t.TempDir(), "rec"), Reconcile: time.Hour, Janitor: time.Hour})
	e.app.SetRecorder(m)
	e.app.SetRecordingHost(&fakeBackground{}, func() bool { return false })
	e.app.SetAI(&fakeAI{})
	on := true
	if err := call(c, rpc.MethodRecordingConfigSet, rpc.RecordingConfigSetParams{Enabled: &on}, nil); err != nil {
		t.Fatal(err)
	}
	week := strings.Repeat("c", 167) + "e"
	for _, p := range []rpc.RecordingSettingsSetParams{
		{DeviceID: d.ID, Channel: 1, Enabled: true, Mode: "events"},
		{DeviceID: d.ID, Channel: 2, Enabled: true, Mode: "schedule", Schedule: &week},
		{DeviceID: d.ID, Channel: 3, Enabled: true}, // all the time: needs no events
		{DeviceID: d.ID, Channel: 4, Mode: "events"},
	} {
		if err := call(c, rpc.MethodRecordingSettingsSet, p, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := call(c, rpc.MethodAISettingsSet, rpc.AISettingsPatch{DeviceID: d.ID, Channel: 2, Enabled: ptr(true)}, nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []rpc.AlertRuleSetParams{
		{DeviceID: d.ID, Channel: 5, Scope: alerts.ScopeCamera, Part: &alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventMotion}}},
		{DeviceID: d.ID, Channel: 6, Scope: alerts.ScopeAI, Part: &alerts.Part{Enabled: true, Kinds: []model.EventKind{model.EventPerson}}},
	} {
		if err := call(c, rpc.MethodAlertsRulesSet, p, nil); err != nil {
			t.Fatal(err)
		}
	}
	defer e.app.StartFlows(context.Background(), &speech.Speaker{})()
	flow := func(name, first string, cfg flows.Cfg) rpc.FlowState {
		t.Helper()
		var st rpc.FlowState
		f := flows.Flow{Name: name, On: true, Nodes: []flows.Node{
			{ID: "s", Type: flows.Start, Cfg: flows.Cfg{Cams: []flows.Cam{{Device: d.ID, Channel: 5}}}},
			{ID: "a", Type: first, Cfg: cfg}, {ID: "m", Type: flows.Mark, Cfg: flows.Cfg{Label: "Marked"}},
		}, Edges: []flows.Edge{{ID: "1", From: "s", Port: "out", To: "a"}, {ID: "2", From: "a", Port: "yes", To: "m"}}}
		if err := call(c, rpc.MethodFlowsSave, rpc.FlowsSaveParams{Flow: f, Accept: true}, &st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	yard := flow("Yard", flows.Device, flows.Cfg{Kind: flows.DeviceMotion})
	flow("People", flows.See, flows.Cfg{Class: "person"})

	x := get()
	if !slices.Equal(x.Recording, []rpc.DeviceEventsChannel{{Channel: 1}, {Channel: 2, AI: true}}) || !slices.Equal(x.Alerts, []int{5}) ||
		len(x.Flows) != 1 || x.Flows[0].ID != yard.ID || x.Flows[0].Name != "Yard" {
		t.Fatalf("uses %+v", x)
	}

	marks := func() (n int) {
		for _, x := range e.storedEvents() {
			if x.Raw == "Marked" {
				n++
			}
		}
		return n
	}
	checks := func() int {
		var r rpc.AlertsRecentResult
		if err := call(c, rpc.MethodAlertsRecent, rpc.AlertsRecentParams{}, &r); err != nil {
			t.Fatal(err)
		}
		return len(r.Items)
	}
	now := time.Now()
	e.hik.Emit(model.Event{Channel: 5, Kind: model.EventMotion, Raw: "VMD", Start: now, End: now})
	eventually(t, "the scenario ran", func() bool { return marks() == 1 })
	e.turnEvents(c, d.ID, false)
	if get().On {
		t.Fatal("still on")
	}
	before := checks()
	e.hik.Emit(model.Event{Channel: 5, Kind: model.EventMotion, Raw: "VMD", Start: now.Add(time.Second), End: now.Add(time.Second)})
	time.Sleep(200 * time.Millisecond)
	if marks() != 1 || checks() != before {
		t.Fatalf("while off: %d runs, %d checks (before %d)", marks(), checks(), before)
	}
}
