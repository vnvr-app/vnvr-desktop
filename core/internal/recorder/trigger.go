package recorder

import (
	"slices"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Recording triggers (recordings.trigger).
const (
	TriggerContinuous = "continuous"
	TriggerEvent      = "event"
)

// maxEventActive treats an event as ended this long after it started when
// its end never comes (a lost connection to the device).
const maxEventActive = 30 * time.Minute

// defaultRingBytes bounds a channel's pre-event buffer: 30 s of an 8 Mbit/s
// main stream plus a long keyframe interval fits.
const defaultRingBytes = 48 << 20

// trigger is a channel's event state: the events going on and when the last
// one ended. Events may arrive more than once (a later state, a picture
// added), so they are keyed by id.
type trigger struct {
	active map[int64]time.Time // id → start
	ended  map[int64]time.Time // id → end, to ignore a late repeat of the start
	last   time.Time           // latest end
}

func newTrigger() *trigger {
	return &trigger{active: map[int64]time.Time{}, ended: map[int64]time.Time{}}
}

// observe records e; it reports whether the state changed.
func (t *trigger) observe(e model.Event) bool {
	if e.End.IsZero() {
		if !e.Resumed.IsZero() {
			// It goes on after a pause.
			delete(t.ended, e.ID)
			t.active[e.ID] = e.Resumed
			return true
		}
		if _, done := t.ended[e.ID]; done {
			return false
		}
		if _, ok := t.active[e.ID]; ok {
			return false
		}
		t.active[e.ID] = e.Start
		return true
	}
	delete(t.active, e.ID)
	t.ended[e.ID] = e.End
	if e.End.After(t.last) {
		t.last = e.End
	}
	return true
}

// on reports whether the channel should be recording at now, with post the
// time kept after the last event ends.
func (t *trigger) on(now time.Time, post time.Duration) bool {
	for id, start := range t.active {
		if now.Sub(start) > maxEventActive {
			delete(t.active, id)
			t.ended[id] = start.Add(maxEventActive)
			if end := start.Add(maxEventActive); end.After(t.last) {
				t.last = end
			}
		}
	}
	for id, end := range t.ended {
		if now.Sub(end) > maxEventActive {
			delete(t.ended, id)
		}
	}
	return len(t.active) > 0 || (!t.last.IsZero() && now.Before(t.last.Add(post)))
}

// frame is one fragment kept in the pre-event buffer.
type frame struct {
	data []byte
	key  bool
	at   time.Time
}

// ring is the pre-event buffer: the latest fragments, always starting at a
// keyframe, covering at least pre when the stream allows, and at most max
// bytes.
type ring struct {
	frames []frame
	size   int
}

func (r *ring) push(f frame, pre time.Duration, maxBytes int) {
	if len(r.frames) == 0 && !f.key {
		return // a buffer must start at a keyframe
	}
	r.frames = append(r.frames, f)
	r.size += len(f.data)
	// Drop what comes before the latest keyframe at or before now-pre.
	cut := 0
	limit := f.at.Add(-pre)
	for i, x := range r.frames {
		if x.key && !x.at.After(limit) {
			cut = i
		}
	}
	r.drop(cut)
	// Over budget: drop whole groups of pictures from the front.
	for r.size > maxBytes && len(r.frames) > 0 {
		next := slices.IndexFunc(r.frames[1:], func(x frame) bool { return x.key })
		if next < 0 {
			r.reset()
			return
		}
		r.drop(next + 1)
	}
}

func (r *ring) drop(n int) {
	if n <= 0 {
		return
	}
	for _, x := range r.frames[:n] {
		r.size -= len(x.data)
	}
	k := copy(r.frames, r.frames[n:])
	clear(r.frames[k:])
	r.frames = r.frames[:k]
}

// take returns the buffered fragments and empties the buffer.
func (r *ring) take() []frame {
	out := r.frames
	r.frames, r.size = nil, 0
	return out
}

func (r *ring) reset() {
	clear(r.frames)
	r.frames, r.size = r.frames[:0], 0
}

// Observe is told of every stored event (and later states of it). Events of
// a kind chosen for a channel in an events-only window start or extend its
// recording.
func (m *Manager) Observe(e model.Event) {
	if e.Channel <= 0 || e.ID == 0 {
		return
	}
	k := chanKey{e.DeviceID, e.Channel}
	m.mu.Lock()
	cs, ok := m.settings[k]
	if !ok || !cs.Enabled || cs.Mode == ModeContinuous || !slices.Contains(cs.EventKinds, e.Kind) {
		m.mu.Unlock()
		return
	}
	t := m.trig[k]
	if t == nil {
		t = newTrigger()
		m.trig[k] = t
	}
	t.observe(e)
	m.mu.Unlock()
}

// triggered reports whether channel k's events ask for recording at now.
func (m *Manager) triggered(k chanKey, now time.Time, post time.Duration) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.trig[k]
	return t != nil && t.on(now, post)
}
