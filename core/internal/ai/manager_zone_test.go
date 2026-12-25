package ai

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// The fake stream's person walks left to right with feet at y 0.83: the
// right part of the frame is reached after about 2.6 s.
func TestManagerZoneFilterAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.OpenSQLite(ctx, filepath.Join(dir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dev := model.Device{ID: "abc234", Host: "10.0.0.1", Info: model.DeviceInfo{Vendor: model.VendorDahua}, Channels: []model.Channel{{Index: 1}}}
	if err := st.PutDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	right := zone.Zone{ID: "gate", Points: []zone.Point{{X: 0.45, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}, {X: 0.45, Y: 1}}}
	if err := PutSettings(ctx, st, dev.ID, 1, ChannelSettings{Enabled: true, Kinds: []string{"person"}, Zones: []zone.Zone{right}}); err != nil {
		t.Fatal(err)
	}
	events := make(chan model.Event, 16)
	fs := &fakeStreams{recEnded: make(chan struct{}, 4)}
	t.Setenv("VNVR_AI_FAKE_SIDECAR", "1")
	m := New(Options{Binary: os.Args[0], Store: st, Streams: fs, EventDir: filepath.Join(dir, "events"),
		Notify: func(e model.Event) { events <- e }, Format: "ppm", Clock: "media", Backoff: 50 * time.Millisecond})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()

	var start model.Event
	select {
	case start = <-events:
	case <-time.After(20 * time.Second):
		t.Fatal("no event")
	}
	if !slices.Equal(start.Zones, []string{"gate"}) || start.Kind != model.EventPerson {
		t.Fatalf("start %+v", start)
	}
	// Drain the end.
	select {
	case <-events:
	case <-time.After(20 * time.Second):
		t.Fatal("no end")
	}

	// A zone the person never stands in: the session is opened again with
	// the new filter, and nothing is reported.
	sky := zone.Zone{ID: "sky", Points: []zone.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 0.3}, {X: 0, Y: 0.3}}}
	if err := PutSettings(ctx, st, dev.ID, 1, ChannelSettings{Enabled: true, Zones: []zone.Zone{sky}}); err != nil {
		t.Fatal(err)
	}
	m.Changed()
	select {
	case <-fs.recEnded:
	case <-time.After(10 * time.Second):
		t.Fatal("old session not closed after the settings changed")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		fs.mu.Lock()
		n := fs.acquired
		fs.mu.Unlock()
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("channel not reopened")
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case e := <-events:
		t.Fatalf("event outside every zone: %+v", e)
	case <-time.After(3 * time.Second):
	}
}

func TestChannelEventsCooldown(t *testing.T) {
	c := &channelEvents{cooldown: 30 * time.Second, lastStart: map[model.EventKind]time.Time{}}
	t0 := time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)
	if !c.cooled(model.EventPerson, t0) || c.cooled(model.EventPerson, t0.Add(10*time.Second)) {
		t.Fatal("second person within the cooldown kept")
	}
	if !c.cooled(model.EventVehicle, t0.Add(10*time.Second)) {
		t.Fatal("another kind is not held back")
	}
	if !c.cooled(model.EventPerson, t0.Add(31*time.Second)) {
		t.Fatal("after the cooldown")
	}
	none := &channelEvents{lastStart: map[model.EventKind]time.Time{}}
	if !none.cooled(model.EventPerson, t0) || !none.cooled(model.EventPerson, t0) {
		t.Fatal("no cooldown holds nothing back")
	}
}

func TestSettingsNormalizeAndFilter(t *testing.T) {
	cs := ChannelSettings{Enabled: true}
	if err := cs.Normalize(); err != nil || cs.Sensitivity != zone.Medium || cs.Filter() != nil {
		t.Fatalf("A1 settings: %+v %v", cs, err)
	}
	cs.Sensitivity = zone.High
	if f := cs.Filter(); f == nil || f.Sensitivity != zone.High {
		t.Fatalf("filter %+v", f)
	}
	bad := ChannelSettings{Sensitivity: "max"}
	if bad.Normalize() == nil {
		t.Fatal("bad sensitivity")
	}
	// Unreadable limits in a stored value fall back to A1 behaviour.
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.SetSetting(ctx, settingKey("d", 1), `{"enabled":true,"sensitivity":"max"}`)
	if got, _ := GetSettings(ctx, st, "d", 1); !got.Enabled || got.Sensitivity != zone.Medium {
		t.Fatalf("fallback %+v", got)
	}
	if err := PutSettings(ctx, st, "d", 1, ChannelSettings{CooldownSec: zone.MaxCooldown + 1}); err == nil {
		t.Fatal("cooldown limit")
	}
}
