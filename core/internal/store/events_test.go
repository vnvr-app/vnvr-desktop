package store

import (
	"context"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestEvents(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, id := range []string{"a1", "b2"} {
		if err := s.PutDevice(ctx, model.Device{ID: id, Host: id, Info: model.DeviceInfo{Vendor: model.VendorDahua}}); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	put := func(e model.Event) model.Event {
		t.Helper()
		out, err := s.PutEvent(ctx, e)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	m := put(model.Event{DeviceID: "a1", Channel: 1, Kind: model.EventMotion, Raw: "VideoMotion", Start: t0})
	if m.ID == 0 {
		t.Fatal("no id")
	}
	ended := m
	ended.ID, ended.End = 0, t0.Add(5*time.Second)
	if got := put(ended); got.ID != m.ID {
		t.Fatalf("end created a new row: %d vs %d", got.ID, m.ID)
	}
	put(model.Event{DeviceID: "a1", Channel: 2, Kind: model.EventLine, Start: t0.Add(time.Minute)})
	put(model.Event{DeviceID: "b2", Channel: 1, Kind: model.EventMotion, Start: t0.Add(2 * time.Minute)})
	old := put(model.Event{DeviceID: "b2", Channel: 1, Kind: model.EventVideoLoss, Start: t0.Add(-40 * 24 * time.Hour)})

	all, err := s.ListEvents(ctx, EventQuery{})
	if err != nil || len(all) != 4 {
		t.Fatalf("%v %v", all, err)
	}
	if all[0].DeviceID != "b2" || all[3].ID != old.ID {
		t.Fatalf("not newest first: %+v", all)
	}
	if !all[2].End.Equal(t0.Add(5*time.Second)) || !all[1].End.IsZero() {
		t.Fatalf("ends: %+v", all)
	}
	for _, c := range []struct {
		q    EventQuery
		want int
	}{
		{EventQuery{DeviceID: "a1"}, 2},
		{EventQuery{DeviceID: "a1", Channel: 2}, 1},
		{EventQuery{Kind: model.EventMotion}, 2},
		{EventQuery{From: t0, To: t0.Add(time.Minute)}, 1},
		{EventQuery{Limit: 3}, 3},
	} {
		got, err := s.ListEvents(ctx, c.q)
		if err != nil || len(got) != c.want {
			t.Errorf("%+v: %d events, want %d (%v)", c.q, len(got), c.want, err)
		}
	}

	if n, err := s.DeleteEventsBefore(ctx, t0.Add(-30*24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("prune: %d %v", n, err)
	}
	if err := s.EndOpenEvents(ctx, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	all, _ = s.ListEvents(ctx, EventQuery{})
	for _, e := range all {
		if e.End.IsZero() {
			t.Fatalf("still open: %+v", e)
		}
	}
	if err := s.DeleteDevice(ctx, "a1"); err != nil {
		t.Fatal(err)
	}
	if left, _ := s.ListEvents(ctx, EventQuery{}); len(left) != 1 {
		t.Fatalf("device removal kept its events: %+v", left)
	}
}
