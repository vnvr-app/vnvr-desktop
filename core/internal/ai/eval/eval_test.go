package eval

import (
	"math"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

func clip(labels ...Crossing) Clip {
	return Clip{Name: "c", Video: "v.mp4", Set: "s", Span: [2]float64{0, 60},
		Line: zone.Zone{ID: "l1", Type: zone.TypeLine, Points: []zone.Point{{X: 0, Y: 0.5}, {X: 1, Y: 0.5}}}, Crossings: labels}
}

func TestScoreMatchesNearestSameDirectionAndGroup(t *testing.T) {
	c := clip(
		Crossing{T: 10, Class: "car", Dir: "in"},
		Crossing{T: 10.5, Class: "motorcycle", Dir: "in"},
		Crossing{T: 20, Class: "motorcycle", Dir: "out"},
		Crossing{T: 30, Class: "truck", Dir: "in"},
	)
	r := Score(c, []Crossing{
		{T: 10.2, Class: "car", Dir: "in"},         // matches the car
		{T: 10.4, Class: "motorcycle", Dir: "in"},  // matches the motorcycle
		{T: 20.1, Class: "motorcycle", Dir: "in"},  // wrong direction: extra
		{T: 31.5, Class: "car", Dir: "in"},         // too late for the truck
		{T: 70, Class: "car", Dir: "in"},           // outside the span: ignored
		{T: 15, Class: "traffic light", Dir: "in"}, // not scored
	})
	if got := r.By["car"]; got != (Tally{Labels: 2, Counted: 2, Matched: 1}) {
		t.Errorf("car %+v", got)
	}
	if got := r.By["motorcycle"]; got != (Tally{Labels: 2, Counted: 2, Matched: 1}) {
		t.Errorf("motorcycle %+v", got)
	}
	if len(r.Miss) != 2 || len(r.Extra) != 2 {
		t.Errorf("miss %v extra %v", r.Miss, r.Extra)
	}
	if r.Any != (Tally{Labels: 4, Counted: 4, Matched: 2}) {
		t.Errorf("any %+v", r.Any)
	}
}

func TestScoreClassIgnoredForAny(t *testing.T) {
	c := clip(Crossing{T: 5, Class: "car", Dir: "in"})
	r := Score(c, []Crossing{{T: 5, Class: "motorcycle", Dir: "in"}})
	if r.By["car"].Matched != 0 || r.Any.Matched != 1 {
		t.Errorf("%+v any %+v", r.By, r.Any)
	}
}

func TestScoreOneLabelOneMatch(t *testing.T) {
	c := clip(Crossing{T: 5, Class: "motorcycle", Dir: "in"})
	r := Score(c, []Crossing{{T: 5.1, Class: "motorcycle", Dir: "in"}, {T: 4.9, Class: "motorcycle", Dir: "in"}})
	m := r.By["motorcycle"]
	if m.Matched != 1 || m.Counted != 2 || math.Abs(m.CountError()-1) > 1e-9 {
		t.Errorf("%+v err %v", m, m.CountError())
	}
}

func TestTally(t *testing.T) {
	x := Tally{Labels: 20, Counted: 19, Matched: 18}
	if math.Abs(x.CountError()+0.05) > 1e-9 || math.Abs(x.Recall()-0.9) > 1e-9 || math.Abs(x.Precision()-18.0/19) > 1e-9 {
		t.Errorf("%v %v %v", x.CountError(), x.Recall(), x.Precision())
	}
	if !math.IsNaN((Tally{}).CountError()) {
		t.Error("no labels: error is undefined")
	}
}

func TestReport(t *testing.T) {
	c := clip(Crossing{T: 5, Class: "car", Dir: "in"})
	s := Report("run", []Result{Score(c, []Crossing{{T: 5, Class: "car", Dir: "in"}})})
	if !strings.Contains(s, "| s | car | 1 | 1 | 1 | 100.0% | 100.0% | +0.0% |") {
		t.Error(s)
	}
}

func TestLoadTestdata(t *testing.T) {
	cs, err := Load("testdata")
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) == 0 {
		t.Fatal("no clips")
	}
	for _, c := range cs {
		if len(c.Crossings) == 0 {
			t.Errorf("%s: no crossings", c.Name)
		}
		for i := 1; i < len(c.Crossings); i++ {
			if c.Crossings[i].T < c.Crossings[i-1].T {
				t.Errorf("%s: crossings out of order at %d", c.Name, i)
			}
		}
	}
}
