package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func eventNotice(t *testing.T, c *rpc.Client) model.Event {
	t.Helper()
	n := waitNotify(t, c, rpc.NotifyEventsNew)
	var p rpc.EventNotice
	b, _ := json.Marshal(n.Params)
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p.Event
}

func TestEvents(t *testing.T) {
	e := newEnv(t)
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	c := e.connect()
	d := e.addHik(c)
	waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	// Start again (as at boot): no second subscription.
	if err := e.app.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	start := time.Now().UTC().Truncate(time.Millisecond)
	e.hik.Emit(model.Event{Channel: 2, Kind: model.EventIntrusion, Raw: "fielddetection", Start: start})
	ev := eventNotice(t, c)
	if ev.ID == 0 || ev.DeviceID != d.ID || ev.Channel != 2 || ev.Kind != model.EventIntrusion || !ev.End.IsZero() || !ev.Start.Equal(start) {
		t.Fatalf("start notice %+v", ev)
	}
	// The core then takes a picture and sends the event again with Snapshot.
	if snap := eventNotice(t, c); snap.ID != ev.ID || !snap.Snapshot {
		t.Fatalf("snapshot notice %+v", snap)
	}
	var pic rpc.SnapshotResult
	if err := call(c, rpc.MethodEventsSnapshot, rpc.EventsSnapshotParams{ID: ev.ID}, &pic); err != nil || len(pic.Data) == 0 || !strings.HasPrefix(pic.Mime, "image/") {
		t.Fatalf("events.snapshot: %v (%d bytes, %q)", err, len(pic.Data), pic.Mime)
	}
	wantCode(t, call(c, rpc.MethodEventsSnapshot, rpc.EventsSnapshotParams{ID: 0}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodEventsSnapshot, rpc.EventsSnapshotParams{ID: 99999}, nil), rpc.CodeNotFound)

	e.hik.Emit(model.Event{Channel: 2, Kind: model.EventIntrusion, Raw: "fielddetection", Start: start, End: start.Add(4 * time.Second)})
	end := eventNotice(t, c)
	if end.ID != ev.ID || !end.End.Equal(start.Add(4*time.Second)) || !end.Snapshot {
		t.Fatalf("end notice %+v (start id %d)", end, ev.ID)
	}
	e.hik.Emit(model.Event{Channel: 3, Kind: model.EventLine, Raw: "linedetection", Start: start.Add(time.Second)})
	eventNotice(t, c)

	list := func(p rpc.EventsListParams) []model.Event {
		t.Helper()
		var res rpc.EventsListResult
		if err := call(c, rpc.MethodEventsList, p, &res); err != nil {
			t.Fatalf("events.list: %v", err)
		}
		return res.Events
	}
	from, to := start.Add(-time.Hour), start.Add(time.Hour)
	got := list(rpc.EventsListParams{From: from, To: to})
	if len(got) != 2 || got[0].Kind != model.EventLine || got[1].ID != ev.ID || got[1].End.IsZero() {
		t.Fatalf("list %+v", got)
	}
	if got := list(rpc.EventsListParams{DeviceID: d.ID, Channel: 2, From: from, To: to}); len(got) != 1 {
		t.Fatalf("channel filter %+v", got)
	}
	if got := list(rpc.EventsListParams{Kind: model.EventLine, From: from, To: to, Limit: 5}); len(got) != 1 {
		t.Fatalf("kind filter %+v", got)
	}
	if got := list(rpc.EventsListParams{From: to, To: to.Add(time.Hour)}); len(got) != 0 {
		t.Fatalf("range filter %+v", got)
	}

	for _, p := range []rpc.EventsListParams{
		{To: to},
		{From: to, To: from},
		{Channel: 2, From: from, To: to},
		{Kind: "nope", From: from, To: to},
		{Limit: 5000, From: from, To: to},
		{From: from, To: from.Add(40 * 24 * time.Hour)},
	} {
		wantCode(t, call(c, rpc.MethodEventsList, p, nil), rpc.CodeInvalid)
	}

	if err := call(c, rpc.MethodDevicesRemove, rpc.DeviceIDParams{DeviceID: d.ID}, nil); err != nil {
		t.Fatal(err)
	}
	if n := e.hik.EventSubscribers(); n != 0 {
		t.Fatalf("%d subscriptions after remove", n)
	}
	if got := list(rpc.EventsListParams{From: from, To: to}); len(got) != 0 {
		t.Fatalf("events of a removed device: %+v", got)
	}
	if strings.Contains(e.logs.String(), password) || strings.Contains(e.wire.String(), password) {
		t.Fatal("password leaked")
	}
}

func TestEventsStopOnClose(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	e.addHik(c)
	waitFor(t, "subscription", func() bool { return e.hik.EventSubscribers() == 1 })
	e.app.Close()
	if n := e.hik.EventSubscribers(); n != 0 {
		t.Fatalf("%d subscriptions after Close", n)
	}
}
