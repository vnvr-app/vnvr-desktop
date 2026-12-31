package face

import (
	"math"
	"sort"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// ModelName goes with every stored vector (SFace): vectors of another model do not compare. Change it whenever the
// model file changes; people's pictures then have to be added again.
const ModelName = "sface-2021dec-int8bq"

// DefaultRule is the rule chosen by measurement on door cameras, for SFace vectors.
var DefaultRule = Rule{Sure: 0.50, Maybe: 0.42, Margin: 0.08, Faces: 3}

// Limits of a face worth comparing.
const (
	// MinEyes is the least distance between the eyes, in pixels.
	MinEyes = 10
	// MaxTurn: beyond it only a profile is seen.
	MaxTurn = 0.9
	// StrangerFaces is how many faces it takes to say, before they leave,
	// that somebody is not enrolled.
	StrangerFaces = 6
	// FastStrangerFaces is how many clear, front-facing non-matching faces
	// suffice to announce a stranger early while still in view.
	FastStrangerFaces = 3
)

// Seer finds and embeds the faces of one channel (tests fake it).
type Seer interface {
	// Look returns the best face inside box and its vector; ok is false
	// when there is no usable one.
	Look(img *vision.RGB, box vision.Box) (Look, bool, error)
}

// Look is one face seen, in the frame's pixels.
type Look struct {
	Face   Face
	Vector Vector
}

// Reader is the Seer with the models. One Reader serves one channel at a
// time (it keeps buffers).
type Reader struct {
	Det *Detector
	Emb *Embedder
}

// Look implements Seer. A standing person's face is in the upper part of
// their box, so only that is searched: the face stays large for the model.
func (r *Reader) Look(img *vision.RGB, box vision.Box) (Look, bool, error) {
	b := box.Expand(0.08)
	if box.H() > 1.3*box.W() {
		b.Y2 = b.Y1 + b.H()*0.55
	}
	c, x0, y0 := Cut(img, b)
	if c == nil {
		return Look{}, false, nil
	}
	fs, err := r.Det.Find(c)
	if err != nil {
		return Look{}, false, err
	}
	f, ok := Largest(fs)
	if !ok || f.EyeDist() < MinEyes || f.Turn() > MaxTurn {
		return Look{}, false, nil
	}
	al, err := Align(c, f)
	if err != nil {
		return Look{}, false, nil
	}
	v, err := r.Emb.Embed(al)
	if err != nil {
		return Look{}, false, err
	}
	f.Box = vision.Box{X1: f.Box.X1 + x0, Y1: f.Box.Y1 + y0, X2: f.Box.X2 + x0, Y2: f.Box.Y2 + y0}
	for i := range f.Marks {
		f.Marks[i].X += x0
		f.Marks[i].Y += y0
	}
	return Look{Face: f, Vector: v}, true, nil
}

// Largest returns the biggest face.
func Largest(fs []Face) (Face, bool) {
	var b Face
	for _, f := range fs {
		if f.Box.Area() > b.Box.Area() {
			b = f
		}
	}
	return b, len(fs) > 0
}

// Cut copies the part of img inside b, and says where it starts.
func Cut(img *vision.RGB, b vision.Box) (*vision.RGB, float32, float32) {
	x1, y1 := max(int(b.X1), 0), max(int(b.Y1), 0)
	x2, y2 := min(int(b.X2+0.5), img.W), min(int(b.Y2+0.5), img.H)
	if x2-x1 < 16 || y2-y1 < 16 {
		return nil, 0, 0
	}
	o := vision.NewRGB(x2-x1, y2-y1)
	for y := range o.H {
		copy(o.Pix[y*o.W*3:(y+1)*o.W*3], img.Pix[((y+y1)*img.W+x1)*3:])
	}
	return o, float32(x1), float32(y1)
}

// Portrait is the face with some room around it: what the user is shown,
// and what is kept of an enrolled picture (enough to find the face again).
func Portrait(img *vision.RGB, f Face) *vision.RGB {
	c, _, _ := Cut(img, f.Box.Expand(0.6))
	return c
}

// Pace bounds the work of a Collector; zero fields take the defaults.
type Pace struct {
	MinGap   time.Duration // between two looks at one person (180 ms)
	PerFrame int           // people looked at in one frame (2)
	MaxFaces int           // faces compared per person (12)
	MaxTries int           // looks per person, with or without a face (60)
	// MinHeight is the least height of a person's box worth a look (48).
	MinHeight float32
}

func (p Pace) withDefaults() Pace {
	if p.MinGap <= 0 {
		p.MinGap = 180 * time.Millisecond
	}
	if p.PerFrame <= 0 {
		p.PerFrame = 2
	}
	if p.MaxFaces <= 0 {
		p.MaxFaces = 12
	}
	if p.MaxTries <= 0 {
		p.MaxTries = 60
	}
	if p.MinHeight <= 0 {
		p.MinHeight = 48
	}
	return p
}

// Seen is the answer about one person walking past.
type Seen struct {
	TrackID uint64
	Answer
	At       time.Time   // the best face
	Portrait *vision.RGB // that face, unaltered
	Vector   Vector      // denoised L2 face centroid, when available
	// How well the person was seen, for telling the user why nobody was
	// recognised: looks, usable faces, and their mean eye distance and turn.
	Looks, Found int
	Eyes, Turn   float64
}

// Collector compares the people of a channel with the gallery. Not safe
// for concurrent use.
type Collector struct {
	see     Seer
	gallery *Gallery
	rule    Rule
	pace    Pace
	people  map[uint64]*passer
	// Looks and Found count looks and usable faces; Eyes and Turn add up
	// over the found ones (how good the camera's view is).
	Looks, Found int
	Eyes, Turn   float64
}

type passer struct {
	vote     Vote
	sum      []float64 // quality-weighted sum of coherent L2 face vectors
	centN    int       // count of vectors currently fused into sum
	last     time.Time
	tries    int
	done     bool    // announced: nothing more to learn
	early    bool    // told to be nobody known while in view
	eyes     float64 // sums over the faces found
	turn     float64
	clear    float64 // of face: how good a picture it is
	face     *vision.RGB
	faceAt   time.Time
	near     Match // the face most like somebody enrolled
	bestBy   map[string]float64
	at       map[string]time.Time
	portrait map[string]*vision.RGB
}

func faceWeight(f Face) float64 {
	det := max(float64(f.Score), 0.7)
	eyes := min(max(f.EyeDist()/24.0, 0.4), 1.5)
	turn := 1.0 - 0.6*min(f.Turn(), 0.9)
	return det * eyes * turn
}

func normVec(sum []float64) Vector {
	var sq float64
	for _, x := range sum {
		sq += x * x
	}
	if sq <= 0 {
		return nil
	}
	inv := 1.0 / math.Sqrt(sq)
	v := make(Vector, len(sum))
	for i, x := range sum {
		v[i] = float32(x * inv)
	}
	return v
}

// addCentroid fuses a coherent face vector into the track's running centroid.
// If the new vector diverges sharply (Cos < 0.45), treat it as a tracker
// ID-switch and reset the centroid to avoid mixing two identities.
func (p *passer) addCentroid(f Face, v Vector) (reset bool) {
	if len(v) == 0 {
		return false
	}
	if p.centN > 0 && len(p.sum) == len(v) {
		if c := normVec(p.sum); len(c) == len(v) && v.Cos(c) < 0.45 {
			clear(p.sum)
			p.centN = 0
			reset = true
		}
	}
	if len(p.sum) != len(v) {
		p.sum = make([]float64, len(v))
		p.centN = 0
	}
	w := faceWeight(f)
	for i, x := range v {
		p.sum[i] += w * float64(x)
	}
	p.centN++
	return reset
}

// [VERIFIED-GOLDEN] Smart Family vs Stranger Centroid & Anti-Tailgating
// decide evaluates per-frame votes and promotes a majority Maybe track to Sure
// when its quality-weighted centroid clears the gallery threshold cleanly and
// matches the full vote history (no ID-switch reset occurred).
func (c *Collector) decide(p *passer) Answer {
	a := p.vote.Decide(c.rule)
	if a.Level == Maybe && p.centN == len(p.vote.ms) && p.centN >= max(c.rule.Faces, 1) && 2*a.Faces > len(p.vote.ms) {
		if cm, ok := c.gallery.Best(normVec(p.sum)); ok && cm.ID == a.ID && cm.Score >= c.rule.Sure && cm.Score-max(cm.Next, 0) >= c.rule.Margin {
			a.Level = Sure
			a.Score = max(a.Score, cm.Score)
		}
	}
	return a
}

func (p *passer) clearStranger(rule Rule) bool {
	n := len(p.vote.ms)
	if n >= StrangerFaces {
		return true
	}
	return n >= FastStrangerFaces && p.eyes/float64(n) >= 14 && p.turn/float64(n) <= 0.55 && p.near.Score < rule.Maybe-0.04
}

// NewCollector compares with g by rule (zero: DefaultRule).
func NewCollector(s Seer, g *Gallery, rule Rule, p Pace) *Collector {
	if rule == (Rule{}) {
		rule = DefaultRule
	}
	return &Collector{see: s, gallery: g, rule: rule, pace: p.withDefaults(), people: map[uint64]*passer{}}
}

// Push looks at this frame's people and returns those just recognised for
// sure, each person walking past at most once, and with Level None, also at
// most once, those StrangerFaces faces of whom were like nobody enrolled.
func (c *Collector) Push(now time.Time, img *vision.RGB, alive []*track.Track) ([]Seen, error) {
	var cand []*track.Track
	for _, t := range alive {
		if t.Lost || t.Class() != vision.Person || t.Box.H() < c.pace.MinHeight {
			continue
		}
		p := c.people[t.ID]
		if p != nil && (p.done || len(p.vote.ms) >= c.pace.MaxFaces || p.tries >= c.pace.MaxTries || now.Sub(p.last) < c.pace.MinGap) {
			continue
		}
		cand = append(cand, t)
	}
	// Those looked at least go first, then the biggest: a crowd is shared.
	tries := func(t *track.Track) int {
		if p := c.people[t.ID]; p != nil {
			return p.tries
		}
		return 0
	}
	sort.SliceStable(cand, func(i, j int) bool {
		a, b := tries(cand[i]), tries(cand[j])
		return a < b || a == b && cand[i].Box.Area() > cand[j].Box.Area()
	})
	if len(cand) > c.pace.PerFrame {
		cand = cand[:c.pace.PerFrame]
	}
	var out []Seen
	for _, t := range cand {
		p := c.people[t.ID]
		if p == nil {
			p = &passer{bestBy: map[string]float64{}, at: map[string]time.Time{}, portrait: map[string]*vision.RGB{}}
			c.people[t.ID] = p
		}
		p.last = now
		p.tries++
		c.Looks++
		l, ok, err := c.see.Look(img, t.Box)
		if err != nil {
			return out, err
		}
		if !ok {
			continue
		}
		c.Found++
		c.Eyes += l.Face.EyeDist()
		c.Turn += l.Face.Turn()
		p.eyes += l.Face.EyeDist()
		p.turn += l.Face.Turn()
		m, _ := c.gallery.Best(l.Vector)
		p.vote.Add(m)
		if p.addCentroid(l.Face, l.Vector) {
			p.early = false
		}
		if m.Score > p.near.Score {
			p.near = m
		}
		// The clearest face, for End.
		if q := l.Face.EyeDist() * (1 - min(l.Face.Turn(), 0.9)); q > p.clear {
			p.clear, p.face, p.faceAt = q, Portrait(img, l.Face), now
		}
		if m.Score >= c.rule.Maybe && m.Score > p.bestBy[m.ID] {
			p.bestBy[m.ID], p.at[m.ID], p.portrait[m.ID] = m.Score, now, Portrait(img, l.Face)
		}
		if a := c.decide(p); a.Level == Sure {
			p.done = true
			out = append(out, p.seen(t.ID, a))
		} else if a.Level == None && !p.early && p.clearStranger(c.rule) {
			p.early = true
			out = append(out, p.passed(t.ID))
		}
	}
	return out, nil
}

func (p *passer) seen(id uint64, a Answer) Seen {
	s := p.passed(id)
	s.Answer = a
	if pic := p.portrait[a.ID]; pic != nil {
		s.At, s.Portrait = p.at[a.ID], pic
	}
	return s
}

// passed is somebody not recognised: None, with whom they were most like
// (Answer.ID and Score), if anybody.
func (p *passer) passed(id uint64) Seen {
	s := Seen{TrackID: id, Answer: Answer{ID: p.near.ID, Score: max(p.near.Score, 0)}, At: p.last, Looks: p.tries, Found: len(p.vote.ms)}
	if p.centN > 0 {
		s.Vector = normVec(p.sum)
	}
	if n := float64(s.Found); n > 0 {
		s.Eyes, s.Turn, s.At, s.Portrait = p.eyes/n, p.turn/n, p.faceAt, p.face
	}
	return s
}

// End forgets a person who left. It returns Maybe when they looked like
// somebody without being sure enough (two faces, or one very alike), else None with how well they were seen; ok is false for those
// already announced or hardly looked at.
func (c *Collector) End(id uint64) (Seen, bool) {
	p := c.people[id]
	delete(c.people, id)
	if p == nil || p.done {
		return Seen{}, false
	}
	a := c.decide(p)
	// One face may be a glitch, unless it is as alike as a sure one.
	if n := p.near; a.Level == Maybe && (a.Faces >= 2 || n.ID == a.ID && n.Score >= c.rule.Sure && n.Score-max(n.Next, 0) >= c.rule.Margin) {
		return p.seen(id, a), true
	}
	return p.passed(id), p.tries >= 3
}
