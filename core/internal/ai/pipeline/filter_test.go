package pipeline

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// walk plays n frames (320x240) of one person whose box at frame i is
// box(i); nil means nobody in that frame.
func walk(t *testing.T, f *zone.Filter, n int, box func(i int) *vision.Box) []proto.Message {
	t.Helper()
	e := &Engine{NewDetector: func() Detector { return aitest.Detector{} }, StatsEvery: -1}
	frames := make(chan *vision.RGB)
	go func() {
		defer close(frames)
		for i := 0; i < n; i++ {
			var objs []aitest.Object
			if b := box(i); b != nil {
				objs = append(objs, aitest.Object{Box: *b, Level: 240})
			}
			frames <- aitest.Frame(320, 240, objs...)
		}
	}()
	var out []proto.Message
	err := e.RunFiltered(context.Background(), f, frames, MediaClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 5), nil, func(m proto.Message) {
		m.JPEG = nil
		out = append(out, m)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func starts(msgs []proto.Message) []proto.Message {
	var out []proto.Message
	for _, m := range msgs {
		if m.Type == proto.TypeStart {
			out = append(out, m)
		}
	}
	return out
}

// The person stands with feet at (55, 120): x 0.17, y 0.5 of the frame.
func standing(i int) *vision.Box {
	if i >= 25 {
		return nil
	}
	return &vision.Box{X1: 40, Y1: 40, X2: 70, Y2: 120}
}

var (
	leftHalf  = zone.Zone{ID: "gate", Points: []zone.Point{{X: 0, Y: 0}, {X: 0.5, Y: 0}, {X: 0.5, Y: 1}, {X: 0, Y: 1}}}
	rightHalf = zone.Zone{ID: "road", Points: []zone.Point{{X: 0.5, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 1}, {X: 0.5, Y: 1}}}
	// The top of the frame: the person's head is in it, the feet are not.
	sky = zone.Zone{ID: "sky", Points: []zone.Point{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 1, Y: 0.3}, {X: 0, Y: 0.3}}}
)

func TestFilterNoneIsA1(t *testing.T) {
	if s := starts(walk(t, nil, 60, standing)); len(s) != 1 || len(s[0].Zones) != 0 {
		t.Fatalf("starts %+v", s)
	}
}

func TestFilterZone(t *testing.T) {
	s := starts(walk(t, &zone.Filter{Zones: []zone.Zone{rightHalf, leftHalf}}, 60, standing))
	if len(s) != 1 || !slices.Equal(s[0].Zones, []string{"gate"}) {
		t.Fatalf("in the gate zone: %+v", s)
	}
	if s := starts(walk(t, &zone.Filter{Zones: []zone.Zone{rightHalf}}, 60, standing)); len(s) != 0 {
		t.Fatalf("outside every zone: %+v", s)
	}
	// Bottom-centre, not overlap: a box reaching into the zone does not count.
	if s := starts(walk(t, &zone.Filter{Zones: []zone.Zone{sky}}, 60, standing)); len(s) != 0 {
		t.Fatalf("head in the zone, feet out: %+v", s)
	}
}

func TestFilterWalksIntoZone(t *testing.T) {
	// From the right side to the left over 40 frames (8 s), then gone.
	moving := func(i int) *vision.Box {
		if i >= 40 {
			return nil
		}
		x := float32(260 - i*5)
		return &vision.Box{X1: x, Y1: 40, X2: x + 30, Y2: 120}
	}
	msgs := walk(t, &zone.Filter{Zones: []zone.Zone{leftHalf}}, 90, moving)
	s := starts(msgs)
	if len(s) != 1 || !slices.Equal(s[0].Zones, []string{"gate"}) {
		t.Fatalf("starts %+v", s)
	}
	if msgs[len(msgs)-1].Type != proto.TypeEnd {
		t.Fatalf("not ended: %+v", msgs[len(msgs)-1])
	}
}

func TestFilterClasses(t *testing.T) {
	if s := starts(walk(t, &zone.Filter{Classes: []string{"car"}}, 60, standing)); len(s) != 0 {
		t.Fatalf("person reported to a car-only channel: %+v", s)
	}
	if s := starts(walk(t, &zone.Filter{Classes: []string{"car", "person"}}, 60, standing)); len(s) != 1 {
		t.Fatalf("person not reported: %+v", s)
	}
}
