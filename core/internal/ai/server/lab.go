package server

import (
	"math"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// The AI video lab: with Hello.Lab the sidecar also
// sends every analysed frame's tracks and a few crops of each object, so the
// desktop can draw what the AI saw over the video. Everything runs in the
// engine's goroutine (Debug and emit), so no lock is needed.

const (
	// labPicEvery is how often the "last" crop of a track is refreshed.
	labPicEvery = time.Second
	// labForget drops the crops of a track not seen for this long that
	// never became an object (parked vehicles, riders).
	labForget = 30 * time.Second
	// labPicMin is the smallest crop side, in pixels.
	labPicMin = 32
)

type labPics struct {
	first, best, last []byte
	bestQ             float64
	lastAt, seen      time.Time
}

type labRecorder struct {
	emit func(proto.Message)
	pics map[uint64]*labPics
}

func newLabRecorder(emit func(proto.Message)) *labRecorder {
	return &labRecorder{emit: emit, pics: map[uint64]*labPics{}}
}

// frame is the engine's Debug hook.
func (l *labRecorder) frame(f pipeline.DebugFrame) {
	fr := &proto.Frame{T: f.T, W: f.W, H: f.H, Tracks: make([]proto.FrameTrack, 0, len(f.Tracks)), CameraMoved: f.CameraMoved}
	w, h := float32(max(f.W, 1)), float32(max(f.H, 1))
	for _, t := range f.Tracks {
		fr.Tracks = append(fr.Tracks, proto.FrameTrack{ID: t.ID, Class: t.Class, Score: round3(t.Score), Lost: t.Lost,
			Box: [4]float32{round4(t.Box[0] / w), round4(t.Box[1] / h), round4(t.Box[2] / w), round4(t.Box[3] / h)}})
		if !t.Lost && f.Image != nil {
			l.picture(f.T, f.Image, t)
		}
	}
	for id, p := range l.pics {
		if f.T.Sub(p.seen) > labForget {
			delete(l.pics, id)
		}
	}
	l.emit(proto.Message{Type: proto.TypeFrame, Frame: fr})
}

// picture keeps the first crop of a track, its best (score and size) and a
// recent one. A crop is encoded only when it is kept.
func (l *labRecorder) picture(now time.Time, img *vision.RGB, t pipeline.DebugTrack) {
	area := float64(max(t.Box[2]-t.Box[0], 0) * max(t.Box[3]-t.Box[1], 0))
	q := float64(t.Score) * math.Sqrt(area)
	p := l.pics[t.ID]
	if p == nil {
		p = &labPics{}
		l.pics[t.ID] = p
	}
	p.seen = now
	switch {
	case p.first == nil:
		b := cropJPEG(img, t.Box)
		p.first, p.best, p.last, p.bestQ, p.lastAt = b, b, b, q, now
	case q > p.bestQ*1.1:
		p.best, p.bestQ = cropJPEG(img, t.Box), q
		p.last, p.lastAt = p.best, now
	case now.Sub(p.lastAt) >= labPicEvery:
		p.last, p.lastAt = cropJPEG(img, t.Box), now
	}
}

// wrap returns emit with the crops attached to each object line.
func (l *labRecorder) wrap(emit func(proto.Message)) func(proto.Message) {
	return func(m proto.Message) {
		if m.Type == proto.TypeObject {
			if p := l.pics[m.Key]; p != nil {
				m.JPEGs = distinct(p.first, p.best, p.last)
				delete(l.pics, m.Key)
			}
		}
		emit(m)
	}
}

func distinct(bs ...[]byte) [][]byte {
	var out [][]byte
	for _, b := range bs {
		if len(b) == 0 {
			continue
		}
		dup := false
		for _, o := range out {
			dup = dup || &o[0] == &b[0]
		}
		if !dup {
			out = append(out, b)
		}
	}
	return out
}

// cropJPEG cuts the box (pixels) out of img with a 15% margin, unaltered.
func cropJPEG(img *vision.RGB, box [4]float32) []byte {
	c := crop(img, box)
	if c == nil {
		return nil
	}
	b, err := c.JPEG(85, 0)
	if err != nil {
		return nil
	}
	return b
}

func crop(img *vision.RGB, box [4]float32) *vision.RGB {
	bw, bh := float64(box[2]-box[0]), float64(box[3]-box[1])
	if bw <= 0 || bh <= 0 {
		return nil
	}
	mx, my := math.Max(bw*0.15, labPicMin/2), math.Max(bh*0.15, labPicMin/2)
	x0 := clampInt(int(float64(box[0])-mx), 0, img.W)
	y0 := clampInt(int(float64(box[1])-my), 0, img.H)
	x1 := clampInt(int(math.Ceil(float64(box[2])+mx)), 0, img.W)
	y1 := clampInt(int(math.Ceil(float64(box[3])+my)), 0, img.H)
	if x1-x0 < 2 || y1-y0 < 2 {
		return nil
	}
	out := vision.NewRGB(x1-x0, y1-y0)
	for y := y0; y < y1; y++ {
		copy(out.Pix[(y-y0)*out.W*3:(y-y0+1)*out.W*3], img.Pix[(y*img.W+x0)*3:(y*img.W+x1)*3])
	}
	return out
}

func clampInt(v, lo, hi int) int { return min(max(v, lo), hi) }

func round4(v float32) float32 { return float32(math.Round(float64(v)*1e4) / 1e4) }
func round3(v float32) float32 { return float32(math.Round(float64(v)*1e3) / 1e3) }
