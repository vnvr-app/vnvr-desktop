// Package appear turns tracks into appearances, the events people see: a person or vehicle track counts once it lasted at
// least a second with three confident detections, and tracks of the same
// group less than ten seconds apart make one appearance.
package appear

import (
	"math"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Rules are the appearance thresholds. Zero fields take the defaults.
type Rules struct {
	MinDuration time.Duration // 1 s
	MinStrong   int           // 3 detections scoring >= the tracker's High (0.5)
	Merge       time.Duration // 10 s
	// MaxSpan splits an appearance that goes on longer (10 min): a busy
	// street would otherwise make one event per day.
	MaxSpan time.Duration
	// VehicleMove is how far a vehicle must move, in multiples of its box's
	// larger side, before it counts (0.5): parked cars are not events.
	// People count standing still.
	VehicleMove float32
	// PictureEvery is the least time between two pictures of one
	// appearance after the first (5 s).
	PictureEvery time.Duration
}

func (r *Rules) defaults() {
	if r.MinDuration == 0 {
		r.MinDuration = time.Second
	}
	if r.MinStrong == 0 {
		r.MinStrong = 3
	}
	if r.Merge == 0 {
		r.Merge = 10 * time.Second
	}
	if r.MaxSpan == 0 {
		r.MaxSpan = 10 * time.Minute
	}
	if r.VehicleMove == 0 {
		r.VehicleMove = 0.5
	}
	if r.PictureEvery == 0 {
		r.PictureEvery = 5 * time.Second
	}
}

// Kind of an appearance.
type Kind string

const (
	Person  Kind = "person"
	Vehicle Kind = "vehicle"
	// Object is a custom class of a model pack or plugin (helmet, fire...);
	// Update.Class names it.
	Object Kind = "object"
)

// Update is what the aggregator reports.
type Update struct {
	Type  string // "start", "picture" or "end"
	Key   uint64 // stable for one appearance
	Kind  Kind
	Class vision.Class // of the first track: person, car, motorcycle, or a custom class
	Start time.Time
	End   time.Time // set on "end"
	// MaxCount is the most tracks of the appearance seen at once so far.
	MaxCount int
	Score    float32 // best detection score so far
	// Picture is the best frame so far (Subject is the object's box in it);
	// nil when unchanged since the last update.
	Picture *Picture
}

// Picture is a candidate event picture.
type Picture struct {
	Frame   *vision.RGB
	Subject vision.Box
}

type appearance struct {
	key       uint64
	group     track.Group
	class     vision.Class
	start     time.Time
	last      time.Time
	maxCount  int
	score     float32
	tracks    map[uint64]bool
	best      *Picture
	sent      *Picture // last picture reported
	sentAt    time.Time
	bestValue float64
}

// Aggregator holds the open appearances of one channel.
type Aggregator struct {
	r       Rules
	open    map[track.Group]*appearance
	member  map[uint64]*appearance // track id -> appearance
	nextKey uint64
}

// New returns an aggregator.
func New(r Rules) *Aggregator {
	r.defaults()
	return &Aggregator{r: r, open: map[track.Group]*appearance{}, member: map[uint64]*appearance{}, nextKey: 1}
}

// Frame is one processed frame.
type Frame struct {
	Time    time.Time
	Image   *vision.RGB // may be nil (no pictures)
	Alive   []*track.Track
	Dropped []*track.Track
}

// Push feeds one frame and returns what changed.
func (a *Aggregator) Push(f Frame) []Update {
	var out []Update
	var started []*appearance
	concurrent := map[*appearance]int{}
	for _, t := range f.Alive {
		ap := a.member[t.ID]
		if ap == nil {
			if !a.qualifies(t) {
				continue
			}
			g := t.Group.Kind()
			ap = a.open[g]
			isNew := ap == nil
			if isNew {
				ap = &appearance{key: a.nextKey, group: g, class: t.Class(), start: t.First, last: t.Last, tracks: map[uint64]bool{}}
				a.nextKey++
				a.open[g] = ap
			}
			ap.tracks[t.ID] = true
			a.member[t.ID] = ap
			if isNew {
				started = append(started, ap)
			}
		}
		if t.Lost {
			continue
		}
		concurrent[ap]++
		if t.Last.After(ap.last) {
			ap.last = t.Last
		}
		ap.score = max(ap.score, t.Score)
		if f.Image != nil {
			a.consider(ap, t, f)
		}
	}
	for ap, n := range concurrent {
		ap.maxCount = max(ap.maxCount, n)
	}
	for _, ap := range started {
		out = append(out, a.update(ap, "start", f.Time))
	}
	for _, t := range f.Dropped {
		delete(a.member, t.ID)
	}
	for g, ap := range a.open {
		live := false
		for id := range ap.tracks {
			if a.member[id] == ap {
				live = true
				break
			}
		}
		if !live && f.Time.Sub(ap.last) >= a.r.Merge {
			out = append(out, a.update(ap, "end", f.Time))
			delete(a.open, g)
			continue
		}
		if live && f.Time.Sub(ap.start) >= a.r.MaxSpan {
			// End this one at the current frame and carry its tracks into a
			// new appearance that starts now.
			ap.last = f.Time
			out = append(out, a.update(ap, "end", f.Time))
			na := &appearance{key: a.nextKey, group: ap.group, class: ap.class, start: f.Time, last: f.Time,
				tracks: map[uint64]bool{}, maxCount: concurrent[ap], score: ap.score}
			a.nextKey++
			for id := range ap.tracks {
				if a.member[id] == ap {
					a.member[id] = na
					na.tracks[id] = true
				}
			}
			na.best, na.bestValue = ap.best, ap.bestValue
			a.open[g] = na
			out = append(out, a.update(na, "start", f.Time))
			continue
		}
		if concurrent[ap] > 0 && ap.best != ap.sent && ap.sent != nil && f.Time.Sub(ap.sentAt) >= a.r.PictureEvery {
			out = append(out, a.update(ap, "picture", f.Time))
		}
	}
	return out
}

// Flush ends every open appearance (end of stream).
func (a *Aggregator) Flush(now time.Time) []Update {
	var out []Update
	for g, ap := range a.open {
		out = append(out, a.update(ap, "end", now))
		delete(a.open, g)
	}
	a.member = map[uint64]*appearance{}
	return out
}

func (a *Aggregator) qualifies(t *track.Track) bool {
	if t.Group.IsVehicle() && t.Moved < a.r.VehicleMove {
		return false
	}
	return t.Last.Sub(t.First) >= a.r.MinDuration && t.Strong >= a.r.MinStrong
}

// consider keeps the frame when this track's box is the biggest and
// sharpest seen for the appearance.
func (a *Aggregator) consider(ap *appearance, t *track.Track, f Frame) {
	area := float64(t.Det.Area())
	if area <= 0 || area < 0.7*ap.bestArea() {
		return // sharpness costs time; only measure plausible winners
	}
	v := area * math.Log1p(f.Image.Sharpness(t.Det))
	if ap.best != nil && v <= ap.bestValue {
		return
	}
	ap.bestValue = v
	ap.best = &Picture{Frame: f.Image.Clone(), Subject: t.Det}
}

func (ap *appearance) bestArea() float64 {
	if ap.best == nil {
		return 0
	}
	return float64(ap.best.Subject.Area())
}

func (a *Aggregator) update(ap *appearance, typ string, now time.Time) Update {
	u := Update{Type: typ, Key: ap.key, Kind: Person, Class: ap.class, Start: ap.start, MaxCount: max(ap.maxCount, 1), Score: ap.score}
	switch {
	case ap.group == track.GroupVehicle:
		u.Kind = Vehicle
	case ap.class.Custom():
		u.Kind = Object
	}
	if typ == "end" {
		u.End = ap.last
	}
	if ap.best != nil && ap.best != ap.sent {
		u.Picture = ap.best
		ap.sent = ap.best
		ap.sentAt = now
	}
	return u
}
