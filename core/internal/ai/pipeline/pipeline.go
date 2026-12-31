// Package pipeline is the per-channel analysis inside vnvr-ai: decoded frames
// go through the detector, the tracker and the appearance rules. Event
// pictures are the frame as the camera sent it, unaltered: they serve to
// identify people (decided by the project owner, 2026-12-17).
package pipeline

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/appear"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/body"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/count"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Detector finds people, vehicles and custom classes in a frame. One
// instance serves one channel (it may keep buffers).
type Detector interface {
	Detect(img *vision.RGB) ([]vision.Detection, error)
}

// ErrSkipFrame, wrapped in a Detector's error, means this frame could not be
// analysed but the channel goes on: an HTTP plugin that timed out once
// should not end the channel. The tracker does not see the frame, so a
// missed frame does not count as an empty one.
var ErrSkipFrame = errors.New("frame skipped")

// Engine is what every channel shares.
type Engine struct {
	// NewDetector returns a detector for one channel.
	NewDetector func() Detector
	// Rules are the appearance thresholds (zero: the defaults).
	Rules appear.Rules
	// Count tunes the objects (zero: defaults of package count).
	Count count.Rules
	// Near is the tracker's distance match (track.Config.Near; zero:
	// default, <0: off).
	Near float32
	// Focus also runs the detector on the region around a channel's
	// counting lines (LineRegion), where small far motorbikes are found
	// that the whole frame misses.
	Focus bool
	// Debug, when set, gets every analysed frame's tracks (vnvr-ai -file
	// -tracks, to draw boxes on a test video). Never set in production.
	Debug func(DebugFrame)
	// StatsEvery is how often a stats message is sent (30 s; <0: never).
	StatsEvery time.Duration
	// Plates, when set, gives a channel that reads plates its collector
	// (nil: the plate models are missing). PlateDebug gets every finished
	// track's plate (test tools only).
	Plates     func() *plate.Collector
	PlateDebug func(PlateDebug)
	// NoAnchor turns off finding vehicles by their plates (anchor.go), for
	// comparisons.
	NoAnchor bool
	// Faces, when set, recognises the enrolled people it is given (nil: the
	// face models are missing).
	Faces func([]proto.Person) *face.Collector
	// Bodies, when set, extracts same-day body Re-ID vectors for active
	// person tracks (nil falls back to spatial CIELAB + height descriptors).
	Bodies func() *body.Observer
	// DiscoverPeople runs face and body collection even when no people are
	// enrolled yet (temporary Home Auto-Learn window).
	DiscoverPeople bool
	// Scenes gives every object the whole frame it was seen best in.
	Scenes bool
}

// Clock stamps frames.
type Clock func() time.Time

// WallClock stamps frames with the current time (live video).
func WallClock() Clock { return time.Now }

// MediaClock counts from start at fps frames per second (files, tests).
func MediaClock(start time.Time, fps int) Clock {
	return StepClock(start, time.Second/time.Duration(fps))
}

// StepClock counts from start, step per frame.
func StepClock(start time.Time, step time.Duration) Clock {
	n := 0
	return func() time.Time {
		t := start.Add(time.Duration(n) * step)
		n++
		return t
	}
}

// Run analyses frames until the channel closes or ctx is done, sending
// every appearance change to emit. At the end every open appearance is
// ended. dropped, when not nil, reports frames the decoder skipped.
func (e *Engine) Run(ctx context.Context, frames <-chan *vision.RGB, clock Clock, dropped func() int, emit func(proto.Message)) error {
	return e.RunFiltered(ctx, nil, frames, clock, dropped, emit)
}

// RunFiltered is Run with a channel's filter between the tracker and the appearance rules: its sensitivity sets
// the tracker's thresholds, and only tracks of an allowed class whose
// bottom-centre is in a zone reach the appearances. nil filters nothing.
func (e *Engine) RunFiltered(ctx context.Context, f *zone.Filter, frames <-chan *vision.RGB, clock Clock, dropped func() int, emit func(proto.Message)) error {
	return e.RunChannel(ctx, f, nil, false, frames, clock, dropped, emit)
}

// RunRules is RunFiltered with the channel's rules, run
// after the counter on the tracks that passed f; they point at f's zones.
func (e *Engine) RunRules(ctx context.Context, f *zone.Filter, specs []rules.Spec, frames <-chan *vision.RGB, clock Clock, dropped func() int, emit func(proto.Message)) error {
	return e.RunChannel(ctx, f, specs, false, frames, clock, dropped, emit)
}

// RunPlates is RunFiltered that also reads vehicles' plates when plates is
// set and the engine has the plate models.
func (e *Engine) RunPlates(ctx context.Context, f *zone.Filter, plates bool, frames <-chan *vision.RGB, clock Clock, dropped func() int, emit func(proto.Message)) error {
	return e.RunChannel(ctx, f, nil, plates, frames, clock, dropped, emit)
}

// RunChannel runs one channel with everything it is set up for: the
// filter f, its rules and, when plates is set and the
// engine has the models, plate reading. Finished
// objects carry their colours and plate.
func (e *Engine) RunChannel(ctx context.Context, f *zone.Filter, specs []rules.Spec, plates bool, frames <-chan *vision.RGB, clock Clock, dropped func() int, emit func(proto.Message)) error {
	return e.RunPeople(ctx, f, specs, plates, nil, frames, clock, dropped, emit)
}

// RunPeople is RunChannel that also recognises the enrolled people given, when the engine has the face models.
func (e *Engine) RunPeople(ctx context.Context, f *zone.Filter, specs []rules.Spec, plates bool, people []proto.Person, frames <-chan *vision.RGB, clock Clock, dropped func() int, emit func(proto.Message)) error {
	det := e.NewDetector()
	fc := e.newFaces(people, emit)
	pl := e.newPlates(plates)
	var sens string
	if f != nil {
		sens = f.Sensitivity
	}
	newScore, high := zone.Thresholds(sens)
	tr := track.New(track.Config{New: newScore, High: high, Near: e.Near})
	var (
		anch *anchor
		prev []*track.Track
	)
	if !e.NoAnchor {
		anch = newAnchor(pl, max(newScore, high))
	}
	agg := appear.New(e.Rules)
	var lines []zone.Zone
	if f != nil {
		lines = zone.Lines(f.Zones)
	}
	cnt := count.New(lines, e.Count)
	multi, _ := det.(*Multi) // looks closer around the lines by itself
	if multi != nil {
		defer multi.Close()
	}
	if e.Focus && len(lines) > 0 && multi == nil {
		det = &Tiled{Inner: det, Lines: lines, Whole: true}
	}
	rl := newRuler(specs, f)
	pick := color.NewPicker() // each object's best crop: colours and thumb
	pick.Scenes = e.Scenes
	every := e.StatsEvery
	if every == 0 {
		every = 30 * time.Second
	}
	var (
		statsAt  = time.Now()
		nFrames  int
		detTotal time.Duration
		last     time.Time
	)
	stats := func() {
		m := proto.Message{Type: proto.TypeStats, Frames: nFrames, DetectMs: float64(detTotal.Microseconds()) / 1000 / float64(max(nFrames, 1))}
		if dropped != nil {
			m.Dropped = dropped()
		}
		if multi != nil {
			m.Models = multi.States()
		}
		pl.stats(&m)
		fc.stats(&m)
		emit(m)
		statsAt, nFrames, detTotal = time.Now(), 0, 0
	}
	for {
		var img *vision.RGB
		var ok bool
		select {
		case <-ctx.Done():
			e.flush(tr, agg, cnt, pick, pl, fc, last, emit)
			rl.flush(e, last, emit)
			return ctx.Err()
		case img, ok = <-frames:
		}
		if !ok {
			e.flush(tr, agg, cnt, pick, pl, fc, last, emit)
			rl.flush(e, last, emit)
			return nil
		}
		now := clock()
		last = now
		t0 := time.Now()
		var dets []vision.Detection
		var unseen func(track.Group) bool
		var err error
		if multi != nil {
			dets, unseen, err = multi.DetectAt(now, img)
			if multi.Changed() {
				statsAt = time.Time{} // say so now
			}
		} else {
			dets, err = det.Detect(img)
		}
		if errors.Is(err, ErrSkipFrame) {
			if every > 0 && statsAt.IsZero() {
				stats()
			}
			continue
		}
		if err != nil {
			e.flush(tr, agg, cnt, pick, pl, fc, last, emit)
			rl.flush(e, last, emit)
			return err
		}
		dets, marks := anch.applySeen(now, img, dets, prev, unseen)
		detTotal += time.Since(t0)
		nFrames++
		alive, gone := tr.UpdatePart(now, dets, unseen)
		anch.learn(now, marks, alive)
		prev = alive
		var scope Scope
		if multi != nil {
			scope = multi.Scope
		}
		all := alive
		alive, in := KeepIn(f, scope, alive, img.W, img.H)
		for _, u := range agg.Push(appear.Frame{Time: now, Image: img, Alive: alive, Dropped: gone}) {
			m := e.message(u)
			if u.Type == proto.TypeStart {
				m.Zones = in[groupOf(u)]
			}
			emit(m)
		}
		pick.Update(img, alive)
		pl.push(now, img, alive)
		fc.push(now, img, alive)
		objs := objectMessages(cnt.Push(now, alive, gone, img.W, img.H), pick, pl)
		pick.Drop(gone)
		pl.drop(gone)
		fc.drop(gone)
		for _, m := range objs {
			emit(m)
		}
		rl.push(e, now, img, all, alive, gone, cnt, emit)
		if e.Debug != nil {
			f := debugFrame(now, img, alive, objs, cnt.CameraMoved(now))
			for i := range f.Tracks {
				f.Tracks[i].Plate = pl.now(f.Tracks[i].ID)
			}
			e.Debug(f)
		}
		if every > 0 && time.Since(statsAt) >= every {
			stats()
		}
	}
}

// Keep returns the tracks that pass f and, per group, the ids of the zones
// the kept tracks are in. With no filter every track is kept.
func Keep(f *zone.Filter, tracks []*track.Track, w, h int) ([]*track.Track, map[track.Group][]string) {
	return KeepIn(f, nil, tracks, w, h)
}

// Scope says where a class counts (Multi.Scope).
type Scope func(vision.Class) (ids []string, anywhere, ok bool)

// KeepIn is Keep where each class counts in its own areas.
func KeepIn(f *zone.Filter, scope Scope, tracks []*track.Track, w, h int) ([]*track.Track, map[track.Group][]string) {
	if f == nil || (len(f.Classes) == 0 && len(zone.Areas(f.Zones)) == 0) {
		return tracks, nil
	}
	out := tracks[:0:0]
	in := map[track.Group][]string{}
	for _, t := range tracks {
		if !f.Allows(t.Class().String()) {
			continue
		}
		p := zone.BottomCentre(float64(t.Box.X1), float64(t.Box.X2), float64(t.Box.Y2), w, h)
		ids, ok := zone.In(f.Zones, p)
		if scope != nil {
			if only, anywhere, scoped := scope(t.Class()); scoped {
				ok = anywhere || slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(only, id) })
			}
		}
		if !ok {
			continue
		}
		out = append(out, t)
		for _, id := range ids {
			if g := t.Group.Kind(); !slices.Contains(in[g], id) {
				in[g] = append(in[g], id)
			}
		}
	}
	return out, in
}

// groupOf is the tracker group an appearance update belongs to.
func groupOf(u appear.Update) track.Group {
	switch u.Kind {
	case appear.Vehicle:
		return track.GroupVehicle
	case appear.Object:
		return track.GroupOf(u.Class)
	}
	return track.GroupPerson
}

func (e *Engine) flush(tr *track.Tracker, agg *appear.Aggregator, cnt *count.Counter, pick *color.Picker, pl *plateRun, fc *faceRun, last time.Time, emit func(proto.Message)) {
	rest := tr.Flush()
	if last.IsZero() {
		last = time.Now()
	}
	for _, u := range agg.Flush(last) {
		emit(e.message(u))
	}
	for _, m := range objectMessages(cnt.Flush(rest), pick, pl) {
		emit(m)
	}
	fc.drop(rest)
}

// DebugFrame is one analysed frame for test tools.
type DebugFrame struct {
	T           time.Time       `json:"t"`
	W           int             `json:"w"`
	H           int             `json:"h"`
	Tracks      []DebugTrack    `json:"tracks"`
	Objects     []proto.Message `json:"objects,omitempty"` // finished this frame
	CameraMoved bool            `json:"cameraMoved,omitempty"`
	// Image is the analysed frame (the AI video lab crops objects from it).
	// Valid only during the Debug call.
	Image *vision.RGB `json:"-"`
}

// DebugTrack is one track in a DebugFrame (box in pixels).
type DebugTrack struct {
	ID    uint64     `json:"id"`
	Class string     `json:"class"`
	Score float32    `json:"score"`
	Box   [4]float32 `json:"box"`
	Lost  bool       `json:"lost,omitempty"`
	// Det is what the detector saw on this very frame (Box is smoothed and
	// trails a vehicle that turns or brakes).
	Det [4]float32 `json:"-"`
	// Plate is what its plate reads so far, "" until that is fairly sure.
	Plate string `json:"plate,omitempty"`
}

func debugFrame(now time.Time, img *vision.RGB, alive []*track.Track, objs []proto.Message, moved bool) DebugFrame {
	f := DebugFrame{T: now, W: img.W, H: img.H, Tracks: []DebugTrack{}, CameraMoved: moved, Image: img}
	for _, t := range alive {
		f.Tracks = append(f.Tracks, DebugTrack{ID: t.ID, Class: t.Class().String(), Score: t.Score,
			Box: [4]float32{t.Box.X1, t.Box.Y1, t.Box.X2, t.Box.Y2}, Lost: t.Lost,
			Det: [4]float32{t.Det.X1, t.Det.Y1, t.Det.X2, t.Det.Y2}})
	}
	f.Objects = objs
	return f
}

// objectMessage is the "object" line of a finished track.
func objectMessage(o count.Object) proto.Message {
	kind := appear.Person
	switch {
	case o.Class.Custom():
		kind = appear.Object
	case o.Group.IsVehicle():
		kind = appear.Vehicle
	}
	return proto.Message{Type: proto.TypeObject, Key: o.TrackID, Kind: string(kind), Class: o.Class.String(),
		Start: o.First, End: o.Last, Score: o.Score, Dir: o.Dir, Crossings: o.Crossings}
}

func (e *Engine) message(u appear.Update) proto.Message {
	m := proto.Message{Type: u.Type, Key: u.Key, Kind: string(u.Kind), Class: u.Class.String(),
		Start: u.Start, End: u.End, MaxCount: u.MaxCount, Score: u.Score}
	if u.Picture != nil {
		if b, err := e.Render(u.Picture); err == nil {
			m.JPEG = b
			w, h, s := float64(u.Picture.Frame.W), float64(u.Picture.Frame.H), u.Picture.Subject
			m.Box = []float64{float64(s.X1) / w, float64(s.Y1) / h, float64(s.X2) / w, float64(s.Y2) / h}
		}
	}
	return m
}

// Render encodes a picture as JPEG (quality 85, long side at most EventSide).
// Nothing is drawn on it and nothing is hidden.
func (e *Engine) Render(p *appear.Picture) ([]byte, error) {
	return p.Frame.JPEG(85, EventSide)
}
