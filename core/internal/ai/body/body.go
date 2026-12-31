// Package body computes same-day appearance and body-build descriptors for
// standing person tracks. When the optional OpenCV Zoo Youtu ReID ONNX model
// (person_reid_youtu_2021nov_int8bq.onnx, Apache-2.0) is loaded, it produces
// 768-D L2-normalized embeddings; otherwise it falls back to a 48-D
// tint-compensated spatial CIELAB + aspect-ratio descriptor.
package body

import (
	"errors"
	"math"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

const (
	Width     = 128
	Height    = 256
	ModelFile = "person_reid_youtu_2021nov_int8bq.onnx"

	maxSamples = 3
	minGap     = 450 * time.Millisecond
)

// Runner executes the Youtu ReID ONNX session on [1,3,256,128] NCHW RGB input.
type Runner interface {
	Run(shape []int64, in []float32) ([]float32, error)
}

// Embedder turns a standing person crop into an L2-normalized body vector.
type Embedder struct {
	Model Runner
	in    []float32
}

var (
	imgMean = [3]float32{0.485, 0.456, 0.406}
	imgStd  = [3]float32{0.229, 0.224, 0.225}
)

// Embed computes a neural 768-D Re-ID vector when Model is set, otherwise a
// 48-D tint-compensated spatial CIELAB + silhouette fallback vector.
func (e *Embedder) Embed(crop *vision.RGB, tint color.Tint) ([]float32, error) {
	if crop == nil || crop.W < 8 || crop.H < 16 {
		return nil, errors.New("body: crop too small")
	}
	if e != nil && e.Model != nil {
		rs := shrink(crop, Width, Height)
		const n = Width * Height
		if e.in == nil {
			e.in = make([]float32, 3*n)
		}
		for i := range n {
			p := i * 3
			e.in[i] = (float32(rs.Pix[p])/255.0 - imgMean[0]) / imgStd[0]
			e.in[n+i] = (float32(rs.Pix[p+1])/255.0 - imgMean[1]) / imgStd[1]
			e.in[2*n+i] = (float32(rs.Pix[p+2])/255.0 - imgMean[2]) / imgStd[2]
		}
		out, err := e.Model.Run([]int64{1, 3, Height, Width}, e.in)
		if err != nil {
			return nil, err
		}
		return Normalize(out), nil
	}
	return FallbackVector(crop, tint), nil
}

// FallbackVector builds a 48-D L2-normalized descriptor across 4 vertical body
// bands (head/shoulders, torso, thighs/hips, lower legs), 12 features each:
// mean L/100, tint-corrected A/60, B/60, std L/50, 7 soft hue/neutral bins,
// and crop aspect ratio W/H.
func FallbackVector(crop *vision.RGB, tint color.Tint) []float32 {
	if crop == nil || crop.W < 4 || crop.H < 8 {
		return nil
	}
	bands := [4][2]float32{{0.00, 0.18}, {0.18, 0.52}, {0.52, 0.85}, {0.85, 1.00}}
	x0, x1 := int(float32(crop.W)*0.20), max(int(float32(crop.W)*0.80+0.5), int(float32(crop.W)*0.20)+1)
	x1 = min(x1, crop.W)
	aspect := float32(crop.W) / float32(max(crop.H, 1))
	out := make([]float32, 48)
	for bi, br := range bands {
		y0 := int(float32(crop.H) * br[0])
		y1 := min(crop.H, max(int(float32(crop.H)*br[1]+0.5), y0+1))
		var sumL, sumA, sumB, sumL2 float64
		var bins [7]float64
		var cnt float64
		stepX := max(1, (x1-x0)/16)
		stepY := max(1, (y1-y0)/16)
		for y := y0; y < y1; y += stepY {
			for x := x0; x < x1; x += stepX {
				i := (y*crop.W + x) * 3
				lab := color.ToLab(crop.Pix[i], crop.Pix[i+1], crop.Pix[i+2])
				a, b := float64(lab.A-tint.A), float64(lab.B-tint.B)
				l := float64(lab.L)
				sumL += l
				sumA += a
				sumB += b
				sumL2 += l * l
				ch := math.Hypot(a, b)
				if ch < 12 {
					bins[0]++ // neutral/achromatic
				} else {
					hue := math.Atan2(b, a) * 180 / math.Pi
					if hue < 0 {
						hue += 360
					}
					idx := 1 + int(hue/60.0)%6
					bins[idx]++
				}
				cnt++
			}
		}
		if cnt == 0 {
			continue
		}
		meanL := sumL / cnt
		stdL := math.Sqrt(max(0, sumL2/cnt-meanL*meanL))
		off := bi * 12
		out[off+0] = float32(meanL / 100.0)
		out[off+1] = float32((sumA / cnt) / 60.0)
		out[off+2] = float32((sumB / cnt) / 60.0)
		out[off+3] = float32(stdL / 50.0)
		for k := range 7 {
			out[off+4+k] = float32(bins[k] / cnt)
		}
		out[off+11] = aspect
	}
	return Normalize(out)
}

// Normalize returns an L2-normalized copy of v, or nil when degenerate.
func Normalize(v []float32) []float32 {
	var sq float64
	for _, x := range v {
		sq += float64(x) * float64(x)
	}
	if sq <= 0 {
		return nil
	}
	inv := float32(1.0 / math.Sqrt(sq))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

// Cos returns cosine similarity between two unit vectors, or -1 on mismatch.
func Cos(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return -1
	}
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func shrink(img *vision.RGB, w, h int) *vision.RGB {
	for img.W >= 2*w && img.H >= 2*h && img.W >= 2 && img.H >= 2 {
		img = halve(img)
	}
	if img.W == w && img.H == h {
		return img
	}
	return img.Resize(w, h)
}

func halve(m *vision.RGB) *vision.RGB {
	o := vision.NewRGB(m.W/2, m.H/2)
	for y := range o.H {
		for x := range o.W {
			a, b := (2*y*m.W+2*x)*3, ((2*y+1)*m.W+2*x)*3
			for k := range 3 {
				o.Pix[(y*o.W+x)*3+k] = byte((int(m.Pix[a+k]) + int(m.Pix[a+3+k]) + int(m.Pix[b+k]) + int(m.Pix[b+3+k]) + 2) / 4)
			}
		}
	}
	return o
}

func cut(img *vision.RGB, b vision.Box) *vision.RGB {
	x1, y1 := max(int(b.X1), 0), max(int(b.Y1), 0)
	x2, y2 := min(int(b.X2+0.5), img.W), min(int(b.Y2+0.5), img.H)
	if x2-x1 < 16 || y2-y1 < 32 {
		return nil
	}
	o := vision.NewRGB(x2-x1, y2-y1)
	for y := range o.H {
		copy(o.Pix[y*o.W*3:(y+1)*o.W*3], img.Pix[((y+y1)*img.W+x1)*3:])
	}
	return o
}

// Summary aggregates body observations for one person track.
type Summary struct {
	Vector     []float32
	Upper      string
	Lower      string
	NormHeight float32
	Gray       bool
}

type bodyTrack struct {
	sum     []float64
	n       int
	last    time.Time
	heightS float64
	upper   map[string]int
	lower   map[string]int
	gray    bool
}

// Observer tracks same-day body descriptors for active person tracks.
// Not safe for concurrent use.
type Observer struct {
	emb    *Embedder
	tracks map[uint64]*bodyTrack
}

// NewObserver returns an Observer backed by emb (nil uses FallbackVector).
func NewObserver(emb *Embedder) *Observer {
	return &Observer{emb: emb, tracks: map[uint64]*bodyTrack{}}
}

// Push samples standing, unclipped person boxes at most maxSamples times per track.
func (o *Observer) Push(now time.Time, img *vision.RGB, alive []*track.Track) {
	if o == nil || img == nil {
		return
	}
	var tintDone bool
	var tint color.Tint
	var gray bool
	for _, t := range alive {
		if t.Lost || t.Class() != vision.Person {
			continue
		}
		if t.Box.H() < 72 || t.Box.H() < 1.3*t.Box.W() || t.Box.Y1 < 2 || int(t.Box.Y2+0.5) > img.H-2 {
			continue
		}
		bt := o.tracks[t.ID]
		if bt != nil && (bt.n >= maxSamples || now.Sub(bt.last) < minGap) {
			continue
		}
		if !tintDone {
			tint, gray = color.FrameTint(img)
			tintDone = true
		}
		crop := cut(img, t.Box)
		if crop == nil {
			continue
		}
		vec, err := o.emb.Embed(crop, tint)
		if err != nil || len(vec) == 0 {
			continue
		}
		if bt == nil {
			bt = &bodyTrack{sum: make([]float64, len(vec)), upper: map[string]int{}, lower: map[string]int{}}
			o.tracks[t.ID] = bt
		} else if len(bt.sum) != len(vec) {
			continue
		}
		for i, x := range vec {
			bt.sum[i] += float64(x)
		}
		bt.n++
		bt.last = now
		bt.gray = gray
		footY := float32(t.Box.Y2) / float32(max(img.H, 1))
		rawH := float32(t.Box.H()) / float32(max(img.H, 1))
		bt.heightS += float64(rawH / max(footY, 0.35))
		if !gray {
			if u := color.Analyse(img, t.Box, color.UpperBody, false); u.Name != color.Unknown {
				bt.upper[string(u.Name)]++
			}
			if l := color.Analyse(img, t.Box, color.LowerBody, false); l.Name != color.Unknown {
				bt.lower[string(l.Name)]++
			}
		}
	}
}

func (bt *bodyTrack) summary() Summary {
	s := Summary{Gray: bt.gray}
	if bt.n > 0 {
		raw := make([]float32, len(bt.sum))
		for i, x := range bt.sum {
			raw[i] = float32(x)
		}
		s.Vector = Normalize(raw)
		s.NormHeight = float32(bt.heightS / float64(bt.n))
	}
	s.Upper = topKey(bt.upper)
	s.Lower = topKey(bt.lower)
	return s
}

func topKey(m map[string]int) string {
	var best string
	var n int
	for k, v := range m {
		if v > n || (v == n && k < best) {
			best, n = k, v
		}
	}
	return best
}

// Peek returns the current body summary for track id without removing it.
func (o *Observer) Peek(id uint64) (Summary, bool) {
	if o == nil {
		return Summary{}, false
	}
	bt := o.tracks[id]
	if bt == nil || bt.n == 0 {
		return Summary{}, false
	}
	return bt.summary(), true
}

// End removes track id and returns its final body summary.
func (o *Observer) End(id uint64) (Summary, bool) {
	if o == nil {
		return Summary{}, false
	}
	bt := o.tracks[id]
	delete(o.tracks, id)
	if bt == nil || bt.n == 0 {
		return Summary{}, false
	}
	return bt.summary(), true
}
