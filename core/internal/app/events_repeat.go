package app

import (
	"bytes"
	"context"
	"image/jpeg"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// A device often reports one thing many times: motion that stops and starts
// again, a loose cable, two codes for the same lost camera, or everything still
// going on once more after a reconnect. Those are one event here: it is opened
// again, keeps its id and start, and its length covers all of it.

// repeatRule says when a report goes on with the event before it.
type repeatRule struct {
	gap  time.Duration // longest pause within one event
	span time.Duration // an event that began longer ago is not opened again
}

func repeatsOf(k model.EventKind) repeatRule {
	switch k {
	case model.EventVideoLoss:
		// Covers the wait before a dropped event stream is opened again.
		return repeatRule{gap: 2 * time.Minute, span: 24 * time.Hour}
	case model.EventMotion, model.EventTamper, model.EventOther:
		return repeatRule{gap: 30 * time.Second, span: 10 * time.Minute}
	}
	// Somebody crossing a line or entering: soon after is likely another one.
	return repeatRule{gap: 10 * time.Second, span: 10 * time.Minute}
}

type repeatKey struct {
	device  string
	channel int
	kind    model.EventKind
	raw     string // only for other: its codes have nothing to do with each other
}

type report struct {
	raw   string
	start int64
}

// repeatRun is the latest event of a key and the device's reports in it that
// have not ended.
type repeatRun struct {
	ev   model.Event
	open map[report]struct{}
}

type repeats struct {
	mu   sync.Mutex
	runs map[repeatKey]*repeatRun
	// cut: events from before this are not opened again (the user turned the
	// device's events off).
	cut map[string]time.Time
}

// put stores what a device reported, as a new event or as more of the one
// before. changed is false when there is nothing new to tell.
func (r *repeats) put(ctx context.Context, st store.Store, e model.Event) (stored model.Event, changed bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.runs == nil {
		r.runs = map[repeatKey]*repeatRun{}
	}
	k := repeatKey{e.DeviceID, e.Channel, e.Kind, ""}
	if e.Kind == model.EventOther {
		k.raw = e.Raw
	}
	run := r.runs[k]
	if run == nil {
		run = r.last(ctx, st, k)
	}
	me := report{e.Raw, e.Start.UnixMilli()}
	known, resumed := false, false
	if run != nil {
		_, known = run.open[me]
		known = known || (run.ev.Raw == me.raw && run.ev.Start.UnixMilli() == me.start)
		if !known && !r.continues(run, e) {
			run = nil
		}
	}
	if run == nil {
		run = &repeatRun{ev: e, open: map[report]struct{}{}}
	} else if !known && len(run.open) == 0 {
		resumed = true
	}
	next := run.ev
	if e.End.IsZero() {
		if len(run.open) > 0 {
			run.open[me] = struct{}{}
			return run.ev, false, nil
		}
		next.End = time.Time{}
	} else {
		delete(run.open, me)
		if len(run.open) > 0 {
			return run.ev, false, nil // the other report of it goes on
		}
		if next.End.IsZero() || e.End.After(next.End) {
			next.End = e.End
		}
	}
	next, err = st.PutEvent(ctx, next)
	if err != nil {
		return next, false, err
	}
	if e.End.IsZero() {
		run.open[me] = struct{}{}
	}
	next.Resumed, next.Cut = time.Time{}, false
	run.ev = next
	r.runs[k] = run
	next.Cut = e.Cut
	if resumed {
		next.Resumed = e.Start
	}
	return next, true, nil
}

func (r *repeats) continues(run *repeatRun, e model.Event) bool {
	rule := repeatsOf(e.Kind)
	if e.Start.Before(run.ev.Start) || e.Start.Sub(run.ev.Start) > rule.span {
		return len(run.open) > 0 && !e.Start.Before(run.ev.Start)
	}
	return len(run.open) > 0 || e.Start.Sub(run.ev.End) <= rule.gap
}

// last reads the latest event of k from before VNVR was started.
func (r *repeats) last(ctx context.Context, st store.Store, k repeatKey) *repeatRun {
	now := time.Now()
	l, err := st.ListEvents(ctx, store.EventQuery{DeviceID: k.device, Channel: k.channel, Kind: k.kind, Source: "device",
		From: now.Add(-repeatsOf(k.kind).span), Limit: 50})
	if err != nil {
		return nil
	}
	for _, e := range l {
		if e.Channel != k.channel || (k.raw != "" && e.Raw != k.raw) {
			continue
		}
		if e.End.IsZero() || !e.End.After(r.cut[k.device]) {
			return nil
		}
		return &repeatRun{ev: e, open: map[report]struct{}{}}
	}
	return nil
}

// forget starts anew for a device: what it reports next is a new event.
func (r *repeats) forget(device string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k := range r.runs {
		if k.device == device {
			delete(r.runs, k)
		}
	}
	if r.cut == nil {
		r.cut = map[string]time.Time{}
	}
	r.cut[device] = time.Now()
}

// blackPicture reports whether a JPEG shows nothing: what a recorder answers
// for a camera it has lost or one that is covered. A picture that cannot be
// read is not judged.
func blackPicture(jpg []byte) bool {
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return false
	}
	b := img.Bounds()
	const cols, rows = 96, 54
	lit := 0
	for y := range rows {
		for x := range cols {
			cr, cg, cb, _ := img.At(b.Min.X+(2*x+1)*b.Dx()/(2*cols), b.Min.Y+(2*y+1)*b.Dy()/(2*rows)).RGBA()
			if (299*cr+587*cg+114*cb)/1000>>8 > 24 {
				lit++
			}
		}
	}
	// The recorder may still write the time and the camera's name on it.
	return lit*100 < 3*cols*rows
}
