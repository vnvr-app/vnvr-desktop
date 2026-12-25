package plate

import (
	"slices"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// fakeFinder returns the next read of a script for every look.
type fakeFinder struct {
	reads []string
	n     int
	looks []vision.Box
}

func (f *fakeFinder) Find(img *vision.RGB, b vision.Box, _ []vision.Box) (*Plate, error) {
	f.looks = append(f.looks, b)
	if f.n >= len(f.reads) {
		return nil, nil
	}
	r := f.reads[f.n]
	f.n++
	if r == "" {
		return nil, nil
	}
	crop := vision.NewRGB(120, 30)
	return &Plate{Score: 0.9, Crop: crop, Read: Read{Text: r, Probs: probs(len(r), 0.95)}}, nil
}

// tracks makes real tracks of the given class and heights (the tracker
// keeps a track's class to itself).
func tracks(c vision.Class, hs ...float32) []*track.Track {
	tr := track.New(track.Config{})
	var dets []vision.Detection
	for i, h := range hs {
		x := float32(10 + i*300)
		dets = append(dets, vision.Detection{Box: vision.Box{X1: x, Y1: 10, X2: x + 2*h, Y2: 10 + h}, Class: c, Score: 0.9})
	}
	alive, _ := tr.Update(time.Unix(0, 0), dets)
	return alive
}

func TestCollectorVotesAndStops(t *testing.T) {
	f := &fakeFinder{reads: []string{"", "30E23510", "3OE23510", "30E23510", "99X99999"}}
	c := NewCollector(f, Rules{})
	img := vision.NewRGB(640, 360)
	tr := tracks(vision.Car, 100)[0]
	now := time.Unix(0, 0)
	for i := 0; i < 10; i++ {
		if err := c.Push(now.Add(time.Duration(i)*200*time.Millisecond), img, []*track.Track{tr}); err != nil {
			t.Fatal(err)
		}
	}
	// One miss, then three agreeing reads: done after 4 looks.
	if len(f.looks) != 4 {
		t.Fatalf("looks %d", len(f.looks))
	}
	r, ok := c.Take(tr.ID)
	if !ok || r.Text != "30E23510" || r.Confidence != High || r.Tried != 4 || r.Plate == nil || r.Vehicle == nil {
		t.Fatalf("%+v ok=%v", r, ok)
	}
	if _, ok := c.Take(tr.ID); ok {
		t.Error("taken twice")
	}
}

func TestCollectorSkipsSmallAndPeople(t *testing.T) {
	f := &fakeFinder{}
	c := NewCollector(f, Rules{})
	img := vision.NewRGB(640, 360)
	small := tracks(vision.Car, 20)[0]
	person := tracks(vision.Person, 200)[0]
	_ = c.Push(time.Unix(0, 0), img, []*track.Track{small, person})
	if len(f.looks) != 0 {
		t.Fatalf("looked %d times", len(f.looks))
	}
	if _, ok := c.Take(small.ID); ok {
		t.Error("small car has a result")
	}
}

func TestCollectorGapAndBudget(t *testing.T) {
	f := &fakeFinder{}
	c := NewCollector(f, Rules{PerFrame: 2, MinGap: time.Second})
	img := vision.NewRGB(640, 360)
	ts := tracks(vision.Car, 80, 120, 100)
	_ = c.Push(time.Unix(0, 0), img, ts)
	// The two biggest first.
	if len(f.looks) != 2 || f.looks[0].H() < f.looks[1].H() {
		t.Fatalf("looks %+v", f.looks)
	}
	_ = c.Push(time.Unix(0, int64(500*time.Millisecond)), img, ts)
	// Track 1 had no look yet; 2 and 3 wait for the gap.
	if len(f.looks) != 3 {
		t.Fatalf("looks %d", len(f.looks))
	}
	// Nothing read: unreadable, with the vehicle kept.
	big := ts[0]
	for _, x := range ts {
		if x.Box.H() > big.Box.H() {
			big = x
		}
	}
	r, ok := c.Take(big.ID)
	if !ok || r.Confidence != Unreadable || r.Vehicle == nil || r.Plate != nil {
		t.Fatalf("%+v", r)
	}
	c.Drop(ts)
	if _, ok := c.Take(ts[0].ID); ok {
		t.Error("dropped track has a result")
	}
}

// sceneFinder finds the plates of a scene that lie in the vehicle, first one
// first, like the detector would.
type sceneFinder struct{ plates map[string]vision.Box }

func (f *sceneFinder) Find(_ *vision.RGB, v vision.Box, skip []vision.Box) (*Plate, error) {
	for _, text := range []string{"94MN0511", "43D123749"} { // the printed text looks surer
		b, ok := f.plates[text]
		if !ok || b.X1 < v.X1 || b.X2 > v.X2 || b.Y1 < v.Y1 || b.Y2 > v.Y2 {
			continue
		}
		if slices.ContainsFunc(skip, func(s vision.Box) bool { return samePlace(s, b) }) {
			continue
		}
		return &Plate{Box: b, Score: 0.9, Crop: vision.NewRGB(60, 40), Read: Read{Text: text, Probs: probs(len(text), 0.95)}}, nil
	}
	return nil, nil
}

func at(x, y, w, h float32) vision.Box { return vision.Box{X1: x, Y1: y, X2: x + w, Y2: y + h} }

// letters draws a pattern of strokes that depends on seed at b, over whatever
// is there.
func letters(img *vision.RGB, b vision.Box, seed int, v uint8) {
	for x := int(b.X1) + 4; x+4 < int(b.X2); x += 10 {
		seed = seed*31 + 7
		for y := int(b.Y1) + 4; y < int(b.Y2)-4; y++ {
			for dx := 0; dx < 3; dx++ {
				if (y/5+seed)%3 == 0 && dx != seed%3 {
					continue
				}
				i := (y*img.W + x + dx) * 3
				img.Pix[i], img.Pix[i+1], img.Pix[i+2] = v, v, v
			}
		}
	}
}

func paint(img *vision.RGB, b vision.Box, v uint8) {
	for y := int(b.Y1); y < int(b.Y2); y++ {
		for x := int(b.X1); x < int(b.X2); x++ {
			i := (y*img.W + x) * 3
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = v, v, v
		}
	}
}

// TestCollectorPrintedText: text printed on the picture is found on the
// motorbikes riding past behind it, and is not their plate.
func TestCollectorPrintedText(t *testing.T) {
	text := at(50, 400, 120, 24)
	f := &sceneFinder{plates: map[string]vision.Box{"94MN0511": text}}
	c := NewCollector(f, Rules{EnoughAgree: 9})
	ts := tracks(vision.Motorcycle, 100, 101, 102)
	push := func(i int, tr *track.Track, body uint8, plate bool) {
		t.Helper()
		img := vision.NewRGB(800, 600)
		tr.Box = at(10, 250, 220, 250)
		paint(img, tr.Box, body)
		letters(img, text, 5, 250)
		delete(f.plates, "43D123749")
		if plate {
			f.plates["43D123749"] = at(80, 320, 60, 40)
		}
		if err := c.Push(time.Unix(int64(i), 0), img, []*track.Track{tr}); err != nil {
			t.Fatal(err)
		}
	}
	push(0, ts[0], 20, false)
	push(1, ts[1], 90, false) // other colour behind the same text: printed
	for i, tr := range ts[:2] {
		if r, ok := c.Take(tr.ID); !ok || r.Text != "" || r.Plate != nil {
			t.Errorf("vehicle %d: printed text read as %q", i, r.Text)
		}
	}
	push(2, ts[2], 150, true)
	if r, _ := c.Take(ts[2].ID); r.Text != "43D123749" {
		t.Errorf("read %q, want the vehicle's own plate", r.Text)
	}
}

// TestCollectorSamePlace: at a gate every vehicle stops with its plate at the
// same place, and a parked car's plate is seen again and again while people
// pass. Neither is printed text.
func TestCollectorSamePlace(t *testing.T) {
	place := at(200, 200, 90, 24)
	for name, seed := range map[string]func(i int) int{
		"gate":   func(i int) int { return 3 + 11*i },
		"parked": func(int) int { return 3 },
	} {
		f := &sceneFinder{plates: map[string]vision.Box{"43D123749": place}}
		c := NewCollector(f, Rules{EnoughAgree: 9})
		for i, tr := range tracks(vision.Car, 100, 101, 102, 103) {
			img := vision.NewRGB(800, 600)
			tr.Box = at(100, 100, 300, 150)
			paint(img, tr.Box, uint8(20+60*i)) // another car, or someone in front
			paint(img, place, uint8(225-10*(i%2)))
			letters(img, place, seed(i), 30)
			if err := c.Push(time.Unix(int64(i), 0), img, []*track.Track{tr}); err != nil {
				t.Fatal(err)
			}
			if r, ok := c.Take(tr.ID); !ok || r.Text != "43D123749" {
				t.Errorf("%s: vehicle %d read %q", name, i, r.Text)
			}
		}
	}
}
