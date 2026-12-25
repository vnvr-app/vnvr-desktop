package pipeline

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/count"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// PlateMaxSide is the long side of decoded frames on a channel that reads
// plates: a motorbike plate needs ~90 px, which a
// 640 px frame never has. Event pictures are still scaled to MaxSide.
const PlateMaxSide = 1920

// plateRun reads the plates of one channel. A nil *plateRun does nothing,
// so channels without plates pay one nil check per frame.
type plateRun struct {
	c     *plate.Collector
	debug func(PlateDebug)
	looks int
	took  time.Duration
	off   bool
}

// PlateDebug is one finished track's plate for test tools (vnvr-ai -file
// -plates-out): every crop and read, not only the voted one.
type PlateDebug struct {
	TrackID uint64
	Class   vision.Class
	Result  plate.TrackResult
}

func (e *Engine) newPlates(on bool) *plateRun {
	if !on || e.Plates == nil {
		return nil
	}
	c := e.Plates()
	if c == nil {
		return nil
	}
	return &plateRun{c: c, debug: e.PlateDebug}
}

// push looks for plates in this frame. A model error turns plates off for
// the rest of the run rather than ending the channel.
func (p *plateRun) push(now time.Time, img *vision.RGB, alive []*track.Track) {
	if p == nil || p.off {
		return
	}
	before := p.c.Tried
	t0 := time.Now()
	if err := p.c.Push(now, img, alive); err != nil {
		p.off = true
	}
	if n := p.c.Tried - before; n > 0 {
		p.looks += n
		p.took += time.Since(t0)
	}
}

// fill adds the track's plate to its object message.
func (p *plateRun) fill(m proto.Message, o count.Object) proto.Message {
	if p == nil {
		return m
	}
	r, ok := p.c.Take(o.TrackID)
	if !ok {
		return m
	}
	if p.debug != nil {
		p.debug(PlateDebug{TrackID: o.TrackID, Class: o.Class, Result: r})
	}
	m.Plate, m.PlateConfidence, m.PlateScore, m.PlateLooks = r.Text, r.Confidence, r.Score, r.Tried
	m.PlateColor = string(r.Color)
	for _, a := range r.Alts {
		m.PlateAlts = append(m.PlateAlts, proto.PlateAlt{Text: a.Text, Score: a.Score})
	}
	if r.Plate != nil {
		// The plate as it was: no resizing beyond the camera's pixels.
		if b, err := r.Plate.Crop.JPEG(90, 0); err == nil {
			m.PlateJPEG = b
		}
	}
	if r.Vehicle != nil && len(m.JPEG) == 0 {
		if b, err := r.Vehicle.JPEG(80, 320); err == nil {
			m.JPEG = b
		}
	}
	return m
}

func (p *plateRun) drop(gone []*track.Track) {
	if p != nil {
		p.c.Drop(gone)
	}
}

// stats adds the plate looks to a stats message and starts a new period.
func (p *plateRun) stats(m *proto.Message) {
	if p == nil || p.looks == 0 {
		return
	}
	m.PlateLooks = p.looks
	m.PlateMs = float64(p.took.Microseconds()) / 1000 / float64(p.looks)
	p.looks, p.took = 0, 0
}
