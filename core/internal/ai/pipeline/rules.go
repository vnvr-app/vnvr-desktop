package pipeline

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/count"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// ruler feeds a channel's rules engine from the tracker
// and the counter, and turns its violations into "violation" lines. A nil
// ruler (no rule enabled) does nothing.
type ruler struct {
	eng  *rules.Engine
	seen map[uint64]int // crossings of each track already handed over
}

// RiderClass is the class rules see for a person riding a two-wheeler.
const RiderClass = "rider"

func newRuler(specs []rules.Spec, f *zone.Filter) *ruler {
	if len(specs) == 0 || f == nil {
		return nil
	}
	eng, _ := rules.NewEngine(specs, f.Zones)
	if eng.Empty() {
		return nil
	}
	return &ruler{eng: eng, seen: map[uint64]int{}}
}

func (r *ruler) push(e *Engine, now time.Time, img *vision.RGB, alive, gone []*track.Track, cnt *count.Counter, emit func(proto.Message)) {
	if r == nil {
		return
	}
	in := rules.Input{T: now, CameraMoved: cnt.CameraMoved(now)}
	fw, fh := float64(max(img.W, 1)), float64(max(img.H, 1))
	for _, t := range alive {
		class := t.Class().String()
		if cnt.Rider(t) {
			// A motorbike's rider is not a person on foot: no person rule
			// (line_cross, loiter, crowd) sees them, as counting does not.
			class = RiderClass
		}
		in.Tracks = append(in.Tracks, rules.Obs{ID: t.ID, Class: class, Vehicle: t.Group.IsVehicle(), Lost: t.Lost,
			Box: [4]float64{float64(t.Box.X1) / fw, float64(t.Box.Y1) / fh, float64(t.Box.X2) / fw, float64(t.Box.Y2) / fh}})
		cs := cnt.Crossed(t.ID)
		for _, c := range cs[min(r.seen[t.ID], len(cs)):] {
			in.Crossings = append(in.Crossings, rules.Crossing{ID: t.ID, Line: c.Line, Dir: c.Dir, At: c.At})
		}
		r.seen[t.ID] = len(cs)
	}
	for _, t := range gone {
		in.Gone = append(in.Gone, t.ID)
		delete(r.seen, t.ID)
	}
	for _, v := range r.eng.Push(in) {
		emit(e.violationMessage(v, img))
	}
}

func (r *ruler) flush(e *Engine, last time.Time, emit func(proto.Message)) {
	if r == nil {
		return
	}
	for _, v := range r.eng.Flush(last) {
		emit(e.violationMessage(v, nil))
	}
}

// violationMessage is the "violation" line of v, with the whole frame as
// its picture (unaltered, like event pictures).
func (e *Engine) violationMessage(v rules.Violation, img *vision.RGB) proto.Message {
	m := proto.Message{Type: proto.TypeViolation, Rule: v.Rule, RuleType: v.RuleType, RuleName: v.RuleName, Key: v.Key,
		Class: v.Class, Start: v.Start, At: v.At, Zone: v.Zone, Detail: v.Detail, Box: v.Box}
	if img != nil {
		if b, err := img.JPEG(85, MaxSide); err == nil {
			m.JPEG = b
		}
	}
	return m
}
