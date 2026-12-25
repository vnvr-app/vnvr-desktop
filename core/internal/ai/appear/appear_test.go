package appear

import (
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

var t0 = time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)

const fps = 5

// scene describes, per frame index, the objects on screen.
type scene func(i int) []aitest.Object

func person(x float32) aitest.Object {
	return aitest.Object{Box: vision.Box{X1: x, Y1: 40, X2: x + 30, Y2: 120}, Level: 240}
}

func car(x float32) aitest.Object {
	return aitest.Object{Box: vision.Box{X1: x, Y1: 150, X2: x + 80, Y2: 190}, Level: 240}
}

// run plays frames [0, n) through detector, tracker and aggregator, then
// keeps feeding empty frames for flushFor so appearances can end.
func run(t *testing.T, sc scene, n int, r Rules) []Update {
	t.Helper()
	tr := track.New(track.Config{})
	ag := New(r)
	var out []Update
	total := n + 15*fps
	for i := 0; i < total; i++ {
		var objs []aitest.Object
		if i < n {
			objs = sc(i)
		}
		img := aitest.Frame(320, 240, objs...)
		dets, _ := aitest.Detector{}.Detect(img)
		now := t0.Add(time.Duration(i) * time.Second / fps)
		alive, gone := tr.Update(now, dets)
		out = append(out, ag.Push(Frame{Time: now, Image: img, Alive: alive, Dropped: gone})...)
	}
	return append(out, ag.Flush(t0.Add(time.Duration(total)*time.Second/fps))...)
}

func types(us []Update) (starts, ends []Update) {
	for _, u := range us {
		switch u.Type {
		case "start":
			starts = append(starts, u)
		case "end":
			ends = append(ends, u)
		}
	}
	return
}

func TestShortTrackIsNotAnAppearance(t *testing.T) {
	// 4 frames = 0.6 s: under the 1 s minimum.
	us := run(t, func(i int) []aitest.Object { return []aitest.Object{person(float32(20 + i*5))} }, 4, Rules{})
	if len(us) != 0 {
		t.Fatalf("got %+v", us)
	}
}

func TestWeakDetectionsAreNotAnAppearance(t *testing.T) {
	weak := func(i int) []aitest.Object {
		o := person(float32(20 + i*5))
		o.Level = 125 // scores ~0.45: tracked only if a strong detection started it
		return []aitest.Object{o}
	}
	if us := run(t, weak, 30, Rules{}); len(us) != 0 {
		t.Fatalf("got %+v", us)
	}
}

func TestPersonAppearance(t *testing.T) {
	us := run(t, func(i int) []aitest.Object { return []aitest.Object{person(float32(20 + i*5))} }, 20, Rules{})
	starts, ends := types(us)
	if len(starts) != 1 || len(ends) != 1 {
		t.Fatalf("starts %d ends %d: %+v", len(starts), len(ends), us)
	}
	s, e := starts[0], ends[0]
	if s.Kind != Person || s.Class != vision.Person || !s.Start.Equal(t0) || s.Picture == nil {
		t.Fatalf("start %+v", s)
	}
	if want := t0.Add(19 * time.Second / fps); !e.End.Equal(want) || e.Key != s.Key {
		t.Fatalf("end %v want %v (key %d/%d)", e.End, want, e.Key, s.Key)
	}
}

func TestMergeWithinTenSeconds(t *testing.T) {
	// Person A for 2 s, gone 6 s, person B for 2 s: one appearance.
	sc := func(i int) []aitest.Object {
		switch {
		case i < 10:
			return []aitest.Object{person(float32(20 + i*5))}
		case i >= 40 && i < 50:
			return []aitest.Object{person(float32(250 - (i-40)*5))}
		}
		return nil
	}
	starts, ends := types(run(t, sc, 50, Rules{}))
	if len(starts) != 1 || len(ends) != 1 {
		t.Fatalf("starts %d ends %d", len(starts), len(ends))
	}
	if want := t0.Add(49 * time.Second / fps); !ends[0].End.Equal(want) {
		t.Fatalf("end %v want %v", ends[0].End, want)
	}
}

func TestSplitAfterMoreThanTenSeconds(t *testing.T) {
	sc := func(i int) []aitest.Object {
		switch {
		case i < 10:
			return []aitest.Object{person(float32(20 + i*5))}
		case i >= 70 && i < 80: // 12 s after the first left
			return []aitest.Object{person(float32(250 - (i-70)*5))}
		}
		return nil
	}
	starts, ends := types(run(t, sc, 80, Rules{}))
	if len(starts) != 2 || len(ends) != 2 || starts[0].Key == starts[1].Key {
		t.Fatalf("starts %+v ends %+v", starts, ends)
	}
}

func TestMaxCountAndKinds(t *testing.T) {
	sc := func(i int) []aitest.Object {
		return []aitest.Object{person(float32(10 + i*3)), person(float32(150 + i*3)), car(float32(10 + i*8))}
	}
	starts, ends := types(run(t, sc, 20, Rules{}))
	if len(starts) != 2 || len(ends) != 2 {
		t.Fatalf("starts %+v", starts)
	}
	for _, e := range ends {
		switch e.Kind {
		case Person:
			if e.MaxCount != 2 {
				t.Fatalf("people max count %d", e.MaxCount)
			}
		case Vehicle:
			if e.Class != vision.Car || e.MaxCount != 1 {
				t.Fatalf("vehicle %+v", e)
			}
		}
	}
}

func TestParkedCarIsNotAnAppearance(t *testing.T) {
	if us := run(t, func(int) []aitest.Object { return []aitest.Object{car(100)} }, 50, Rules{}); len(us) != 0 {
		t.Fatalf("parked car made %+v", us)
	}
}

func TestLongAppearanceIsSplit(t *testing.T) {
	sc := func(i int) []aitest.Object { return []aitest.Object{person(float32(20 + (i%40)*5))} }
	starts, ends := types(run(t, sc, 20*fps, Rules{MaxSpan: 8 * time.Second}))
	if len(starts) < 2 || len(ends) != len(starts) {
		t.Fatalf("starts %d ends %d", len(starts), len(ends))
	}
	if !ends[0].End.Equal(starts[1].Start) {
		t.Fatalf("split leaves a gap: %v vs %v", ends[0].End, starts[1].Start)
	}
}

// relabel turns aitest's people into a custom class.
type relabel struct{ to vision.Class }

func (r relabel) Detect(img *vision.RGB) ([]vision.Detection, error) {
	dets, err := aitest.Detector{}.Detect(img)
	for i := range dets {
		if dets[i].Class == vision.Person {
			dets[i].Class = r.to
		}
	}
	return dets, err
}

func TestCustomClassIsObject(t *testing.T) {
	fire, _ := vision.ClassNamed("fire")
	tr := track.New(track.Config{})
	ag := New(Rules{})
	var out []Update
	for i := 0; i < 20*fps; i++ {
		var objs []aitest.Object
		if i < 3*fps {
			objs = []aitest.Object{person(50), car(200)} // car parked: not an event
		}
		img := aitest.Frame(320, 240, objs...)
		dets, _ := relabel{fire}.Detect(img)
		now := t0.Add(time.Duration(i) * time.Second / fps)
		alive, gone := tr.Update(now, dets)
		out = append(out, ag.Push(Frame{Time: now, Image: img, Alive: alive, Dropped: gone})...)
	}
	starts, ends := types(out)
	if len(starts) != 1 || len(ends) != 1 {
		t.Fatalf("starts %d ends %d", len(starts), len(ends))
	}
	if starts[0].Kind != Object || starts[0].Class != fire || starts[0].Class.String() != "fire" {
		t.Fatalf("start %+v", starts[0])
	}
}
