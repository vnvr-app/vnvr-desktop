package zone

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
)

func pts(xy ...float64) []Point {
	out := []Point{}
	for i := 0; i+1 < len(xy); i += 2 {
		out = append(out, Point{xy[i], xy[i+1]})
	}
	return out
}

func TestContains(t *testing.T) {
	square := Zone{ID: "a", Points: pts(0.2, 0.2, 0.6, 0.2, 0.6, 0.6, 0.2, 0.6)}
	// An L shape (concave): the notch at the top right is outside.
	ell := Zone{ID: "l", Points: pts(0, 0, 0.5, 0, 0.5, 0.5, 1, 0.5, 1, 1, 0, 1)}
	tri := Zone{ID: "t", Points: pts(0.5, 0, 1, 1, 0, 1)}
	cases := []struct {
		z    Zone
		p    Point
		want bool
	}{
		{square, Point{0.4, 0.4}, true},
		{square, Point{0.1, 0.4}, false},
		{square, Point{0.7, 0.4}, false},
		{square, Point{0.2, 0.4}, true}, // on an edge
		{square, Point{0.6, 0.6}, true}, // a corner
		{square, Point{0.4, 0.61}, false},
		{ell, Point{0.25, 0.25}, true},
		{ell, Point{0.75, 0.25}, false}, // the notch
		{ell, Point{0.75, 0.75}, true},
		{ell, Point{0.5, 0.25}, true}, // the inner edge
		{tri, Point{0.5, 0.9}, true},
		{tri, Point{0.1, 0.1}, false},
		{tri, Point{0.5, 1}, true}, // the base, where feet touch
		{tri, Point{1.5, 1}, false},
		{Zone{Points: pts(0, 0, 1, 1)}, Point{0.5, 0.5}, false}, // not a polygon
	}
	for i, c := range cases {
		if got := c.z.Contains(c.p); got != c.want {
			t.Errorf("case %d: %v in %s = %v", i, c.p, c.z.ID, got)
		}
	}
}

func TestIn(t *testing.T) {
	left := Zone{ID: "l", Points: pts(0, 0, 0.5, 0, 0.5, 1, 0, 1)}
	mid := Zone{ID: "m", Points: pts(0.4, 0, 0.8, 0, 0.8, 1, 0.4, 1)}
	if ids, ok := In(nil, Point{0.9, 0.9}); !ok || ids != nil {
		t.Fatal("no zones: the whole frame")
	}
	if ids, ok := In([]Zone{left, mid}, Point{0.45, 0.5}); !ok || !slices.Equal(ids, []string{"l", "m"}) {
		t.Fatalf("both: %v", ids)
	}
	if _, ok := In([]Zone{left, mid}, Point{0.9, 0.5}); ok {
		t.Fatal("outside every zone")
	}
}

func TestBottomCentre(t *testing.T) {
	p := BottomCentre(100, 300, 400, 640, 480)
	if math.Abs(p.X-200.0/640) > 1e-9 || math.Abs(p.Y-400.0/480) > 1e-9 {
		t.Fatalf("point %v", p)
	}
	if (BottomCentre(1, 2, 3, 0, 0) != Point{}) {
		t.Fatal("no frame size")
	}
}

func TestThresholds(t *testing.T) {
	ln, lh := Thresholds(Low)
	mn, mh := Thresholds("")
	hn, hh := Thresholds(High)
	if !(ln > mn && mn > hn && lh > mh && mh > hh) || mn != 0.6 || mh != 0.5 {
		t.Fatalf("thresholds %v %v %v %v %v %v", ln, lh, mn, mh, hn, hh)
	}
}

func TestAllows(t *testing.T) {
	var none *Filter
	if !none.Allows("person") || !(&Filter{}).Allows("helmet") {
		t.Fatal("empty filter allows all")
	}
	f := &Filter{Classes: []string{"person", "motorbike"}}
	if !f.Allows("person") || !f.Allows("motorcycle") || f.Allows("car") {
		t.Fatal("classes")
	}
}

func TestNormalize(t *testing.T) {
	z, err := NormalizeZones([]Zone{{ID: "z1", Name: "Cổng", Points: pts(0.123456, 0, 1, 0, 1, 1)}})
	if err != nil || z[0].Points[0].X != 0.1235 {
		t.Fatalf("%v %v", z, err)
	}
	if z, _ := NormalizeZones(nil); z == nil {
		t.Fatal("nil zones")
	}
	twelve := pts(0, 0, .1, 0, .2, 0, .3, 0, .4, 0, .5, 0, .6, 0, .7, 0, .8, 0, .9, 0, 1, 0, 1, 1)
	if _, err := NormalizeZones([]Zone{{ID: "a", Points: twelve}}); err != nil {
		t.Fatal(err)
	}
	tri := pts(0, 0, 1, 0, 1, 1)
	bad := [][]Zone{
		{{ID: "a", Points: append(twelve, Point{0, 1})}}, // 13 points
		{{ID: "a", Points: pts(0, 0, 1, 1)}},             // 2 points
		{{ID: "a", Points: pts(0, 0, 1.2, 0, 1, 1)}},     // outside 0..1
		{{ID: "a", Points: []Point{{math.NaN(), 0}, {1, 0}, {1, 1}}}},
		{{ID: "A!", Points: tri}},
		{{ID: "a", Points: tri}, {ID: "a", Points: tri}},
		{{ID: "a", Points: tri}, {ID: "b", Points: tri}, {ID: "c", Points: tri}, {ID: "d", Points: tri}, {ID: "e", Points: tri}},
		{{ID: "a", Name: "a name that is far too long to be a zone name here", Points: tri}},
	}
	for i, zs := range bad {
		if _, err := NormalizeZones(zs); !errors.Is(err, ErrInvalid) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	c, err := NormalizeClasses([]string{"person", "motorcycle", "motorbike", "helmet"})
	if err != nil || !slices.Equal(c, []string{"person", "motorbike", "helmet"}) {
		t.Fatalf("classes %v %v", c, err)
	}
	if _, err := NormalizeClasses([]string{"Bad Class"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad class")
	}
}

func TestLines(t *testing.T) {
	line := Zone{ID: "l1", Type: TypeLine, Name: "Cổng", Points: []Point{{0.1, 0.5}, {0.9, 0.5}}}
	area := Zone{ID: "a1", Points: []Point{{0, 0}, {0.2, 0}, {0.2, 0.2}}}
	got, err := NormalizeZones([]Zone{area, line})
	if err != nil || len(got) != 2 || got[1].Type != TypeLine || got[0].Type != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if a := Areas(got); len(a) != 1 || a[0].ID != "a1" {
		t.Fatalf("areas %+v", a)
	}
	if l := Lines(got); len(l) != 1 || l[0].ID != "l1" {
		t.Fatalf("lines %+v", l)
	}
	// "in" is the right-hand side of A->B on the screen: below a line drawn
	// left to right.
	if line.Side(Point{0.5, 0.7}) <= 0 || line.Side(Point{0.5, 0.3}) >= 0 {
		t.Fatal("side")
	}
	if a := line.Along(Point{0.5, 0.9}); a < 0.49 || a > 0.51 {
		t.Fatalf("along %v", a)
	}
	// A line is not a polygon: with only lines, the whole frame counts.
	if _, ok := In([]Zone{line}, Point{0.9, 0.9}); !ok {
		t.Fatal("a line filtered a point")
	}
	if ids, ok := In(got, Point{0.1, 0.1}); !ok || len(ids) != 1 || ids[0] != "a1" {
		t.Fatalf("in %v %v", ids, ok)
	}
	bad := []Zone{
		{ID: "x", Type: TypeLine, Points: []Point{{0, 0}, {1, 1}, {0, 1}}},
		{ID: "x", Type: TypeLine, Points: []Point{{0.5, 0.5}, {0.505, 0.5}}},
		{ID: "x", Type: "circle", Points: []Point{{0, 0}, {1, 1}, {0, 1}}},
	}
	for _, z := range bad {
		if _, err := NormalizeZones([]Zone{z}); err == nil {
			t.Fatalf("accepted %+v", z)
		}
	}
	// Lines have their own limit, besides the polygons'.
	var many []Zone
	for i := range MaxZones {
		many = append(many, Zone{ID: fmt.Sprintf("a%d", i), Points: area.Points})
	}
	for i := range MaxLines {
		many = append(many, Zone{ID: fmt.Sprintf("l%d", i), Type: TypeLine, Points: line.Points})
	}
	if _, err := NormalizeZones(many); err != nil {
		t.Fatal(err)
	}
	many = append(many, Zone{ID: "l9", Type: TypeLine, Points: line.Points})
	if _, err := NormalizeZones(many); err == nil {
		t.Fatal("too many lines accepted")
	}
}
