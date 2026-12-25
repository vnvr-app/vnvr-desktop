package ai

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func TestHoldAnalysesChannelsUntilReleased(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dev := model.Device{ID: "abc234", Host: "10.0.0.1", Info: model.DeviceInfo{Vendor: model.VendorDahua},
		Channels: []model.Channel{{Index: 1}, {Index: 2}}}
	if err := st.PutDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	// Channel 1: AI on for people only, inside a zone of the user's.
	zones := []zone.Zone{{ID: "gate", Name: "Gate", Points: []zone.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}}}}
	if err := PutSettings(ctx, st, dev.ID, 1, ChannelSettings{Enabled: true, Kinds: []string{"person"}, Sensitivity: zone.High, Zones: zones}); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Store: st})
	want := func() map[chanKey]ChannelSettings {
		t.Helper()
		w, err := m.wanted(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if w := want(); len(w) != 1 || len(w[chanKey{"abc234", 1}].Kinds) != 1 {
		t.Fatalf("before any hold: %+v", w)
	}

	release := m.Hold([]HoldChannel{{"abc234", 1}, {"abc234", 2}, {"gone", 1}})
	w := want()
	if len(w) != 2 {
		t.Fatalf("held: want 2 channels (the unknown one left out), got %+v", w)
	}
	if c1 := w[chanKey{"abc234", 1}]; c1.Kinds != nil || c1.Sensitivity != zone.High || len(c1.Zones) != 1 {
		t.Fatalf("a channel with AI on keeps its sensitivity and zones but looks for every class: %+v", c1)
	}
	if c2 := w[chanKey{"abc234", 2}]; !c2.Enabled || c2.Sensitivity != zone.Medium || c2.Kinds != nil {
		t.Fatalf("a channel with AI off gets the defaults: %+v", c2)
	}
	if cs, _ := GetSettings(ctx, st, dev.ID, 2); cs.Enabled {
		t.Fatal("a hold must not change the stored settings")
	}

	// Two holds of one channel: it stays until both are released.
	again := m.Hold([]HoldChannel{{"abc234", 2}})
	release()
	release() // twice is fine
	if w := want(); len(w) != 2 || len(w[chanKey{"abc234", 1}].Kinds) != 1 {
		t.Fatalf("after the first release: %+v", w)
	}
	again()
	if w := want(); len(w) != 1 {
		t.Fatalf("after both releases: %+v", w)
	}
}

// Paused, no channel runs but the settings stay; a live search still holds
// its channels.
func TestPauseStopsEveryChannel(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dev := model.Device{ID: "abc234", Host: "10.0.0.1", Info: model.DeviceInfo{Vendor: model.VendorDahua}, Channels: []model.Channel{{Index: 1}, {Index: 2}}}
	if err := st.PutDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	for _, ch := range []int{1, 2} {
		if err := PutSettings(ctx, st, dev.ID, ch, ChannelSettings{Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	m := New(Options{Store: st})
	if w, _ := m.wanted(ctx); len(w) != 2 {
		t.Fatalf("running: %+v", w)
	}
	if err := st.SetSetting(ctx, PausedKey, "1"); err != nil {
		t.Fatal(err)
	}
	if !Paused(ctx, st) {
		t.Fatal("paused")
	}
	if w, _ := m.wanted(ctx); len(w) != 0 {
		t.Fatalf("paused: %+v", w)
	}
	release := m.Hold([]HoldChannel{{"abc234", 2}})
	if w, _ := m.wanted(ctx); len(w) != 1 {
		t.Fatalf("a live search still runs: %+v", w)
	}
	release()
	if cs, _ := GetSettings(ctx, st, dev.ID, 1); !cs.Enabled {
		t.Fatal("pausing keeps the settings")
	}
	if err := st.SetSetting(ctx, PausedKey, "0"); err != nil {
		t.Fatal(err)
	}
	if w, _ := m.wanted(ctx); len(w) != 2 {
		t.Fatalf("resumed: %+v", w)
	}
}
