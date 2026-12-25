package count

import (
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

const w, h = 1000, 1000

var t0 = time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)

func at(i int) time.Time { return t0.Add(time.Duration(i) * 200 * time.Millisecond) }

// A horizontal line across the middle, A on the left: "in" is downwards
// (the right-hand side of A->B on the screen).
var middle = zone.Zone{ID: "l1", Type: zone.TypeLine, Points: []zone.Point{{X: 0.1, Y: 0.5}, {X: 0.9, Y: 0.5}}}

// obj is one object per frame: a box whose bottom-centre is at (x, y)
// (pixels).
type obj struct {
	x, y  float32
	class vision.Class
}

func box(o obj) vision.Detection {
	bw, bh := float32(60), float32(80)
	if o.class == vision.Person {
		bw, bh = 30, 80
	}
	return vision.Detection{Box: vision.Box{X1: o.x - bw/2, Y1: o.y - bh, X2: o.x + bw/2, Y2: o.y}, Score: 0.9, Class: o.class}
}

// run feeds frames of objects through a tracker and a counter, then ends
// the stream, and returns every object.
func run(t *testing.T, lines []zone.Zone, frames [][]obj) []Object {
	t.Helper()
	return runRules(t, lines, frames, Rules{})
}

func runRules(t *testing.T, lines []zone.Zone, frames [][]obj, r Rules) []Object {
	t.Helper()
	tr := track.New(track.Config{})
	c := New(lines, r)
	var out []Object
	for i, f := range frames {
		var dets []vision.Detection
		for _, o := range f {
			dets = append(dets, box(o))
		}
		alive, gone := tr.Update(at(i), dets)
		out = append(out, c.Push(at(i), alive, gone, w, h)...)
	}
	return append(out, c.Flush(tr.Flush())...)
}

// path moves one object from (x, y0) to (x, y1) in n frames.
func path(x, y0, y1 float32, n int, class vision.Class) [][]obj {
	var out [][]obj
	for i := 0; i < n; i++ {
		y := y0 + (y1-y0)*float32(i)/float32(n-1)
		out = append(out, []obj{{x, y, class}})
	}
	return out
}

func TestCrossingDirections(t *testing.T) {
	down := run(t, []zone.Zone{middle}, path(500, 200, 800, 20, vision.Car))
	if len(down) != 1 || down[0].Dir != proto.DirIn || len(down[0].Crossings) != 1 || down[0].Crossings[0].Line != "l1" {
		t.Fatalf("down: %+v", down)
	}
	up := run(t, []zone.Zone{middle}, path(500, 800, 200, 20, vision.Car))
	if len(up) != 1 || up[0].Dir != proto.DirOut {
		t.Fatalf("up: %+v", up)
	}
	// Reversing the line's points swaps in and out.
	rev := zone.Zone{ID: "l1", Type: zone.TypeLine, Points: []zone.Point{middle.Points[1], middle.Points[0]}}
	if r := run(t, []zone.Zone{rev}, path(500, 200, 800, 20, vision.Car)); len(r) != 1 || r[0].Dir != proto.DirOut {
		t.Fatalf("reversed: %+v", r)
	}
}

func TestCrossingTimeIsWhenTheLineWasPassed(t *testing.T) {
	// 20 frames from y=200 to y=800: y=500 is passed between frames 9 and 10.
	o := run(t, []zone.Zone{middle}, path(500, 200, 800, 20, vision.Car))
	if got := o[0].Crossings[0].At; got.Before(at(9)) || got.After(at(11)) {
		t.Fatalf("crossed at %v, want about %v", got, at(10))
	}
}

func TestNoLinesMeansPass(t *testing.T) {
	o := run(t, nil, path(500, 200, 800, 20, vision.Car))
	if len(o) != 1 || o[0].Dir != proto.DirPass || o[0].Class != vision.Car {
		t.Fatalf("%+v", o)
	}
}

func TestBesideTheLineIsNotACrossing(t *testing.T) {
	// The line ends at x=0.9 (+10% of its length: 0.98); x=0.99 is beyond.
	o := run(t, []zone.Zone{middle}, path(990, 200, 800, 20, vision.Car))
	if len(o) != 1 || o[0].Dir != proto.DirPass || len(o[0].Crossings) != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestJitterOnTheLineIsNotACrossing(t *testing.T) {
	// A person standing on the line, swaying inside the band.
	var frames [][]obj
	for i := 0; i < 30; i++ {
		y := float32(500 + 8*(i%2*2-1))
		frames = append(frames, []obj{{500, y, vision.Person}})
	}
	o := run(t, []zone.Zone{middle}, frames)
	if len(o) != 1 || len(o[0].Crossings) != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestOneFrameOverTheLineIsNotACrossing(t *testing.T) {
	// Walks down to just above the line, one frame below it, then back up.
	var frames [][]obj
	for i := 0; i < 10; i++ {
		frames = append(frames, []obj{{500, float32(300 + i*15), vision.Person}})
	}
	frames = append(frames, []obj{{500, 540, vision.Person}})
	for i := 0; i < 10; i++ {
		frames = append(frames, []obj{{500, float32(440 - i*15), vision.Person}})
	}
	o := run(t, []zone.Zone{middle}, frames)
	if len(o) != 1 || len(o[0].Crossings) != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestEachDirectionCountsOnce(t *testing.T) {
	// Down, up, down again: in and out once each; the object ends "in".
	var frames [][]obj
	frames = append(frames, path(500, 200, 800, 30, vision.Person)...)
	frames = append(frames, path(500, 800, 200, 30, vision.Person)...)
	frames = append(frames, path(500, 200, 800, 30, vision.Person)...)
	o := run(t, []zone.Zone{middle}, frames)
	if len(o) != 1 || len(o[0].Crossings) != 2 || o[0].Dir != proto.DirIn {
		t.Fatalf("%+v", o)
	}
}

func TestParkedCarIsNotCounted(t *testing.T) {
	var frames [][]obj
	for i := 0; i < 50; i++ {
		frames = append(frames, []obj{{300, 300, vision.Car}})
	}
	if o := run(t, nil, frames); len(o) != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestStandingPersonCounts(t *testing.T) {
	var frames [][]obj
	for i := 0; i < 20; i++ {
		frames = append(frames, []obj{{300, 300, vision.Person}})
	}
	if o := run(t, nil, frames); len(o) != 1 || o[0].Class != vision.Person {
		t.Fatalf("%+v", o)
	}
}

func TestRiderIsCountedAsTheMotorbike(t *testing.T) {
	// A motorbike and its rider move down together; the rider's feet are
	// inside the bike's box.
	var frames [][]obj
	for i := 0; i < 20; i++ {
		y := float32(200 + i*30)
		frames = append(frames, []obj{{500, y, vision.Motorcycle}, {500, y - 20, vision.Person}})
	}
	o := run(t, []zone.Zone{middle}, frames)
	if len(o) != 1 || o[0].Class != vision.Motorcycle || o[0].Dir != proto.DirIn {
		t.Fatalf("%+v", o)
	}
}

func TestPedestrianNextToMotorbikeCounts(t *testing.T) {
	var frames [][]obj
	for i := 0; i < 20; i++ {
		y := float32(200 + i*30)
		frames = append(frames, []obj{{300, y, vision.Motorcycle}, {700, 400, vision.Person}})
	}
	o := run(t, nil, frames)
	if len(o) != 2 {
		t.Fatalf("%+v", o)
	}
}

func TestShortTrackIsNotCounted(t *testing.T) {
	if o := run(t, nil, path(500, 200, 260, 4, vision.Car)); len(o) != 0 {
		t.Fatalf("%+v", o)
	}
}

func TestCameraMovementIsNotACrossing(t *testing.T) {
	// Three parked cars above the line for 8 s, then the camera zooms: over
	// a second they all slide 150 px down, across the line, and stay.
	parked := func(dy float32) []obj {
		return []obj{{200, 440 + dy, vision.Car}, {400, 450 + dy, vision.Car}, {650, 445 + dy, vision.Car}}
	}
	var frames [][]obj
	for i := 0; i < 40; i++ {
		frames = append(frames, parked(0))
	}
	for dy := float32(25); dy < 150; dy += 25 {
		frames = append(frames, parked(dy))
	}
	for i := 0; i < 30; i++ {
		frames = append(frames, parked(150))
	}
	if o := run(t, []zone.Zone{middle}, frames); len(o) != 0 {
		t.Fatalf("%+v", o)
	}
	// Without the check (no share is ever enough) the zoom would count.
	if o := runRules(t, []zone.Zone{middle}, frames, Rules{CameraShare: 2}); len(o) != 3 || o[0].Dir != proto.DirIn {
		t.Fatalf("without the check: %+v", o)
	}
}

func TestTrafficAloneIsNotCameraMovement(t *testing.T) {
	// Two parked cars stay put while a motorbike crosses: it counts.
	var frames [][]obj
	for i := 0; i < 40; i++ {
		f := []obj{{150, 300, vision.Car}, {850, 300, vision.Car}}
		if i >= 10 {
			f = append(f, obj{500, float32(200 + (i-10)*20), vision.Motorcycle})
		}
		frames = append(frames, f)
	}
	o := run(t, []zone.Zone{middle}, frames)
	if len(o) != 1 || o[0].Class != vision.Motorcycle || o[0].Dir != proto.DirIn {
		t.Fatalf("%+v", o)
	}
}

func TestFastPersonIsAMotorbike(t *testing.T) {
	// The bike under a rider is often missed far away: a "person" moving
	// 600 px in 4 s, 80 px tall, is about 2 of its heights a second.
	o := run(t, []zone.Zone{middle}, path(500, 200, 800, 20, vision.Person))
	if len(o) != 1 || o[0].Class != vision.Motorcycle || o[0].Dir != proto.DirIn {
		t.Fatalf("%+v", o)
	}
	// Off, it stays a person.
	o = runRules(t, []zone.Zone{middle}, path(500, 200, 800, 20, vision.Person), Rules{RiderSpeed: -1})
	if len(o) != 1 || o[0].Class != vision.Person {
		t.Fatalf("off: %+v", o)
	}
}

func TestWalkingPersonStaysAPerson(t *testing.T) {
	// 600 px in 20 s: under half a height a second.
	o := run(t, []zone.Zone{middle}, path(500, 200, 800, 100, vision.Person))
	if len(o) != 1 || o[0].Class != vision.Person || o[0].Dir != proto.DirIn {
		t.Fatalf("%+v", o)
	}
}

// rideBeside moves a motorbike and a person down together, the person dx
// pixels to the side (feet outside the bike's box when dx > 30).
func rideBeside(dx float32) [][]obj {
	var frames [][]obj
	for i := 0; i < 20; i++ {
		y := float32(200 + i*30)
		frames = append(frames, []obj{{500, y, vision.Motorcycle}, {500 + dx, y - 10, vision.Person}})
	}
	return frames
}

func TestPersonCrossingWithABikeIsTheRider(t *testing.T) {
	o := run(t, []zone.Zone{middle}, rideBeside(40))
	if len(o) != 1 || o[0].Class != vision.Motorcycle || o[0].Dir != proto.DirIn {
		t.Fatalf("%+v", o)
	}
	o = runRules(t, []zone.Zone{middle}, rideBeside(40), Rules{Pair: -1, RiderSpeed: -1})
	if len(o) != 2 {
		t.Fatalf("off: %+v", o)
	}
}

func TestPersonFarFromTheBikeIsNotPaired(t *testing.T) {
	o := run(t, []zone.Zone{middle}, rideBeside(300))
	if len(o) != 2 {
		t.Fatalf("%+v", o)
	}
	for _, x := range o {
		if x.Dir != proto.DirIn {
			t.Fatalf("%+v", o)
		}
	}
}

func TestFastCrossingCountsUnderASecond(t *testing.T) {
	// 0.8 s from y=380 to y=620: too short for an object, long enough for
	// a crossing.
	fast := path(500, 380, 620, 5, vision.Motorcycle)
	if o := run(t, []zone.Zone{middle}, fast); len(o) != 1 || o[0].Dir != proto.DirIn {
		t.Fatalf("%+v", o)
	}
	if o := runRules(t, []zone.Zone{middle}, fast, Rules{CrossDuration: -1}); len(o) != 0 {
		t.Fatalf("off: %+v", o)
	}
	// Without a line it is still too short.
	if o := run(t, nil, fast); len(o) != 0 {
		t.Fatalf("no line: %+v", o)
	}
}

func TestRiderWhoseBikeDidNotCrossCounts(t *testing.T) {
	// The bike is found only in the first half (its track does not reach
	// the line); the rider is followed all the way across.
	var frames [][]obj
	for i := 0; i < 20; i++ {
		y := float32(200 + i*30)
		f := []obj{{500, y - 20, vision.Person}}
		if i < 10 {
			f = append(f, obj{500, y, vision.Motorcycle})
		}
		frames = append(frames, f)
	}
	crossed := func(o []Object) (n int, class vision.Class) {
		for _, x := range o {
			if x.Dir != proto.DirPass {
				n++
				class = x.Class
			}
		}
		return
	}
	if n, c := crossed(run(t, []zone.Zone{middle}, frames)); n != 1 || c != vision.Motorcycle {
		t.Fatalf("%d crossings, class %v", n, c)
	}
	if n, _ := crossed(runRules(t, []zone.Zone{middle}, frames, Rules{Pair: -1})); n != 0 {
		t.Fatalf("off: %d crossings", n)
	}
}

func TestRiderIsToldFromPedestrian(t *testing.T) {
	// A rider on a motorbike, and a pedestrian standing apart.
	tr := track.New(track.Config{})
	c := New([]zone.Zone{middle}, Rules{})
	var rider, walker bool
	for i := 0; i < 20; i++ {
		y := float32(200 + i*30)
		dets := []vision.Detection{box(obj{500, y, vision.Motorcycle}), box(obj{500, y - 20, vision.Person}), box(obj{900, 300, vision.Person})}
		alive, gone := tr.Update(at(i), dets)
		c.Push(at(i), alive, gone, w, h)
		rider, walker = false, false
		for _, a := range alive {
			if a.Class() != vision.Person {
				continue
			}
			if a.Box.X1 < 700 {
				rider = c.Rider(a)
			} else {
				walker = c.Rider(a)
			}
		}
	}
	if !rider || walker {
		t.Fatalf("rider %v, pedestrian %v", rider, walker)
	}
}
