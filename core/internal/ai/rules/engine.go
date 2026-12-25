package rules

import (
	"math"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Obs is one track as the pipeline hands it to the engine.
type Obs struct {
	ID      uint64
	Class   string // "person", "car", "motorcycle", ... or a custom class
	Vehicle bool
	// Box is normalised to the frame (x1, y1, x2, y2 in 0..1).
	Box  [4]float64
	Lost bool // the box is only predicted
}

// Crossing is a counting line a track crossed (found by package count).
type Crossing struct {
	ID   uint64
	Line string
	Dir  string // "in" or "out"
	At   time.Time
}

// Input is one analysed frame.
type Input struct {
	T         time.Time
	Tracks    []Obs
	Crossings []Crossing // found in this frame
	Gone      []uint64   // tracks the tracker dropped
	// CameraMoved: package count saw the picture move (PTZ).
	CameraMoved bool
}

// Object is a track with what the engine measured for it.
type Object struct {
	Obs
	// P is the bottom-centre, where zones test (normalised).
	P zone.Point
	// In holds, for each area the track is in, since when (a track that
	// steps out for less than LeaveGrace stays in).
	In map[string]time.Time
	// StillSince is when the track last moved more than StillMove box
	// sides: it has stood still since.
	StillSince time.Time
}

// Frame is what each rule sees.
type Frame struct {
	T         time.Time
	Objects   []*Object
	Crossings []Crossing
	// CameraMoved: every timer was just reset; rules report nothing and
	// reset their own.
	CameraMoved bool
}

// TrackEnd is a track that ended.
type TrackEnd struct {
	ID uint64
	T  time.Time
}

// Violation is what a rule reports.
type Violation struct {
	Rule     string // Spec.ID
	RuleType string
	RuleName string
	Key      uint64 // the track id; 0 for a rule about many (crowd)
	Class    string
	// Start is when the condition began (entered the area, stopped...),
	// At when it became a violation.
	Start, At time.Time
	Zone      string
	Detail    map[string]any
	// Box is the object's box (normalised), so the review screen can
	// outline it; nil for crowds.
	Box []float64
}

// Engine runs one channel's rules. It is not safe for concurrent use.
type Engine struct {
	rules  []active
	zones  []zone.Zone // areas
	tracks map[uint64]*measure
	// StillMove is how far (in box sides) a track must move to count as
	// moving (0.3); LeaveGrace how long it may be out of an area before it
	// left it (2 s).
	StillMove  float64
	LeaveGrace time.Duration
	// Local is the location schedules are read in (time.Local).
	Local *time.Location
}

type active struct {
	spec Spec
	rule Rule
}

type measure struct {
	obj    Object
	lastIn map[string]time.Time // area -> last frame seen inside
	anchor zone.Point
	seen   bool
}

// NewEngine builds the rules of specs (checked by Normalize in the core);
// disabled rules and rules whose zone is missing are left out and reported
// in skipped. zones are the channel's.
func NewEngine(specs []Spec, zones []zone.Zone) (e *Engine, skipped []string) {
	e = &Engine{tracks: map[uint64]*measure{}, StillMove: 0.3, LeaveGrace: 2 * time.Second, Local: time.Local}
	e.zones = zone.Areas(zones)
	for _, s := range specs {
		if !s.Enabled {
			continue
		}
		t, ok := lookup(s.Type)
		var z *zone.Zone
		for i := range zones {
			if len(s.Zones) == 1 && zones[i].ID == s.Zones[0] {
				z = &zones[i]
			}
		}
		if !ok || t.factory == nil || z == nil {
			skipped = append(skipped, s.ID)
			continue
		}
		if len(s.Classes) == 0 {
			s.Classes = t.Classes
		}
		r, err := t.factory(s, *z)
		if err != nil {
			skipped = append(skipped, s.ID)
			continue
		}
		e.rules = append(e.rules, active{spec: s, rule: r})
	}
	return e, skipped
}

// Empty reports whether the engine has no rule to run.
func (e *Engine) Empty() bool { return e == nil || len(e.rules) == 0 }

// Push measures one frame and runs the rules on it.
func (e *Engine) Push(in Input) []Violation {
	if e.Empty() {
		return nil
	}
	f := &Frame{T: in.T, Crossings: in.Crossings, CameraMoved: in.CameraMoved}
	for _, o := range in.Tracks {
		m := e.tracks[o.ID]
		if m == nil {
			m = &measure{obj: Object{In: map[string]time.Time{}}, lastIn: map[string]time.Time{}}
			e.tracks[o.ID] = m
		}
		e.measure(m, o, in.T, in.CameraMoved)
		f.Objects = append(f.Objects, &m.obj)
	}
	var out []Violation
	local := in.T.In(e.Local)
	for _, a := range e.rules {
		if !On(a.spec.Schedule, local) {
			continue
		}
		out = append(out, e.stamp(a.spec, a.rule.Frame(f))...)
	}
	for _, id := range in.Gone {
		out = append(out, e.end(id, in.T)...)
	}
	return out
}

// Flush ends every track (end of the stream).
func (e *Engine) Flush(t time.Time) []Violation {
	if e.Empty() {
		return nil
	}
	var out []Violation
	for id := range e.tracks {
		out = append(out, e.end(id, t)...)
	}
	return out
}

func (e *Engine) end(id uint64, t time.Time) []Violation {
	delete(e.tracks, id)
	var out []Violation
	for _, a := range e.rules {
		out = append(out, e.stamp(a.spec, a.rule.End(&TrackEnd{ID: id, T: t}))...)
	}
	return out
}

func (e *Engine) stamp(s Spec, vs []Violation) []Violation {
	for i := range vs {
		vs[i].Rule, vs[i].RuleType, vs[i].RuleName = s.ID, s.Type, s.Name
		if vs[i].Zone == "" && len(s.Zones) == 1 {
			vs[i].Zone = s.Zones[0]
		}
		if vs[i].Detail == nil {
			vs[i].Detail = map[string]any{}
		}
	}
	return vs
}

// measure updates what is shared by every rule: areas and stillness.
func (e *Engine) measure(m *measure, o Obs, now time.Time, moved bool) {
	m.obj.Obs = o
	if o.Lost {
		return // a predicted box says nothing new: keep the timers
	}
	p := zone.Point{X: (o.Box[0] + o.Box[2]) / 2, Y: o.Box[3]}
	m.obj.P = p
	side := math.Max(o.Box[2]-o.Box[0], o.Box[3]-o.Box[1])
	if !m.seen || moved || math.Hypot(p.X-m.anchor.X, p.Y-m.anchor.Y) > e.StillMove*side {
		m.anchor, m.seen, m.obj.StillSince = p, true, now
	}
	for _, z := range e.zones {
		if z.Contains(p) {
			if _, ok := m.obj.In[z.ID]; !ok {
				m.obj.In[z.ID] = now
			}
			m.lastIn[z.ID] = now
		} else if last, ok := m.lastIn[z.ID]; ok && now.Sub(last) > e.LeaveGrace {
			delete(m.obj.In, z.ID)
			delete(m.lastIn, z.ID)
		}
	}
	if moved { // the picture moved: start every timer again
		for id := range m.obj.In {
			m.obj.In[id] = now
		}
	}
}

// Box returns o's box as a slice for Violation.Box.
func (o *Object) BoxSlice() []float64 {
	return []float64{round3(o.Box[0]), round3(o.Box[1]), round3(o.Box[2]), round3(o.Box[3])}
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

func round1(v float64) float64 { return math.Round(v*10) / 10 }
