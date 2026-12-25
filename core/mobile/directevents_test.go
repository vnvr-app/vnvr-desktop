package vnvrmobile

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

type notes struct {
	mu   sync.Mutex
	list []string
}

func (n *notes) OnState(string, string)       {}
func (n *notes) OnTrackClosed(string, string) {}
func (n *notes) OnNotify(method, params string) {
	n.mu.Lock()
	n.list = append(n.list, method+" "+params)
	n.mu.Unlock()
}
func (n *notes) count() int { n.mu.Lock(); defer n.mu.Unlock(); return len(n.list) }

func TestEventLogStartEnd(t *testing.T) {
	var l eventLog
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	a := l.add(model.Event{DeviceID: "d", Channel: 1, Kind: model.EventMotion, Raw: "VideoMotion", Start: t0})
	b := l.add(model.Event{DeviceID: "d", Channel: 2, Kind: model.EventMotion, Raw: "VideoMotion", Start: t0.Add(time.Second)})
	end := l.add(model.Event{DeviceID: "d", Channel: 1, Kind: model.EventMotion, Raw: "VideoMotion", Start: t0, End: t0.Add(5 * time.Second)})
	if a.ID == b.ID || end.ID != a.ID {
		t.Fatalf("ids %d %d end %d", a.ID, b.ID, end.ID)
	}
	all := l.list(rpc.EventsListParams{})
	if len(all) != 2 || all[0].ID != b.ID || all[1].End.IsZero() {
		t.Fatalf("list %+v", all)
	}
	// Filters: channel, day range ([from, to)), AI only (none on the phone).
	if got := l.list(rpc.EventsListParams{DeviceID: "d", Channel: 2}); len(got) != 1 || got[0].ID != b.ID {
		t.Fatalf("channel filter %+v", got)
	}
	if got := l.list(rpc.EventsListParams{From: t0.Add(time.Second), To: t0.Add(time.Hour)}); len(got) != 1 {
		t.Fatalf("range %+v", got)
	}
	if got := l.list(rpc.EventsListParams{To: t0}); len(got) != 0 {
		t.Fatalf("to is exclusive %+v", got)
	}
	if got := l.list(rpc.EventsListParams{Source: model.SourceAI}); len(got) != 0 {
		t.Fatalf("ai %+v", got)
	}
	l.forget("d")
	if got := l.list(rpc.EventsListParams{}); len(got) != 0 {
		t.Fatalf("after forget %+v", got)
	}
}

func TestEventLogBounded(t *testing.T) {
	var l eventLog
	t0 := time.Now()
	for i := range maxDirectEvents + 10 {
		l.add(model.Event{DeviceID: "d", Channel: 1, Kind: model.EventMotion, Start: t0.Add(time.Duration(i) * time.Second)})
	}
	if len(l.events) != maxDirectEvents || len(l.open) != maxDirectEvents {
		t.Fatalf("kept %d events, %d open", len(l.events), len(l.open))
	}
	if got := l.list(rpc.EventsListParams{Limit: 5}); len(got) != 5 || got[0].ID != int64(maxDirectEvents+10) {
		t.Fatalf("newest first %+v", got)
	}
}

// fakeEvents is a driver that sends one event and its end, then holds.
type fakeEvents struct {
	drivers.Driver
	start time.Time
}

func (f fakeEvents) Events(ctx context.Context, _ drivers.Target, emit func(model.Event)) error {
	emit(model.Event{Channel: 3, Kind: model.EventLine, Raw: "CrossLineDetection", Start: f.start})
	emit(model.Event{Channel: 3, Kind: model.EventLine, Raw: "CrossLineDetection", Start: f.start, End: f.start.Add(2 * time.Second)})
	<-ctx.Done()
	return ctx.Err()
}

func TestDirectEventsNotifyAndList(t *testing.T) {
	d := NewDirect()
	defer d.Close()
	n := &notes{}
	d.SetListener(n)
	start := time.Now().UTC().Truncate(time.Millisecond)
	dd := &directDevice{dev: model.Device{ID: "cam1", Host: "192.0.2.1"}, drv: fakeEvents{start: start}}
	d.mu.Lock()
	d.devices["cam1"] = dd
	d.mu.Unlock()
	d.watchEvents(dd)
	for i := 0; i < 200 && n.count() < 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if n.count() != 2 {
		t.Fatalf("notifications %v", n.list)
	}
	var first rpc.EventNotice
	if err := json.Unmarshal([]byte(n.list[0][len("events.new "):]), &first); err != nil || first.Event.DeviceID != "cam1" || first.Event.ID == 0 {
		t.Fatalf("notice %s: %v", n.list[0], err)
	}
	p, _ := json.Marshal(rpc.EventsListParams{DeviceID: "cam1", From: start.Add(-time.Minute), To: start.Add(time.Minute)})
	out, err := d.Call(rpc.MethodEventsList, string(p))
	if err != nil {
		t.Fatal(err)
	}
	var r rpc.EventsListResult
	if err := json.Unmarshal([]byte(out), &r); err != nil || len(r.Events) != 1 || r.Events[0].End.IsZero() || r.Events[0].ID != first.Event.ID {
		t.Fatalf("events.list %s: %v", out, err)
	}
	d.Remove("cam1")
	out, _ = d.Call(rpc.MethodEventsList, string(p))
	if err := json.Unmarshal([]byte(out), &r); err != nil || len(r.Events) != 0 {
		t.Fatalf("after remove %s", out)
	}
}
