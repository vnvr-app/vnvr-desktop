package rules

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

var t0 = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC) // a Monday

// The left half of the frame, and a vertical line in the middle (A at the
// top, B at the bottom: "in" is the right-hand side of A->B on screen, which
// is the left half).
var testZones = []zone.Zone{
	{ID: "a1", Points: []zone.Point{{X: 0, Y: 0}, {X: 0.5, Y: 0}, {X: 0.5, Y: 1}, {X: 0, Y: 1}}},
	{ID: "l1", Type: zone.TypeLine, Points: []zone.Point{{X: 0.5, Y: 0}, {X: 0.5, Y: 1}}},
}

// box is a 0.1-wide box whose bottom-centre is (x, y).
func box(x, y float64) [4]float64 { return [4]float64{x - 0.05, y - 0.2, x + 0.05, y} }

func person(id uint64, x, y float64) Obs { return Obs{ID: id, Class: "person", Box: box(x, y)} }
func car(id uint64, x, y float64) Obs {
	return Obs{ID: id, Class: "car", Vehicle: true, Box: box(x, y)}
}

func engine(t *testing.T, specs ...Spec) *Engine {
	t.Helper()
	specs, err := Normalize(specs, testZones)
	if err != nil {
		t.Fatal(err)
	}
	e, skipped := NewEngine(specs, testZones)
	if len(skipped) > 0 {
		t.Fatalf("skipped %v", skipped)
	}
	e.Local = time.UTC
	return e
}

// run pushes n frames 1 s apart from start; tracks(i) gives frame i.
func run(e *Engine, start time.Time, n int, tracks func(i int) Input) []Violation {
	var out []Violation
	for i := range n {
		in := tracks(i)
		in.T = start.Add(time.Duration(i) * time.Second)
		out = append(out, e.Push(in)...)
	}
	return out
}

func TestLoiter(t *testing.T) {
	e := engine(t, Spec{ID: "r1", Type: "loiter", Zones: []string{"a1"}, Params: map[string]any{"seconds": 30.0}, Enabled: true})
	// Person 1 stays 40 s in the area; person 2 stays outside; a car stays
	// inside (not a person).
	vs := run(e, t0, 41, func(i int) Input {
		return Input{Tracks: []Obs{person(1, 0.2, 0.5), person(2, 0.8, 0.5), car(3, 0.3, 0.6)}}
	})
	if len(vs) != 1 || vs[0].Key != 1 || vs[0].RuleType != "loiter" || vs[0].Zone != "a1" {
		t.Fatalf("violations %+v", vs)
	}
	if !vs[0].At.Equal(t0.Add(30*time.Second)) || !vs[0].Start.Equal(t0) || vs[0].Detail["seconds"] != 30.0 {
		t.Fatalf("times %+v", vs[0])
	}
	// Steps out for one second (within the grace): still the same visit.
	vs = run(e, t0.Add(41*time.Second), 20, func(i int) Input {
		x := 0.2
		if i == 3 {
			x = 0.7
		}
		return Input{Tracks: []Obs{person(1, x, 0.5)}}
	})
	if len(vs) != 0 {
		t.Fatalf("same visit reported again: %+v", vs)
	}
	// Leaves for 5 s and comes back for 30 s: a new visit.
	vs = run(e, t0.Add(61*time.Second), 40, func(i int) Input {
		x := 0.2
		if i < 5 {
			x = 0.7
		}
		return Input{Tracks: []Obs{person(1, x, 0.5)}}
	})
	if len(vs) != 1 {
		t.Fatalf("second visit: %+v", vs)
	}
}

func TestLoiterCameraMoved(t *testing.T) {
	e := engine(t, Spec{ID: "r1", Type: "loiter", Zones: []string{"a1"}, Params: map[string]any{"seconds": 30.0}, Enabled: true})
	vs := run(e, t0, 45, func(i int) Input {
		return Input{Tracks: []Obs{person(1, 0.2, 0.5)}, CameraMoved: i == 20}
	})
	// The timer restarts at 20 s, so 30 s are reached at 50 s: nothing yet.
	if len(vs) != 0 {
		t.Fatalf("violations %+v", vs)
	}
}

func TestParked(t *testing.T) {
	e := engine(t, Spec{ID: "p", Type: "parked", Zones: []string{"a1"}, Params: map[string]any{"minutes": 2.0}, Enabled: true})
	// Car 1 parks; car 2 drives through slowly; person 3 stands (not a
	// vehicle). Car 1's box jitters a little.
	vs := run(e, t0, 200, func(i int) Input {
		j := 0.002 * float64(i%3)
		return Input{Tracks: []Obs{car(1, 0.2+j, 0.5), car(2, 0.01+0.002*float64(i), 0.8), person(3, 0.3, 0.3)}}
	})
	if len(vs) != 1 || vs[0].Key != 1 || vs[0].Class != "car" {
		t.Fatalf("violations %+v", vs)
	}
	if !vs[0].At.Equal(t0.Add(2*time.Minute)) || vs[0].Detail["minutes"] != 2.0 || len(vs[0].Box) != 4 {
		t.Fatalf("violation %+v", vs[0])
	}
	// It moves away a little and stops again: a new stop.
	vs = run(e, t0.Add(200*time.Second), 125, func(i int) Input {
		return Input{Tracks: []Obs{car(1, 0.35, 0.5)}}
	})
	if len(vs) != 1 {
		t.Fatalf("second stop: %+v", vs)
	}
}

func TestParkedClasses(t *testing.T) {
	e := engine(t, Spec{ID: "p", Type: "parked", Zones: []string{"a1"}, Classes: []string{"motorbike"}, Params: map[string]any{"minutes": 1.0}, Enabled: true})
	vs := run(e, t0, 70, func(i int) Input {
		return Input{Tracks: []Obs{car(1, 0.2, 0.5), {ID: 2, Class: "motorcycle", Vehicle: true, Box: box(0.3, 0.5)}}}
	})
	if len(vs) != 1 || vs[0].Key != 2 {
		t.Fatalf("violations %+v", vs)
	}
}

func TestLineCross(t *testing.T) {
	for _, c := range []struct {
		dir  string
		want []uint64
	}{{DirIn, []uint64{1}}, {DirOut, []uint64{2}}, {DirAny, []uint64{1, 2}}} {
		e := engine(t, Spec{ID: "x", Type: "line_cross", Zones: []string{"l1"}, Params: map[string]any{"dir": c.dir}, Enabled: true})
		vs := run(e, t0, 3, func(i int) Input {
			in := Input{Tracks: []Obs{person(1, 0.4, 0.5), person(2, 0.6, 0.5), car(3, 0.4, 0.8)}}
			if i == 1 {
				in.Crossings = []Crossing{{ID: 1, Line: "l1", Dir: DirIn, At: t0}, {ID: 2, Line: "l1", Dir: DirOut, At: t0},
					{ID: 3, Line: "l1", Dir: DirIn, At: t0}, {ID: 1, Line: "other", Dir: DirOut, At: t0}}
			}
			if i == 2 { // the same crossing again: once per track
				in.Crossings = []Crossing{{ID: 1, Line: "l1", Dir: DirIn, At: t0}, {ID: 2, Line: "l1", Dir: DirOut, At: t0}}
			}
			return in
		})
		var got []uint64
		for _, v := range vs {
			got = append(got, v.Key)
		}
		if len(got) != len(c.want) || (len(got) > 0 && got[0] != c.want[0]) {
			t.Fatalf("dir %s: %v, want %v", c.dir, got, c.want)
		}
	}
}

func TestLineCrossAfterEnd(t *testing.T) {
	e := engine(t, Spec{ID: "x", Type: "line_cross", Zones: []string{"l1"}, Classes: []string{"car"}, Enabled: true})
	cross := Input{Tracks: []Obs{car(3, 0.4, 0.8)}, Crossings: []Crossing{{ID: 3, Line: "l1", Dir: DirIn, At: t0}}}
	cross.T = t0
	if vs := e.Push(cross); len(vs) != 1 || vs[0].Class != "car" || vs[0].Detail["dir"] != DirIn {
		t.Fatalf("%+v", vs)
	}
	e.Push(Input{T: t0.Add(time.Second), Gone: []uint64{3}})
	cross.T = t0.Add(2 * time.Second) // a new track with the same id (new session)
	if vs := e.Push(cross); len(vs) != 1 {
		t.Fatalf("after end: %+v", vs)
	}
}

func TestCrowd(t *testing.T) {
	e := engine(t, Spec{ID: "c", Type: "crowd", Zones: []string{"a1"}, Params: map[string]any{"count": 3.0, "seconds": 10.0}, Enabled: true})
	people := func(n int) []Obs {
		var out []Obs
		for k := range n {
			out = append(out, person(uint64(k+1), 0.1+0.05*float64(k), 0.5))
		}
		out = append(out, person(99, 0.9, 0.5)) // outside
		return out
	}
	// 2 people for 20 s: nothing. Then 4 for 15 s: one crowd at +10 s.
	vs := run(e, t0, 20, func(int) Input { return Input{Tracks: people(2)} })
	vs = append(vs, run(e, t0.Add(20*time.Second), 15, func(int) Input { return Input{Tracks: people(4)} })...)
	if len(vs) != 1 || vs[0].Key != 0 || vs[0].Detail["count"] != 4 || !vs[0].At.Equal(t0.Add(30*time.Second)) {
		t.Fatalf("violations %+v", vs)
	}
	// Thins out for 2 s (under the gap): same gathering.
	vs = run(e, t0.Add(35*time.Second), 20, func(i int) Input {
		if i < 2 {
			return Input{Tracks: people(1)}
		}
		return Input{Tracks: people(4)}
	})
	if len(vs) != 0 {
		t.Fatalf("same gathering: %+v", vs)
	}
	// Gone for 10 s, then back for 10 s: a new gathering.
	vs = run(e, t0.Add(55*time.Second), 21, func(i int) Input {
		if i < 10 {
			return Input{}
		}
		return Input{Tracks: people(3)}
	})
	if len(vs) != 1 {
		t.Fatalf("new gathering: %+v", vs)
	}
}

func TestSchedule(t *testing.T) {
	// Monday 10:00 is off; the rest of the week on.
	b := []byte(strings.Repeat("a", ScheduleHours))
	b[10] = '-'
	e := engine(t, Spec{ID: "r1", Type: "loiter", Zones: []string{"a1"}, Params: map[string]any{"seconds": 5.0}, Schedule: string(b), Enabled: true})
	if vs := run(e, t0, 30, func(int) Input { return Input{Tracks: []Obs{person(1, 0.2, 0.5)}} }); len(vs) != 0 {
		t.Fatalf("off hour: %+v", vs)
	}
	if vs := run(e, t0.Add(time.Hour), 2, func(int) Input { return Input{Tracks: []Obs{person(1, 0.2, 0.5)}} }); len(vs) != 1 {
		t.Fatalf("on hour: %+v", vs)
	}
}

func TestDisabledAndEmpty(t *testing.T) {
	e := engine(t, Spec{ID: "r1", Type: "loiter", Zones: []string{"a1"}, Enabled: false})
	if !e.Empty() || e.Push(Input{T: t0}) != nil {
		t.Fatal("a disabled rule runs")
	}
	var nilEngine *Engine
	if !nilEngine.Empty() || nilEngine.Flush(t0) != nil {
		t.Fatal("nil engine")
	}
}

func TestNormalize(t *testing.T) {
	ok := Spec{ID: "r1", Type: "parked", Zones: []string{"a1"}, Enabled: true}
	got, err := Normalize([]Spec{ok}, testZones)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Params["minutes"] != 5.0 || len(got[0].Classes) != 3 || got[0].Schedule != "" {
		t.Fatalf("defaults %+v", got[0])
	}
	// Params from JSON keep working.
	var fromJSON Spec
	_ = json.Unmarshal([]byte(`{"id":"r2","type":"crowd","zones":["a1"],"params":{"count":7},"enabled":true}`), &fromJSON)
	if got, err := Normalize([]Spec{fromJSON}, testZones); err != nil || got[0].Num("count") != 7 || got[0].Num("seconds") != 10 {
		t.Fatalf("json %+v %v", got, err)
	}
	bad := []Spec{
		{ID: "R1", Type: "parked", Zones: []string{"a1"}},
		{ID: "r1", Type: "nope", Zones: []string{"a1"}},
		{ID: "r1", Type: "no_parking", Zones: []string{"a1"}}, // announced, not built
		{ID: "r1", Type: "parked", Zones: []string{"l1"}},     // needs an area
		{ID: "r1", Type: "line_cross", Zones: []string{"a1"}}, // needs a line
		{ID: "r1", Type: "parked", Zones: []string{"zz"}},
		{ID: "r1", Type: "parked", Zones: []string{"a1", "a1"}},
		{ID: "r1", Type: "parked", Zones: []string{"a1"}, Params: map[string]any{"minutes": 0.0}},
		{ID: "r1", Type: "parked", Zones: []string{"a1"}, Params: map[string]any{"minutes": "5"}},
		{ID: "r1", Type: "parked", Zones: []string{"a1"}, Params: map[string]any{"seconds": 5.0}},
		{ID: "r1", Type: "crowd", Zones: []string{"a1"}, Params: map[string]any{"count": 2.5}},
		{ID: "r1", Type: "line_cross", Zones: []string{"l1"}, Params: map[string]any{"dir": "up"}},
		{ID: "r1", Type: "parked", Zones: []string{"a1"}, Classes: []string{"person"}},
		{ID: "r1", Type: "parked", Zones: []string{"a1"}, Schedule: "aaa"},
		{ID: "r1", Type: "parked", Zones: []string{"a1"}, Name: strings.Repeat("x", 41)},
	}
	for i, s := range bad {
		if _, err := Normalize([]Spec{s}, testZones); !errors.Is(err, zone.ErrInvalid) {
			t.Errorf("bad %d accepted: %v", i, err)
		}
	}
	if _, err := Normalize([]Spec{ok, ok}, testZones); err == nil {
		t.Error("duplicate id accepted")
	}
	many := make([]Spec, MaxRules+1)
	if _, err := Normalize(many, testZones); err == nil {
		t.Error("too many rules accepted")
	}
	// A full week of 'a' is the same as always.
	all := ok
	all.Schedule = strings.Repeat("a", ScheduleHours)
	if got, _ := Normalize([]Spec{all}, testZones); got[0].Schedule != "" {
		t.Error("full schedule kept")
	}
}

func TestPrune(t *testing.T) {
	specs := []Spec{{ID: "a", Zones: []string{"a1"}}, {ID: "b", Zones: []string{"gone"}}}
	got, changed := Prune(specs, testZones)
	if !changed || len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("%+v %v", got, changed)
	}
}

func TestTypes(t *testing.T) {
	ts := Types()
	var ready, planned []string
	for _, x := range ts {
		if x.Ready {
			ready = append(ready, x.Type)
		} else {
			planned = append(planned, x.Type)
		}
	}
	if strings.Join(ready, ",") != "line_cross,loiter,parked,crowd" {
		t.Fatalf("ready %v", ready)
	}
	if len(planned) != 7 || ts[4].Ready {
		t.Fatalf("planned %v", planned)
	}
	defer func() {
		if recover() == nil {
			t.Error("duplicate registration did not panic")
		}
	}()
	Register(Type{Type: "loiter"}, nil)
}
