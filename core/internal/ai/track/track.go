// Package track links detections across frames into tracks, in the manner of
// ByteTrack (Zhang et al., 2022, MIT): a constant-velocity Kalman filter per
// track predicts its box, high-score detections are matched first, then
// low-score detections are tried against the tracks still unmatched, which
// keeps a track alive through partial occlusion without starting tracks from
// noise.
//
// Differences from the reference implementation, chosen for a few frames per
// second on a sub stream: matching is greedy by IoU instead of Hungarian (few
// objects per frame), the filter runs on (cx, cy, w, h) with independent axes,
// and ages are in time rather than frames so the frame rate can change.
package track

import (
	"math"
	"sort"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Config tunes the tracker. Zero fields take the defaults in New.
type Config struct {
	High     float32       // detections at or above this start and extend tracks (0.5)
	Low      float32       // detections between Low and High only extend them (0.1)
	New      float32       // a detection must score this to start a track (0.6)
	MatchIoU float32       // least IoU for a first-round match (0.2)
	LowIoU   float32       // least IoU for a second-round match (0.4)
	MaxLost  time.Duration // a track unseen this long is dropped (2 s)
	// Near: a strong detection that overlaps no track still continues an
	// unmatched track of its group whose predicted centre is within Near of
	// its larger side and whose size is alike (1.0; <0: off). Small, fast
	// objects (a motorbike far away, a new track with no speed yet) often
	// do not overlap their prediction at all.
	Near float32
}

// Track is one object followed over time.
type Track struct {
	ID    uint64
	Group Group      // person, vehicle or one custom class; tracks never cross groups
	Box   vision.Box // filtered
	Det   vision.Box // of the last matched detection
	// Moved is the farthest the box centre has been from where the track
	// started, in multiples of the box's larger side.
	Moved float32
	Score float32 // of the last matched detection
	// First and Last are the times of the first and last matched detections.
	First, Last time.Time
	// Hits counts matched detections; Strong counts those scoring >= High.
	Hits, Strong int
	// Lost is true when the last update did not see the track.
	Lost bool

	kf      kalman
	classes map[vision.Class]int
	origin  vision.Box
}

// Class is the class seen most often on the track.
func (t *Track) Class() vision.Class {
	best, n := vision.Class(-1), -1
	for c, k := range t.classes {
		if k > n || (k == n && c < best) {
			best, n = c, k
		}
	}
	return best
}

// Group separates people from vehicles. Each custom class is a group of its
// own, numbered like the class, so a helmet track never takes a person's
// detection and appearances of different custom classes stay apart.
type Group int

const (
	GroupPerson Group = iota
	// GroupVehicle is cars, buses and trucks. Two-wheelers have their own
	// group so a car's track never takes a passing motorbike's detection
	// (seen on a street video, 2026-12-20: motorbikes counted as cars).
	GroupVehicle
	GroupTwoWheeler
)

// IsVehicle reports whether g is cars or two-wheelers.
func (g Group) IsVehicle() bool { return g == GroupVehicle || g == GroupTwoWheeler }

// Kind is the group appearances and zones go by: two-wheelers are
// vehicles there, one "vehicle" appearance for all of them.
func (g Group) Kind() Group {
	if g == GroupTwoWheeler {
		return GroupVehicle
	}
	return g
}

// GroupOf maps a class to its group.
func GroupOf(c vision.Class) Group {
	if c.Custom() {
		return Group(c)
	}
	if c == vision.Motorcycle || c == vision.Bicycle {
		return GroupTwoWheeler
	}
	if c.Vehicle() {
		return GroupVehicle
	}
	return GroupPerson
}

// Tracker holds the live tracks of one channel. It is not safe for
// concurrent use.
type Tracker struct {
	cfg    Config
	tracks []*Track
	nextID uint64
	last   time.Time
}

// New returns a tracker.
func New(c Config) *Tracker {
	if c.High == 0 {
		c.High = 0.5
	}
	if c.Low == 0 {
		c.Low = 0.1
	}
	if c.New == 0 {
		c.New = 0.6
	}
	if c.MatchIoU == 0 {
		c.MatchIoU = 0.2
	}
	if c.LowIoU == 0 {
		c.LowIoU = 0.4
	}
	if c.MaxLost == 0 {
		c.MaxLost = 2 * time.Second
	}
	if c.Near == 0 {
		c.Near = 1
	}
	return &Tracker{cfg: c, nextID: 1}
}

// Update advances every track to time now with this frame's detections. It
// returns the tracks alive after the update (matched or recently lost) and
// the ones dropped by it.
func (tr *Tracker) Update(now time.Time, dets []vision.Detection) (alive, dropped []*Track) {
	dt := 0.0
	if !tr.last.IsZero() {
		dt = now.Sub(tr.last).Seconds()
	}
	tr.last = now
	for _, t := range tr.tracks {
		t.kf.predict(dt)
	}
	var high, low []vision.Detection
	for _, d := range dets {
		switch {
		case d.Score >= tr.cfg.High:
			high = append(high, d)
		case d.Score >= tr.cfg.Low:
			low = append(low, d)
		}
	}
	matched := map[*Track]bool{}
	// Round 1: strong detections against every track.
	restHigh := tr.match(tr.tracks, high, tr.cfg.MatchIoU, matched, now)
	// Round 2: weak detections against tracks that were seen last frame and
	// are still unmatched.
	var cand []*Track
	for _, t := range tr.tracks {
		if !matched[t] && !t.Lost {
			cand = append(cand, t)
		}
	}
	tr.match(cand, low, tr.cfg.LowIoU, matched, now)
	// Round 3: strong detections left over, by distance.
	if tr.cfg.Near > 0 && len(restHigh) > 0 {
		restHigh = tr.matchNear(restHigh, matched, now)
	}

	keep := tr.tracks[:0]
	for _, t := range tr.tracks {
		if !matched[t] {
			t.Lost = true
			if now.Sub(t.Last) > tr.cfg.MaxLost {
				dropped = append(dropped, t)
				continue
			}
		}
		keep = append(keep, t)
	}
	tr.tracks = keep
	for _, d := range restHigh {
		if d.Score < tr.cfg.New {
			continue
		}
		t := &Track{ID: tr.nextID, Group: GroupOf(d.Class), Box: d.Box, Det: d.Box, origin: d.Box, Score: d.Score, First: now, Last: now,
			Hits: 1, Strong: 1, classes: map[vision.Class]int{d.Class: 1}}
		t.kf.init(d.Box)
		tr.nextID++
		tr.tracks = append(tr.tracks, t)
	}
	return append([]*Track(nil), tr.tracks...), dropped
}

// Flush drops every track (end of stream) and returns them.
func (tr *Tracker) Flush() []*Track {
	out := tr.tracks
	tr.tracks = nil
	return out
}

type pair struct {
	t   *Track
	d   int
	iou float32
}

// match pairs tracks and detections greedily by IoU and updates matched
// tracks. It returns the detections left over.
func (tr *Tracker) match(tracks []*Track, dets []vision.Detection, least float32, matched map[*Track]bool, now time.Time) []vision.Detection {
	var pairs []pair
	for _, t := range tracks {
		if matched[t] {
			continue
		}
		pb := t.kf.box()
		for i, d := range dets {
			if GroupOf(d.Class) != t.Group {
				continue
			}
			if iou := vision.IoU(pb, d.Box); iou >= least {
				pairs = append(pairs, pair{t, i, iou})
			}
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].iou > pairs[j].iou })
	return tr.apply(pairs, dets, matched, now)
}

// matchNear pairs unmatched tracks and detections whose boxes do not
// overlap but are close (Config.Near), nearest first. Score is the
// closeness in pair.iou (higher is nearer).
func (tr *Tracker) matchNear(dets []vision.Detection, matched map[*Track]bool, now time.Time) []vision.Detection {
	var pairs []pair
	for _, t := range tr.tracks {
		if matched[t] {
			continue
		}
		pb := t.kf.box()
		pw, ph := pb.W(), pb.H()
		for i, d := range dets {
			if GroupOf(d.Class) != t.Group {
				continue
			}
			side := max(d.Box.W(), d.Box.H(), 1)
			// Alike in size: neither side more than twice the other.
			if r := d.Box.W() / max(pw, 1); r < 0.5 || r > 2 {
				continue
			}
			if r := d.Box.H() / max(ph, 1); r < 0.5 || r > 2 {
				continue
			}
			dx := (d.Box.X1 + d.Box.X2 - pb.X1 - pb.X2) / 2
			dy := (d.Box.Y1 + d.Box.Y2 - pb.Y1 - pb.Y2) / 2
			dist := float32(math.Sqrt(float64(dx*dx+dy*dy))) / side
			if dist <= tr.cfg.Near {
				pairs = append(pairs, pair{t, i, 1 - dist/(tr.cfg.Near+1)})
			}
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].iou > pairs[j].iou })
	return tr.apply(pairs, dets, matched, now)
}

// apply takes pairs best first, updates the matched tracks and returns the
// detections left over.
func (tr *Tracker) apply(pairs []pair, dets []vision.Detection, matched map[*Track]bool, now time.Time) []vision.Detection {
	used := make([]bool, len(dets))
	for _, p := range pairs {
		if matched[p.t] || used[p.d] {
			continue
		}
		matched[p.t], used[p.d] = true, true
		d := dets[p.d]
		p.t.kf.update(d.Box)
		p.t.Box = p.t.kf.box()
		p.t.Det = d.Box
		p.t.Moved = max(p.t.Moved, moved(p.t.origin, d.Box))
		p.t.Score = d.Score
		p.t.Last = now
		p.t.Lost = false
		p.t.Hits++
		if d.Score >= tr.cfg.High {
			p.t.Strong++
		}
		p.t.classes[d.Class]++
	}
	var rest []vision.Detection
	for i, d := range dets {
		if !used[i] {
			rest = append(rest, d)
		}
	}
	return rest
}

// moved is how far b's centre is from a's, relative to a's larger side.
func moved(a, b vision.Box) float32 {
	dx := (b.X1 + b.X2 - a.X1 - a.X2) / 2
	dy := (b.Y1 + b.Y2 - a.Y1 - a.Y2) / 2
	side := max(a.W(), a.H(), 1)
	return float32(math.Sqrt(float64(dx*dx+dy*dy))) / side
}

// kalman is a constant-velocity filter on (cx, cy, w, h), each axis its own
// 2-state filter (position, velocity).
type kalman struct {
	x [4][2]float64    // state per axis
	p [4][2][2]float64 // covariance per axis
}

func (k *kalman) init(b vision.Box) {
	m := measure(b)
	for i := range k.x {
		k.x[i] = [2]float64{m[i], 0}
		s := max(m[2], m[3]) // uncertainty scales with object size
		k.p[i] = [2][2]float64{{(0.1 * s) * (0.1 * s), 0}, {0, (0.5 * s) * (0.5 * s)}}
	}
}

func measure(b vision.Box) [4]float64 {
	return [4]float64{float64(b.X1+b.X2) / 2, float64(b.Y1+b.Y2) / 2, float64(b.W()), float64(b.H())}
}

func (k *kalman) predict(dt float64) {
	if dt <= 0 {
		return
	}
	s := max(k.x[2][0], k.x[3][0], 1)
	q := (0.2 * s) * (0.2 * s) * dt // process noise grows with time and size
	for i := range k.x {
		x, p := &k.x[i], &k.p[i]
		x[0] += x[1] * dt
		// P = F P F' + Q, F = [[1 dt] [0 1]]
		p00 := p[0][0] + dt*(p[1][0]+p[0][1]) + dt*dt*p[1][1]
		p01 := p[0][1] + dt*p[1][1]
		p10 := p[1][0] + dt*p[1][1]
		p[0][0], p[0][1], p[1][0] = p00+q*dt*dt/4, p01, p10
		p[1][1] += q
		if i >= 2 && x[0] < 1 { // sizes stay positive
			x[0] = 1
		}
	}
}

func (k *kalman) update(b vision.Box) {
	m := measure(b)
	s := max(m[2], m[3], 1)
	r := (0.05 * s) * (0.05 * s) // measurement noise
	for i := range k.x {
		x, p := &k.x[i], &k.p[i]
		y := m[i] - x[0]
		sv := p[0][0] + r
		k0, k1 := p[0][0]/sv, p[1][0]/sv
		x[0] += k0 * y
		x[1] += k1 * y
		p00, p01 := p[0][0], p[0][1]
		p[0][0] -= k0 * p00
		p[0][1] -= k0 * p01
		p[1][0] -= k1 * p00
		p[1][1] -= k1 * p01
	}
}

func (k *kalman) box() vision.Box {
	cx, cy, w, h := k.x[0][0], k.x[1][0], max(k.x[2][0], 1), max(k.x[3][0], 1)
	return vision.Box{X1: float32(cx - w/2), Y1: float32(cy - h/2), X2: float32(cx + w/2), Y2: float32(cy + h/2)}
}
