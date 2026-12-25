package stats_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func TestAdjust(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	raw := db.DB()
	if _, err := raw.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 24, 10, 30, 0, 0, time.UTC)
	s := &stats.Store{DB: raw, Now: func() time.Time { return now }}
	for _, o := range []stats.Object{{Class: "car", Dir: "in"}, {Class: "motorcycle", Dir: "out"}} {
		o.DeviceID, o.Channel, o.Kind, o.First, o.Last = "d", 1, "vehicle", now.Add(-time.Minute), now.Add(-time.Minute)
		if _, err := s.Record(ctx, o); err != nil {
			t.Fatal(err)
		}
	}
	ch := stats.Channel{DeviceID: "d", Channel: 1}
	day := now.Truncate(24 * time.Hour)
	q := stats.Query{Channels: []stats.Channel{ch}, From: day, To: now.Add(time.Minute)}
	shown := func() (in, out int) {
		t.Helper()
		r, err := s.Stats(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range r.Totals {
			in, out = in+c.In, out+c.Out
		}
		for _, c := range r.Adjust {
			in, out = in+c.In, out+c.Out
		}
		return in, out
	}
	for _, w := range []stats.Target{{In: 5, Out: 3}, {}, {In: 2}} {
		if err := s.Adjust(ctx, ch, day, map[string]stats.Target{stats.GroupVehicle: w}); err != nil {
			t.Fatal(err)
		}
		if in, out := shown(); in != w.In || out != w.Out {
			t.Fatalf("want %+v, got %d %d", w, in, out)
		}
	}
	if err := s.Adjust(ctx, ch, day, map[string]stats.Target{stats.GroupVehicle: {In: -1}}); err == nil {
		t.Fatal("a negative number was accepted")
	}
	if err := s.ClearAdjust(ctx, ch, day); err != nil {
		t.Fatal(err)
	}
	if in, out := shown(); in != 1 || out != 1 {
		t.Fatalf("after clearing: %d %d", in, out)
	}
}
