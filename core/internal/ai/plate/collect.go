package plate

import (
	"sort"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Rules tune a Collector; zero fields take the defaults.
type Rules struct {
	// MaxReads per track (8) and the least time between two (100 ms).
	MaxReads int
	MinGap   time.Duration
	// PerFrame bounds the plates looked for in one frame (2): the
	// biggest vehicles go first, the rest wait for the next frame.
	PerFrame int
	// MinHeight is the least vehicle height in pixels worth a look (64):
	// below it the plate is a few pixels wide.
	MinHeight float32
	// EnoughAgree stops reading a track once this many reads agree with
	// high probability (3), to spare the CPU.
	EnoughAgree int
}

func (r Rules) withDefaults() Rules {
	if r.MaxReads <= 0 {
		r.MaxReads = 8
	}
	if r.MinGap <= 0 {
		r.MinGap = 100 * time.Millisecond
	}
	if r.PerFrame <= 0 {
		r.PerFrame = 2
	}
	if r.MinHeight <= 0 {
		r.MinHeight = 64
	}
	if r.EnoughAgree <= 0 {
		r.EnoughAgree = 3
	}
	return r
}

// Finder is what a Collector needs from a Reader (tests fake it).
type Finder interface {
	// Find reads the best plate in vehicle, except at the skip boxes (of
	// the frame), and returns nil when there is none.
	Find(img *vision.RGB, vehicle vision.Box, skip []vision.Box) (*Plate, error)
}

// Collector reads the plates of a channel's vehicle tracks over the frames
// they are seen in, and votes when a track ends. Not safe for concurrent
// use.
type Collector struct {
	f      Finder
	rules  Rules
	tracks map[uint64]*trackPlates
	text   printedText
	// Tried and Found count looks and plates found since the start (for
	// the camera's readability score and the bench).
	Tried, Found int
}

type trackPlates struct {
	looks   []look
	tried   int
	last    time.Time
	bestQ   float64
	vehicle *vision.RGB // the vehicle when the best plate was seen (or the biggest look)
	vArea   float32
	done    bool
	class   vision.Class
}

// look is one plate found on a track.
type look struct {
	plate  *Plate
	q      float64 // how good the picture of the plate is
	colour color.Name
	conf   float64 // of colour; 0 = not looked at
}

func (tp *trackPlates) reads() []Read {
	out := make([]Read, len(tp.looks))
	for i, l := range tp.looks {
		out[i] = l.plate.Read
	}
	return out
}

func (tp *trackPlates) best() *Plate {
	var best *Plate
	q := 0.0
	for _, l := range tp.looks {
		if best == nil || l.q > q {
			best, q = l.plate, l.q
		}
	}
	return best
}

// forget drops the looks at place, which holds printed text.
func (tp *trackPlates) forget(place vision.Box) {
	kept := tp.looks[:0]
	for _, l := range tp.looks {
		if !samePlace(l.plate.Box, place) {
			kept = append(kept, l)
		}
	}
	tp.looks = kept
	tp.bestQ = 0
	for _, l := range kept {
		tp.bestQ = max(tp.bestQ, l.q)
	}
}

// NewCollector returns a collector reading with f.
func NewCollector(f Finder, r Rules) *Collector {
	return &Collector{f: f, rules: r.withDefaults(), tracks: map[uint64]*trackPlates{}}
}

// PlateClass reports whether c is a vehicle that carries a plate.
func PlateClass(c vision.Class) bool {
	switch c {
	case vision.Car, vision.Motorcycle, vision.Bus, vision.Truck:
		return true
	}
	return false
}

// Push looks for plates on this frame's vehicle tracks.
func (c *Collector) Push(now time.Time, img *vision.RGB, alive []*track.Track) error {
	var cand []*track.Track
	for _, t := range alive {
		if t.Lost || !PlateClass(t.Class()) || t.Box.H() < c.rules.MinHeight {
			continue
		}
		tp := c.tracks[t.ID]
		if tp == nil {
			tp = &trackPlates{}
			c.tracks[t.ID] = tp
		}
		tp.class = t.Class()
		if tp.done || len(tp.looks) >= c.rules.MaxReads || tp.tried >= 3*c.rules.MaxReads ||
			(!tp.last.IsZero() && now.Sub(tp.last) < c.rules.MinGap) {
			continue
		}
		cand = append(cand, t)
	}
	// Biggest first: a big vehicle is close and its plate legible.
	sort.Slice(cand, func(i, j int) bool { return cand[i].Box.Area() > cand[j].Box.Area() })
	if len(cand) > c.rules.PerFrame {
		cand = cand[:c.rules.PerFrame]
	}
	var tint color.Tint
	tinted, grey := false, false
	var skip []vision.Box
	if len(cand) > 0 {
		skip = c.text.here(img)
	}
	for _, t := range cand {
		tp := c.tracks[t.ID]
		tp.last = now
		tp.tried++
		c.Tried++
		p, err := c.f.Find(img, t.Box.Expand(0.03), skip)
		if err != nil {
			return err
		}
		if p != nil && c.text.check(img, p.Box) {
			for _, o := range c.tracks {
				o.forget(p.Box)
			}
			// The vehicle's own plate may have been the second best.
			skip = append(c.text.here(img), p.Box)
			if p, err = c.f.Find(img, t.Box.Expand(0.03), skip); err != nil {
				return err
			}
		}
		if p == nil {
			// No plate yet: keep the biggest view of the vehicle, so an
			// unreadable result still shows what was looked at.
			if len(tp.looks) == 0 && t.Box.Area() > tp.vArea {
				tp.vehicle, tp.vArea = Crop(img, t.Box), t.Box.Area()
			}
			continue
		}
		c.Found++
		// Bigger, sharper and surer plates weigh more in the vote.
		q := float64(p.Score) * min(1, float64(p.Crop.W)/120) * min(1, p.Crop.Sharpness(vision.Box{X2: float32(p.Crop.W), Y2: float32(p.Crop.H)})/400+0.5)
		p.Read.Weight = max(q, 0.05)
		// The background colour, unless the camera is in infrared (a
		// yellow plate is as white as a white one in a grey picture).
		if !tinted {
			tint, grey = color.FrameTint(img)
			tinted = true
		}
		lk := look{plate: p}
		if !grey {
			lk.colour, lk.conf = Background(p.Crop, tint)
		}
		// The picture kept is the one the OCR was surest of, so the
		// person checking a result sees the plate as it was read.
		mp := max(meanProb(p.Read.Probs), 0.05)
		if lk.q = q * mp * mp; lk.q > tp.bestQ {
			tp.bestQ = lk.q
			tp.vehicle = Crop(img, t.Box)
		}
		tp.looks = append(tp.looks, lk)
		if agree(tp.reads()) >= c.rules.EnoughAgree {
			tp.done = true
		}
	}
	return nil
}

// agree counts the reads equal to the most common sure read.
func agree(rs []Read) int {
	n := map[string]int{}
	best := 0
	for _, r := range rs {
		if len(r.Probs) == 0 {
			continue
		}
		lo := r.Probs[0]
		for _, p := range r.Probs {
			lo = min(lo, p)
		}
		if lo < 0.8 {
			continue
		}
		t := Fix(Normalize(r.Text))
		n[t]++
		best = max(best, n[t])
	}
	return best
}

// TrackResult is a finished track's plate.
type TrackResult struct {
	Result
	Plate   *Plate      // the best plate seen (nil if none)
	Vehicle *vision.RGB // the vehicle in that frame
	Tried   int         // looks at the track
	// Color is the plate's background colour, voted over the plates
	// found ("unknown" in infrared or with no plate), ColorShare the
	// winner's share of the votes.
	Color      color.Name
	ColorShare float64
}

// Take votes on the track's reads and forgets it. ok is false for a track
// that was never looked at (too small, not a vehicle).
func (c *Collector) Take(id uint64) (TrackResult, bool) {
	tp := c.tracks[id]
	delete(c.tracks, id)
	if tp == nil || tp.tried == 0 {
		return TrackResult{}, false
	}
	r := TrackResult{Result: Vote(tp.reads()), Plate: tp.best(), Vehicle: tp.vehicle, Tried: tp.tried}
	colours := colourVote{}
	for _, l := range tp.looks {
		if l.conf > 0 {
			colours.add(l.colour, l.conf*l.plate.Read.Weight)
		}
	}
	r.Color, r.ColorShare = colours.result()
	return r, true
}

// Drop forgets tracks that ended without an object (parked, riders).
func (c *Collector) Drop(gone []*track.Track) {
	for _, t := range gone {
		delete(c.tracks, t.ID)
	}
}
