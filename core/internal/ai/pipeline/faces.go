package pipeline

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/body"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// faceRun recognises the enrolled people of one channel. A nil *faceRun
// does nothing, so other channels pay one nil check per frame.
type faceRun struct {
	c            *face.Collector
	b            *body.Observer
	emit         func(proto.Message)
	looks, found int
	eyes, turn   float64
	took         time.Duration
	off          bool
}

func (e *Engine) newFaces(people []proto.Person, emit func(proto.Message)) *faceRun {
	if (len(people) == 0 && !e.DiscoverPeople) || e.Faces == nil {
		return nil
	}
	c := e.Faces(people)
	if c == nil {
		return nil
	}
	var b *body.Observer
	if e.Bodies != nil {
		b = e.Bodies()
	}
	if b == nil {
		b = body.NewObserver(nil)
	}
	return &faceRun{c: c, b: b, emit: emit}
}

// push compares this frame's people. A model error turns recognition off
// for the rest of the run rather than ending the channel.
func (r *faceRun) push(now time.Time, img *vision.RGB, alive []*track.Track) {
	if r == nil || r.off {
		return
	}
	r.b.Push(now, img, alive)
	before := r.c.Looks
	t0 := time.Now()
	seen, err := r.c.Push(now, img, alive)
	if r.c.Looks > before {
		r.took += time.Since(t0)
	}
	for _, s := range seen {
		m := personMessage(s)
		if bs, ok := r.b.Peek(s.TrackID); ok {
			fillBody(&m, bs)
		}
		if s.Level == face.None { // still in view
			m.Type = proto.TypeStranger
		}
		r.emit(m)
	}
	if err != nil {
		r.off = true
	}
}

func (r *faceRun) drop(gone []*track.Track) {
	if r == nil {
		return
	}
	for _, t := range gone {
		bs, bok := r.b.End(t.ID)
		if s, ok := r.c.End(t.ID); ok {
			m := personMessage(s)
			if bok {
				fillBody(&m, bs)
			}
			r.emit(m)
		}
	}
}

func fillBody(m *proto.Message, bs body.Summary) {
	m.BodyVector = bs.Vector
	m.BodyHeight = bs.NormHeight
	m.BodyGray = bs.Gray
	if bs.Upper != "" {
		m.Color = bs.Upper
	}
	if bs.Lower != "" {
		m.Color2 = bs.Lower
	}
}

func personMessage(s face.Seen) proto.Message {
	m := proto.Message{Type: proto.TypePerson, Key: s.TrackID, Person: s.ID, Confidence: s.Level.String(), Score: float32(s.Score), At: s.At, FaceVector: s.Vector}
	if s.Level == face.None {
		m.Type, m.Confidence = proto.TypePasser, ""
		m.FaceLooks, m.FaceFound, m.FaceEyes, m.FaceTurn = s.Looks, s.Found, s.Eyes, s.Turn
	}
	if s.Portrait != nil {
		if b, err := s.Portrait.JPEG(88, 320); err == nil {
			m.JPEG = b
		}
	}
	return m
}

// stats adds the looks since the last stats message.
func (r *faceRun) stats(m *proto.Message) {
	if r == nil {
		return
	}
	c := r.c
	if n := c.Looks - r.looks; n > 0 {
		m.FaceLooks, m.FaceMs = n, float64(r.took.Microseconds())/1000/float64(n)
	}
	if n := c.Found - r.found; n > 0 {
		m.FaceFound, m.FaceEyes, m.FaceTurn = n, (c.Eyes-r.eyes)/float64(n), (c.Turn-r.turn)/float64(n)
	}
	r.looks, r.found, r.eyes, r.turn, r.took = c.Looks, c.Found, c.Eyes, c.Turn, 0
}
