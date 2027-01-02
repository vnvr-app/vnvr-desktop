package drivers

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// EventSource is the optional capability to receive the device's own events
// (motion, line crossing, video loss...) as they happen.
type EventSource interface {
	// Events holds one subscription open and calls emit for every change
	// until the connection drops or ctx ends; it then returns why (ctx.Err()
	// once ctx ends). An event is emitted when it starts (End zero) and once
	// more when it ends, with the same Channel, Kind, Raw and Start. Events
	// still open when the connection drops are ended first. DeviceID is left
	// empty: the caller knows which device it subscribed to. emit is never
	// called concurrently.
	//
	// Events does not reconnect: WatchEvents does, with backoff.
	Events(ctx context.Context, t Target, emit func(model.Event)) error
}

type eventKey struct {
	channel int
	kind    model.EventKind
	raw     string
}

type openEvent struct {
	ev   model.Event
	seen time.Time
}

// EventTracker turns a device's start/stop (or repeated "active") signals into
// model.Event start and end emits. It is safe for concurrent use; emit is
// called with the tracker's lock held, so emits are ordered.
type EventTracker struct {
	mu   sync.Mutex
	emit func(model.Event)
	idle time.Duration
	open map[eventKey]*openEvent
	stop chan struct{}
	done bool
	// Now is the clock; tests may replace it before the first call.
	Now func() time.Time
}

// NewEventTracker returns a tracker that emits through emit. With idle > 0 an
// active event that is not repeated within idle is ended (devices that send
// "active" every second and never send "inactive"); call Close to stop it.
func NewEventTracker(emit func(model.Event), idle time.Duration) *EventTracker {
	t := &EventTracker{emit: emit, idle: idle, open: map[eventKey]*openEvent{}, stop: make(chan struct{}), Now: time.Now}
	if idle > 0 {
		go func() {
			tk := time.NewTicker(max(idle/4, 10*time.Millisecond))
			defer tk.Stop()
			for {
				select {
				case <-t.stop:
					return
				case <-tk.C:
					t.Expire()
				}
			}
		}()
	}
	return t
}

func (t *EventTracker) now() time.Time { return t.Now().UTC().Truncate(time.Millisecond) }

// Active reports that an event is going on: it starts one unless it is
// already open, in which case it is only kept alive.
func (t *EventTracker) Active(channel int, kind model.EventKind, raw string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return
	}
	now := t.now()
	k := eventKey{channel, kind, raw}
	if o := t.open[k]; o != nil {
		o.seen = now
		return
	}
	o := &openEvent{ev: model.Event{Channel: channel, Kind: kind, Raw: raw, Start: now}, seen: now}
	t.open[k] = o
	t.emit(o.ev)
}

// Inactive ends the event if it is open; otherwise it does nothing (devices
// send "inactive" as a heartbeat too).
func (t *EventTracker) Inactive(channel int, kind model.EventKind, raw string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return
	}
	k := eventKey{channel, kind, raw}
	if o := t.open[k]; o != nil {
		delete(t.open, k)
		t.end(o, t.now())
	}
}

// Pulse reports an event that has no duration: it starts and ends at once
// (one emit with End == Start).
func (t *EventTracker) Pulse(channel int, kind model.EventKind, raw string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return
	}
	now := t.now()
	t.emit(model.Event{Channel: channel, Kind: kind, Raw: raw, Start: now, End: now})
}

// Expire ends the events not seen for longer than idle.
func (t *EventTracker) Expire() {
	if t.idle <= 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for k, o := range t.open {
		if now.Sub(o.seen) > t.idle {
			delete(t.open, k)
			// It ended some time after it was last reported.
			t.end(o, o.seen.Add(min(t.idle, time.Second)))
		}
	}
}

// Close ends every open event now and stops the tracker.
func (t *EventTracker) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		return
	}
	t.done = true
	close(t.stop)
	now := t.now()
	for k, o := range t.open {
		delete(t.open, k)
		o.ev.Cut = true
		t.end(o, now)
	}
}

func (t *EventTracker) end(o *openEvent, at time.Time) {
	ev := o.ev
	if at.Before(ev.Start) {
		at = ev.Start
	}
	ev.End = at
	t.emit(ev)
}

// WatchOptions tunes WatchEvents. Zero values mean the defaults.
type WatchOptions struct {
	MinBackoff  time.Duration // first wait after a failure (1 s)
	MaxBackoff  time.Duration // longest wait after network failures (1 min)
	AuthBackoff time.Duration // wait after a refused login or an unsupported device (15 min)
	// Healthy is how long a connection must last for the backoff to reset (1 min).
	Healthy time.Duration
	// OnError hears each failure and the wait before the next try.
	OnError func(err error, retryIn time.Duration)
}

// WatchEvents keeps src.Events connected for t until ctx ends. After a
// failure it waits MinBackoff, doubling up to MaxBackoff; a refused login
// or ErrUnsupported waits AuthBackoff, so retries never lock the device's
// account.
func WatchEvents(ctx context.Context, src EventSource, t Target, emit func(model.Event), o WatchOptions) {
	if o.MinBackoff <= 0 {
		o.MinBackoff = time.Second
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = time.Minute
	}
	if o.AuthBackoff <= 0 {
		o.AuthBackoff = 15 * time.Minute
	}
	if o.Healthy <= 0 {
		o.Healthy = time.Minute
	}
	wait := o.MinBackoff
	for ctx.Err() == nil {
		started := time.Now()
		err := src.Events(ctx, t, emit)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= o.Healthy {
			wait = o.MinBackoff
		}
		next := wait
		switch {
		case errors.Is(err, ErrAuth), errors.Is(err, ErrLocked), errors.Is(err, ErrUnsupported):
			next = o.AuthBackoff
		default:
			wait = min(wait*2, o.MaxBackoff)
		}
		if err == nil {
			err = errors.New("event stream ended")
		}
		if o.OnError != nil {
			o.OnError(err, next)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(next):
		}
	}
}
