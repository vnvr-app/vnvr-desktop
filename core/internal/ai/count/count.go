// Package count turns tracks into objects, one per person or vehicle that
// went past the camera: it decides
// which counting lines a track crossed and in which direction, leaves out
// parked vehicles and people riding a two-wheeler, and reports each object
// once, when its track ends.
//
// Appearances (package appear) stay as they are: they say "someone is at the
// gate" for events and alerts. Objects are what counts, searches and traces
// are built on.
package count

import (
	"math"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Rules tune the counter. Zero fields take the defaults.
type Rules struct {
	// MinDuration and MinStrong are what a track needs to count at all,
	// the same as an appearance: 1 s, 3 detections.
	MinDuration time.Duration
	MinStrong   int
	// CrossDuration replaces MinDuration for a track that crossed a line
	// (0.5 s; <0: off): near the camera a motorbike crosses the whole
	// frame in under a second, and a crossing already needs Hold frames
	// on each side, so noise rarely makes one.
	CrossDuration time.Duration
	// VehicleMove is how far a vehicle must move, in multiples of its box's
	// larger side, to count (0.5): parked cars are not traffic.
	VehicleMove float32
	// Margin is the band on each side of a line, as a fraction of the
	// frame, where a track has no side yet (0.015): jitter on the line is
	// not a crossing.
	Margin float64
	// Hold is how many frames in a row a track must be on the new side
	// before the crossing counts (2).
	Hold int
	// Ends is how far beyond either end of a line a crossing still counts,
	// as a fraction of the line's length (0.1).
	Ends float64
	// RiderShare is the share of a person track's frames on a two-wheeler
	// that makes it a rider (0.5).
	RiderShare float64
	// RiderSpeed: a person track that moved at least this many of its own
	// box heights per second, start to end, is a rider whose two-wheeler
	// the detector missed (seen from behind or far away, small models find
	// the rider and not the motorbike), and counts as a motorcycle (1.5;
	// walking is about 0.8, running 1.8 but rarely straight). <0: off.
	RiderSpeed float64
	// A person crossing a line within Pair (1 s) of a two-wheeler crossing it
	// the same way, less than PairBox (0.8) of the bike's larger box side
	// apart, is that bike's rider or passenger: it does not
	// count again. The other way round, a rider (RiderShare, or paired)
	// whose crossing no two-wheeler crossing matches (Counter.alone) counts
	// as a motorcycle: its bike's track broke up or lagged at the line, and the
	// rider is all that crossed. Pair <0 turns both off.
	Pair    time.Duration
	PairBox float64
	// Camera movement (a PTZ camera turning or zooming) moves parked
	// vehicles across lines. A track is a reference once it is ParkedAge
	// old (5 s) and has moved less than ParkedMove (0.3 box sides); when at
	// least two references exist and CameraShare of them (0.6) jump more
	// than CameraJump (0.008 of the frame) in one frame, the camera moved:
	// lines pause for Freeze (2 s) and the jumps count as nothing.
	ParkedAge   time.Duration
	ParkedMove  float32
	CameraShare float64
	CameraJump  float64
	Freeze      time.Duration
}

func (r *Rules) defaults() {
	if r.MinDuration == 0 {
		r.MinDuration = time.Second
	}
	if r.MinStrong == 0 {
		r.MinStrong = 3
	}
	if r.VehicleMove == 0 {
		r.VehicleMove = 0.5
	}
	if r.Margin == 0 {
		r.Margin = 0.015
	}
	if r.Hold == 0 {
		r.Hold = 2
	}
	if r.Ends == 0 {
		r.Ends = 0.1
	}
	if r.RiderShare == 0 {
		r.RiderShare = 0.5
	}
	if r.CrossDuration == 0 {
		r.CrossDuration = 500 * time.Millisecond
	}
	if r.RiderSpeed == 0 {
		r.RiderSpeed = 1.5
	}
	if r.Pair == 0 {
		r.Pair = time.Second
	}
	if r.PairBox == 0 {
		r.PairBox = 0.8
	}
	if r.ParkedAge == 0 {
		r.ParkedAge = 5 * time.Second
	}
	if r.ParkedMove == 0 {
		r.ParkedMove = 0.3
	}
	if r.CameraShare == 0 {
		r.CameraShare = 0.6
	}
	if r.CameraJump == 0 {
		r.CameraJump = 0.008
	}
	if r.Freeze == 0 {
		r.Freeze = 2 * time.Second
	}
}

// Object is one finished track that counts.
type Object struct {
	TrackID     uint64
	Group       track.Group
	Class       vision.Class
	First, Last time.Time
	Score       float32 // best detection score of the track
	// Dir is proto.DirIn or DirOut (the latest crossing of any line, so a
	// track that went in, out and in again is "in") or DirPass.
	Dir       string
	Crossings []proto.Crossing
}

type lineState struct {
	side  int // -1, +1; 0 before the track left the band once
	from  zone.Point
	fromD float64
	cand  int // the other side, while it is being held
	candN int
	candP zone.Point
	candD float64
	candT time.Time
}

type state struct {
	lines   map[string]*lineState
	crossed []proto.Crossing
	done    map[string]bool // line id + dir already counted
	lastDir string          // of the latest crossing, recorded or not
	frames  int             // person frames seen
	rider   int             // of those, on a two-wheeler
	best    float32
	// last is the bottom-centre in the previous frame (seen false before
	// the first), moved the track's Moved then.
	last  zone.Point
	seen  bool
	moved float32
	// cam: the camera moved while the track was followed, so its own
	// movement cannot be told from the camera's.
	cam bool
	// For RiderSpeed: where and when the track was first seen (pixels),
	// and the sum of its box heights over n frames.
	first   [2]float64
	firstT  time.Time
	lastPx  [2]float64
	heights float64
	n       int
	// paired: a person crossing paired with a two-wheeler's (Pair).
	paired bool
	hits   []hit // a person's crossings, for the riders whose bike did not cross
	person bool  // a person track (not a custom class)
	bike   bool  // a two-wheeler track
}

// hit is one crossing, kept for Pair.
type hit struct {
	s    *state
	line string
	dir  string
	at   time.Time
	x, y float64 // where it crossed, pixels
	size float64 // the box's larger side, pixels
	idx  int     // in s.crossed
}

// Counter follows the tracks of one channel. It is not safe for concurrent
// use.
type Counter struct {
	r      Rules
	lines  []zone.Zone
	tracks map[uint64]*state
	frozen time.Time // lines pause until then (camera movement)
	recent map[string][]hit
	bikes  map[string][]hit // two-wheeler crossings of the last bikeKeep, by line
}

// bikeKeep is how long two-wheeler crossings are kept to tell a rider
// whose bike crossed from one whose bike did not: longer than a person
// track usually lives after its crossing.
const bikeKeep = time.Minute

// aloneBox is how far apart, in the larger box side of the two, a rider's
// crossing and a two-wheeler's still match for alone.
const aloneBox = 2.0

// CameraMoved reports whether the counter saw the camera move in the last
// Freeze (for logs and tests).
func (c *Counter) CameraMoved(now time.Time) bool { return now.Before(c.frozen) }

// New returns a counter for the channel's counting lines (lines that are not
// zone.TypeLine are ignored).
func New(lines []zone.Zone, r Rules) *Counter {
	r.defaults()
	return &Counter{r: r, lines: zone.Lines(lines), tracks: map[uint64]*state{}, recent: map[string][]hit{},
		bikes: map[string][]hit{}}
}

// Push feeds one frame: alive are the tracks that passed the channel's
// filter, gone the tracks the tracker dropped. It returns the objects whose
// track ended. w and h are the frame size in pixels.
func (c *Counter) Push(now time.Time, alive, gone []*track.Track, w, h int) []Object {
	var bikes []vision.Box
	for _, t := range alive {
		if !t.Lost && isTwoWheeler(t.Class()) {
			bikes = append(bikes, t.Box)
		}
	}
	if c.cameraMoved(now, alive, w, h) {
		c.frozen = now.Add(c.r.Freeze)
		for _, t := range alive {
			if s := c.tracks[t.ID]; s != nil {
				s.cam = true
				s.lines = map[string]*lineState{}
			}
		}
	}
	frozen := now.Before(c.frozen)
	for _, t := range alive {
		s := c.tracks[t.ID]
		if s == nil {
			s = &state{lines: map[string]*lineState{}, done: map[string]bool{}}
			c.tracks[t.ID] = s
		}
		if t.Lost {
			continue // the box is only predicted
		}
		p := zone.BottomCentre(float64(t.Box.X1), float64(t.Box.X2), float64(t.Box.Y2), w, h)
		if !s.seen {
			s.first, s.firstT = [2]float64{p.X * float64(w), p.Y * float64(h)}, now
			s.person = t.Group == track.GroupPerson && !t.Class().Custom()
		}
		s.bike = isTwoWheeler(t.Class())
		s.lastPx = [2]float64{p.X * float64(w), p.Y * float64(h)}
		s.heights += float64(t.Box.H())
		s.n++
		s.last, s.seen, s.moved = p, true, t.Moved
		if frozen {
			s.cam = true
			s.lines = map[string]*lineState{}
		}
		s.best = max(s.best, t.Score)
		if t.Group == track.GroupPerson && !t.Class().Custom() {
			s.frames++
			if onBike(t.Box, bikes) {
				s.rider++
			}
		}
		if frozen {
			continue
		}
		for _, l := range c.lines {
			if c.step(s, l, p, now) {
				c.pair(s, l, t, w, h, now)
			}
		}
	}
	var out []Object
	for _, t := range gone {
		if o, ok := c.finish(t); ok {
			out = append(out, o)
		}
	}
	return out
}

// Flush ends every track still followed (end of stream); tracks are the
// tracker's remaining tracks (track.Tracker.Flush).
func (c *Counter) Flush(tracks []*track.Track) []Object {
	var out []Object
	for _, t := range tracks {
		if o, ok := c.finish(t); ok {
			out = append(out, o)
		}
	}
	c.tracks = map[uint64]*state{}
	return out
}

// cameraMoved compares this frame with the last one on the reference
// tracks (old, nearly still vehicles): if most of them jumped at once, the
// picture moved, not they.
func (c *Counter) cameraMoved(now time.Time, alive []*track.Track, w, h int) bool {
	refs, jumped := 0, 0
	for _, t := range alive {
		s := c.tracks[t.ID]
		if s == nil || !s.seen || t.Lost || !t.Group.IsVehicle() {
			continue
		}
		if now.Sub(t.First) < c.r.ParkedAge || s.moved >= c.r.ParkedMove {
			continue
		}
		refs++
		p := zone.BottomCentre(float64(t.Box.X1), float64(t.Box.X2), float64(t.Box.Y2), w, h)
		if math.Hypot(p.X-s.last.X, p.Y-s.last.Y) > c.r.CameraJump {
			jumped++
		}
	}
	return refs >= 2 && float64(jumped) >= c.r.CameraShare*float64(refs)
}

// pair compares the crossing s just made of l with the recent ones: a person
// and a two-wheeler crossing together are one bike and its rider.
func (c *Counter) pair(s *state, l zone.Zone, t *track.Track, w, h int, now time.Time) {
	if c.r.Pair < 0 || len(s.crossed) == 0 || (!s.person && !s.bike) {
		return
	}
	x := s.crossed[len(s.crossed)-1]
	if x.Line != l.ID {
		return
	}
	me := hit{s: s, line: l.ID, dir: x.Dir, at: x.At, x: s.last.X * float64(w), y: s.last.Y * float64(h),
		size: float64(max(t.Box.W(), t.Box.H())), idx: len(s.crossed) - 1}
	keep := c.recent[l.ID][:0]
	for _, o := range c.recent[l.ID] {
		if now.Sub(o.at) <= 2*c.r.Pair {
			keep = append(keep, o)
		}
	}
	c.recent[l.ID] = append(keep, me)
	if s.person {
		s.hits = append(s.hits, me)
	} else {
		bk := c.bikes[l.ID][:0]
		for _, o := range c.bikes[l.ID] {
			if now.Sub(o.at) <= bikeKeep {
				bk = append(bk, o)
			}
		}
		c.bikes[l.ID] = append(bk, me)
	}
	for _, o := range keep {
		if o.dir != me.dir || o.s.person == me.s.person || (!o.s.bike && !me.s.bike) {
			continue
		}
		dt := me.at.Sub(o.at)
		if dt < 0 {
			dt = -dt
		}
		person, bike := o, me
		if me.s.person {
			person, bike = me, o
		}
		if dt > c.r.Pair || person.s.paired || math.Hypot(person.x-bike.x, person.y-bike.y) > c.r.PairBox*bike.size {
			continue
		}
		person.s.paired = true
		// The person's crossing is the bike's: it does not count. done stays
		// set, so jitter on the line cannot count it later.
		cr := person.s.crossed
		person.s.crossed = append(cr[:person.idx:person.idx], cr[person.idx+1:]...)
		return
	}
}

// step moves one track along one line. It reports whether a new crossing
// was recorded.
func (c *Counter) step(s *state, l zone.Zone, p zone.Point, now time.Time) bool {
	ls := s.lines[l.ID]
	if ls == nil {
		ls = &lineState{}
		s.lines[l.ID] = ls
	}
	d := l.Side(p)
	side := 0
	switch {
	case d > c.r.Margin:
		side = 1
	case d < -c.r.Margin:
		side = -1
	}
	if side == 0 {
		return false // in the band: no change, no reset
	}
	if ls.side == 0 || side == ls.side {
		ls.side, ls.from, ls.fromD, ls.cand, ls.candN = side, p, d, 0, 0
		return false
	}
	if ls.cand != side {
		ls.cand, ls.candN, ls.candP, ls.candD, ls.candT = side, 0, p, d, now
	}
	ls.candN++
	if ls.candN < c.r.Hold {
		return false
	}
	added := false
	// Where did the path cross the line's axis? It counts only near the
	// segment, not anywhere along the infinite line.
	t := ls.fromD / (ls.fromD - ls.candD)
	x := zone.Point{X: ls.from.X + t*(ls.candP.X-ls.from.X), Y: ls.from.Y + t*(ls.candP.Y-ls.from.Y)}
	if a := l.Along(x); a >= -c.r.Ends && a <= 1+c.r.Ends {
		dir := proto.DirOut
		if side > 0 {
			dir = proto.DirIn
		}
		s.lastDir = dir
		if !s.done[l.ID+dir] {
			s.done[l.ID+dir] = true
			s.crossed = append(s.crossed, proto.Crossing{Line: l.ID, Dir: dir, At: ls.candT})
			added = true
		}
	}
	ls.side, ls.from, ls.fromD, ls.cand, ls.candN = side, p, d, 0, 0
	return added
}

func (c *Counter) finish(t *track.Track) (Object, bool) {
	s := c.tracks[t.ID]
	if s == nil {
		return Object{}, false // never passed the filter
	}
	delete(c.tracks, t.ID)
	minDur := c.r.MinDuration
	if len(s.crossed) > 0 && c.r.CrossDuration > 0 {
		minDur = min(minDur, c.r.CrossDuration)
	}
	if t.Last.Sub(t.First) < minDur || t.Strong < c.r.MinStrong {
		return Object{}, false
	}
	if t.Group.IsVehicle() && t.Moved < c.r.VehicleMove {
		return Object{}, false // parked
	}
	rider := s.paired || (s.frames > 0 && float64(s.rider) >= c.r.RiderShare*float64(s.frames))
	var alone []proto.Crossing
	if rider {
		if alone = c.alone(s); len(alone) == 0 {
			return Object{}, false // counted as its motorbike or bicycle
		}
	}
	if s.cam && len(s.crossed) == 0 {
		return Object{}, false // its movement may be the camera's
	}
	o := Object{TrackID: t.ID, Group: t.Group, Class: t.Class(), First: t.First, Last: t.Last,
		Score: max(s.best, t.Score), Dir: proto.DirPass, Crossings: s.crossed}
	if s.lastDir != "" {
		o.Dir = s.lastDir
	}
	if len(s.crossed) == 0 && o.Dir != proto.DirPass {
		o.Dir = proto.DirPass // its only crossing was paired away
	}
	if rider {
		o.Crossings, o.Dir = alone, alone[len(alone)-1].Dir
	}
	if rider || (s.person && c.riding(s, t)) {
		o.Group, o.Class = track.GroupTwoWheeler, vision.Motorcycle
	}
	return o, true
}

// alone returns a rider's crossings that no two-wheeler crossing matches
// (same way, within Pair, aloneBox box sides apart): its bike was not
// counted there. The match is looser than Pair's, because a rider whose
// bike did cross but was not matched is counted twice.
func (c *Counter) alone(s *state) []proto.Crossing {
	if c.r.Pair < 0 {
		return nil
	}
	var out []proto.Crossing
	for _, x := range s.crossed {
		var me *hit
		for i := range s.hits {
			if h := &s.hits[i]; h.line == x.Line && h.at.Equal(x.At) {
				me = h
			}
		}
		if me == nil {
			continue
		}
		matched := false
		for _, b := range c.bikes[x.Line] {
			dt := b.at.Sub(me.at)
			if dt < 0 {
				dt = -dt
			}
			if b.dir == me.dir && dt <= c.r.Pair && math.Hypot(b.x-me.x, b.y-me.y) <= aloneBox*max(b.size, me.size) {
				matched = true
				break
			}
		}
		if !matched {
			out = append(out, x)
		}
	}
	return out
}

// riding reports whether a person track moved like a vehicle (RiderSpeed).
func (c *Counter) riding(s *state, t *track.Track) bool {
	if c.r.RiderSpeed < 0 || s.n == 0 || !s.seen {
		return false
	}
	dur := t.Last.Sub(s.firstT).Seconds()
	h := s.heights / float64(s.n)
	if dur <= 0 || h <= 0 {
		return false
	}
	d := math.Hypot(s.lastPx[0]-s.first[0], s.lastPx[1]-s.first[1])
	return d/h/dur >= c.r.RiderSpeed
}

func isTwoWheeler(c vision.Class) bool { return c == vision.Motorcycle || c == vision.Bicycle }

// onBike reports whether a person box stands on a two-wheeler: its
// bottom-centre (feet) is inside a bike's box grown by a tenth.
func onBike(p vision.Box, bikes []vision.Box) bool {
	x, y := (p.X1+p.X2)/2, p.Y2
	for _, b := range bikes {
		gw, gh := (b.X2-b.X1)*0.1, (b.Y2-b.Y1)*0.1
		if x >= b.X1-gw && x <= b.X2+gw && y >= b.Y1-gh && y <= b.Y2+gh {
			return true
		}
	}
	return false
}
