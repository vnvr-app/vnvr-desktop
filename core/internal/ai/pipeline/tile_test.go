package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

func TestGridCoversTheFrame(t *testing.T) {
	g := Grid(2, 2, 0.2)
	if len(g) != 4 {
		t.Fatalf("%d regions", len(g))
	}
	if g[0].X1 != 0 || g[0].Y1 != 0 || g[3].X2 != 1 || g[3].Y2 != 1 {
		t.Fatalf("%+v", g)
	}
	// Neighbours overlap.
	if g[0].X2 <= g[1].X1 || g[0].Y2 <= g[2].Y1 {
		t.Fatalf("no overlap: %+v", g)
	}
}

func line(ax, ay, bx, by float64) []zone.Zone {
	return []zone.Zone{{ID: "l", Type: zone.TypeLine, Points: []zone.Point{{X: ax, Y: ay}, {X: bx, Y: by}}}}
}

func TestLineRegion(t *testing.T) {
	r, ok := LineRegion(line(0.4, 0.5, 0.6, 0.5), 1280, 720)
	if !ok {
		t.Fatal("short line: no region")
	}
	if r.X1 > 0.4 || r.X2 < 0.6 || r.Y1 > 0.5-0.25 || r.Y2 < 0.5+0.12 {
		t.Fatalf("region does not hold the line and its band: %+v", r)
	}
	// About square in pixels.
	pw, ph := (r.X2-r.X1)*1280, (r.Y2-r.Y1)*720
	if pw/ph < 0.9 || pw/ph > 1.1 {
		t.Fatalf("not square: %.0fx%.0f", pw, ph)
	}
	// Near an edge it slides in rather than being cut.
	r, ok = LineRegion(line(0.4, 0.95, 0.6, 0.95), 1280, 720)
	if !ok || r.Y2 != 1 || r.Y2-r.Y1 < 0.37 {
		t.Fatalf("at the bottom: %+v %v", r, ok)
	}
	// A line across the whole frame needs the whole frame.
	if _, ok := LineRegion(line(0, 0.75, 1, 0.75), 1280, 720); ok {
		t.Fatal("full-width line gave a region")
	}
	if _, ok := LineRegion(nil, 1280, 720); ok {
		t.Fatal("no lines gave a region")
	}
}

// fakeDet reports the first pixel whose red is 255 as a 10x10 car box at
// that pixel, so a crop's box can be checked against the whole frame's.
type fakeDet struct{ sizes [][2]int }

func (f *fakeDet) Detect(img *vision.RGB) ([]vision.Detection, error) {
	f.sizes = append(f.sizes, [2]int{img.W, img.H})
	for i := 0; i < len(img.Pix); i += 3 {
		if img.Pix[i] == 255 {
			x, y := float32((i/3)%img.W), float32((i/3)/img.W)
			return []vision.Detection{{Box: vision.Box{X1: x, Y1: y, X2: x + 10, Y2: y + 10}, Score: 0.9, Class: vision.Car}}, nil
		}
	}
	return nil, nil
}

func TestTiledMapsAndMergesBoxes(t *testing.T) {
	img := vision.NewRGB(200, 100)
	img.Pix[(60*200+150)*3] = 255
	f := &fakeDet{}
	td := &Tiled{Inner: f, Regions: []Region{{0.5, 0.4, 1, 1}}, Whole: true}
	d, err := td.Detect(img)
	if err != nil {
		t.Fatal(err)
	}
	// The whole frame and the region both find it: one box, in frame pixels.
	if len(d) != 1 || d[0].Box.X1 != 150 || d[0].Box.Y1 != 60 {
		t.Fatalf("%+v", d)
	}
	if len(f.sizes) != 2 || f.sizes[1] != [2]int{100, 60} {
		t.Fatalf("detector saw %v", f.sizes)
	}
	// Without the whole frame the region's box is still in frame pixels.
	td = &Tiled{Inner: &fakeDet{}, Regions: []Region{{0.5, 0.4, 1, 1}}}
	if d, _ := td.Detect(img); len(d) != 1 || d[0].Box.X1 != 150 || d[0].Box.Y1 != 60 {
		t.Fatalf("region only: %+v", d)
	}
}

func TestTiledLinesPicksTheRegionOnce(t *testing.T) {
	img := vision.NewRGB(1280, 720)
	f := &fakeDet{}
	td := &Tiled{Inner: f, Lines: line(0.4, 0.5, 0.6, 0.5), Whole: true}
	td.Detect(img)
	td.Detect(img)
	if len(td.Regions) != 1 || len(f.sizes) != 4 {
		t.Fatalf("regions %+v, %d detections", td.Regions, len(f.sizes))
	}
	// A full-width line: only the whole frame.
	f = &fakeDet{}
	td = &Tiled{Inner: f, Lines: line(0, 0.75, 1, 0.75), Whole: true}
	td.Detect(img)
	if len(f.sizes) != 1 {
		t.Fatalf("%d detections", len(f.sizes))
	}
}

func TestMergeDropsCutBoxInsideAWholeOne(t *testing.T) {
	whole := tiled{vision.Detection{Box: vision.Box{X1: 0, Y1: 0, X2: 100, Y2: 100}, Score: 0.5, Class: vision.Car}, false}
	cut := tiled{vision.Detection{Box: vision.Box{X1: 50, Y1: 0, X2: 100, Y2: 100}, Score: 0.9, Class: vision.Car}, true}
	other := tiled{vision.Detection{Box: vision.Box{X1: 50, Y1: 0, X2: 100, Y2: 100}, Score: 0.9, Class: vision.Person}, true}
	d := merge([]tiled{cut, whole, other})
	if len(d) != 2 || d[0].Score != 0.5 || d[1].Class != vision.Person {
		t.Fatalf("%+v", d)
	}
}

func TestEngineFocusOnlyWithLines(t *testing.T) {
	sizes := func(focus bool, f *zone.Filter) [][2]int {
		fd := &fakeDet{}
		e := &Engine{NewDetector: func() Detector { return fd }, Focus: focus, StatsEvery: -1}
		frames := make(chan *vision.RGB, 2)
		frames <- vision.NewRGB(1280, 720)
		frames <- vision.NewRGB(1280, 720)
		close(frames)
		clock := MediaClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 5)
		if err := e.RunFiltered(context.Background(), f, frames, clock, nil, func(proto.Message) {}); err != nil {
			t.Fatal(err)
		}
		return fd.sizes
	}
	short := &zone.Filter{Zones: line(0.4, 0.5, 0.6, 0.5)}
	if s := sizes(true, short); len(s) != 4 || s[1] == [2]int{1280, 720} {
		t.Fatalf("focus with a line: detector saw %v", s)
	}
	if s := sizes(false, short); len(s) != 2 {
		t.Fatalf("focus off: %v", s)
	}
	if s := sizes(true, nil); len(s) != 2 {
		t.Fatalf("no lines: %v", s)
	}
}
