package vnvrmobile

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Events of devices added on the phone. Each device whose driver can send its
// own events (motion, line crossing, video loss...) is watched while the app
// runs, like the desktop does for its devices; nothing is written to the
// phone: the newest maxDirectEvents stay in memory. The app gets each one as
// OnNotify("events.new", {"event": ...}) (hubId "direct" in the native
// bridge) and lists them with Call("events.list", ...), with the Hub
// protocol's shapes. Ids are unique within this Direct; an event is sent
// again with its end, under the same id. There are no pictures
// (events.snapshot): "snapshot" is never set.

const maxDirectEvents = 1000

type eventLog struct {
	mu     sync.Mutex
	next   int64
	events []model.Event                 // oldest first
	open   map[openKey]int64             // event start -> id, until it ends
	subs   map[string]context.CancelFunc // device id -> its watch
}

type openKey struct {
	device  string
	channel int
	kind    model.EventKind
	raw     string
	start   time.Time
}

// add stores e (a start or an end) and returns it with its id.
func (l *eventLog) add(e model.Event) model.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open = map[openKey]int64{}
	}
	k := openKey{e.DeviceID, e.Channel, e.Kind, e.Raw, e.Start.UTC()}
	if id, ok := l.open[k]; ok {
		e.ID = id
		if !e.End.IsZero() {
			delete(l.open, k)
		}
		for i := len(l.events) - 1; i >= 0; i-- {
			if l.events[i].ID == id {
				l.events[i] = e
				return e
			}
		}
		// Dropped from memory meanwhile: keep the end as a new entry.
	} else {
		l.next++
		e.ID = l.next
		if e.End.IsZero() {
			l.open[k] = e.ID
		}
	}
	l.events = append(l.events, e)
	if n := len(l.events) - maxDirectEvents; n > 0 {
		for _, old := range l.events[:n] {
			delete(l.open, openKey{old.DeviceID, old.Channel, old.Kind, old.Raw, old.Start.UTC()})
		}
		l.events = append([]model.Event(nil), l.events[n:]...)
	}
	return e
}

// list answers events.list: events that started in [From, To), newest
// first, at most Limit (default 200, at most 1000).
func (l *eventLog) list(p rpc.EventsListParams) []model.Event {
	limit := p.Limit
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, maxDirectEvents)
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []model.Event{}
	for i := len(l.events) - 1; i >= 0 && len(out) < limit; i-- {
		e := l.events[i]
		switch {
		case p.DeviceID != "" && e.DeviceID != p.DeviceID,
			p.DeviceID != "" && p.Channel != 0 && e.Channel != p.Channel,
			p.Kind != "" && e.Kind != p.Kind,
			p.Source == model.SourceAI, // the phone runs no detection
			!p.From.IsZero() && e.Start.Before(p.From),
			!p.To.IsZero() && !e.Start.Before(p.To):
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.After(out[j].Start) })
	return out
}

// forget drops what is kept for a removed device and stops its watch.
func (l *eventLog) forget(id string) {
	l.mu.Lock()
	cancel := l.subs[id]
	delete(l.subs, id)
	kept := l.events[:0]
	for _, e := range l.events {
		if e.DeviceID != id {
			kept = append(kept, e)
		}
	}
	l.events = kept
	for k := range l.open {
		if k.device == id {
			delete(l.open, k)
		}
	}
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// stopAll stops every watch (Close).
func (l *eventLog) stopAll() {
	l.mu.Lock()
	subs := l.subs
	l.subs = nil
	l.mu.Unlock()
	for _, c := range subs {
		c()
	}
}

// watchEvents (re)starts the event watch of dd when its driver can send
// events. A device added again (new login, new address) gets a new watch.
func (d *Direct) watchEvents(dd *directDevice) {
	src, ok := dd.drv.(drivers.EventSource)
	if !ok {
		return
	}
	t, err := d.target(dd)
	if err != nil {
		return
	}
	id := dd.dev.ID
	ctx, cancel := context.WithCancel(context.Background())
	d.ev.mu.Lock()
	if d.ev.subs == nil {
		d.ev.subs = map[string]context.CancelFunc{}
	}
	old := d.ev.subs[id]
	d.ev.subs[id] = cancel
	d.ev.mu.Unlock()
	if old != nil {
		old()
	}
	go drivers.WatchEvents(ctx, src, t, func(e model.Event) {
		e.DeviceID = id
		d.emitEvent(d.ev.add(e))
	}, drivers.WatchOptions{
		OnError: func(err error, retry time.Duration) {
			d.log.Debug("direct events: connection lost", "device", id, "err", rpc.Redact(err.Error()), "retryIn", retry)
		},
	})
}

func (d *Direct) emitEvent(e model.Event) {
	d.mu.Lock()
	l := d.listener
	d.mu.Unlock()
	if l == nil {
		return
	}
	b, err := json.Marshal(rpc.EventNotice{Event: e})
	if err == nil {
		l.OnNotify(rpc.NotifyEventsNew, string(b))
	}
}

func (d *Direct) eventsList(raw json.RawMessage) (any, error) {
	var p rpc.EventsListParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	return rpc.EventsListResult{Events: d.ev.list(p)}, nil
}
