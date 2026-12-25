// Package face recognises enrolled people ("Người thân"): it finds faces inside a person's box, turns
// each into a vector, and compares it with the gallery of enrolled people.
// It only ever names somebody who was enrolled; any other face is "no match"
// and nothing about it is kept.
package face

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Model runs one ONNX model with one float32 input and returns its outputs by name.
type Model interface {
	Run(shape []int64, in []float32) (map[string][]float32, error)
}

// Point is a pixel position.
type Point struct{ X, Y float32 }

// Face is a face found in an image, in that image's pixels.
type Face struct {
	Box   vision.Box
	Score float32
	// Marks: right eye, left eye, nose tip, right and left mouth corner
	// (the person's own right, so the right eye is on the left of the image).
	Marks [5]Point
}

// EyeDist is the distance between the eyes in pixels.
func (f Face) EyeDist() float64 {
	return math.Hypot(float64(f.Marks[1].X-f.Marks[0].X), float64(f.Marks[1].Y-f.Marks[0].Y))
}

// Turn says how far the head is turned: 0 looking at the camera, about 1
// when the nose is over an eye (profile).
func (f Face) Turn() float64 {
	e := f.EyeDist()
	if e == 0 {
		return 1
	}
	mx, my := float64(f.Marks[0].X+f.Marks[1].X)/2, float64(f.Marks[0].Y+f.Marks[1].Y)/2
	ux, uy := float64(f.Marks[1].X-f.Marks[0].X)/e, float64(f.Marks[1].Y-f.Marks[0].Y)/e
	return math.Abs((float64(f.Marks[2].X)-mx)*ux+(float64(f.Marks[2].Y)-my)*uy) / (e / 2)
}

// Detector is YuNet (MIT, OpenCV Zoo, face_detection_yunet_2023mar.onnx):
// input [1,3,640,640] BGR in 0..255, letterboxed top-left on black.
type Detector struct {
	Model Model
	// MinScore is the least detector score (0.7).
	MinScore float32
	// MaxUpscale limits how much a small crop is enlarged (2).
	MaxUpscale float64

	in []float32
}

const detSize = 640

// Find returns the faces in img, best score first.
func (d *Detector) Find(img *vision.RGB) ([]Face, error) {
	if d.Model == nil {
		return nil, errors.New("face: no detector")
	}
	if img == nil || img.W < 8 || img.H < 8 {
		return nil, nil
	}
	up := d.MaxUpscale
	if up <= 0 {
		up = 2
	}
	scale := min(float64(detSize)/float64(max(img.W, img.H)), up)
	w, h := max(1, int(float64(img.W)*scale)), max(1, int(float64(img.H)*scale))
	small := Shrink(img, w, h)
	const n = detSize * detSize
	if d.in == nil {
		d.in = make([]float32, 3*n)
	}
	clear(d.in)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i, o := (y*w+x)*3, y*detSize+x
			d.in[o], d.in[n+o], d.in[2*n+o] = float32(small.Pix[i+2]), float32(small.Pix[i+1]), float32(small.Pix[i])
		}
	}
	out, err := d.Model.Run([]int64{1, 3, detSize, detSize}, d.in)
	if err != nil {
		return nil, err
	}
	minScore := d.MinScore
	if minScore <= 0 {
		minScore = 0.7
	}
	fs, err := decode(out, minScore)
	if err != nil {
		return nil, err
	}
	sx, sy := float32(img.W)/float32(w), float32(img.H)/float32(h)
	for i := range fs {
		f := &fs[i]
		f.Box = vision.Box{X1: f.Box.X1 * sx, Y1: f.Box.Y1 * sy, X2: f.Box.X2 * sx, Y2: f.Box.Y2 * sy}
		for k := range f.Marks {
			f.Marks[k].X *= sx
			f.Marks[k].Y *= sy
		}
	}
	return fs, nil
}

func decode(out map[string][]float32, minScore float32) ([]Face, error) {
	var fs []Face
	for _, s := range []int{8, 16, 32} {
		n := detSize / s
		cls, obj := out[fmt.Sprintf("cls_%d", s)], out[fmt.Sprintf("obj_%d", s)]
		box, kps := out[fmt.Sprintf("bbox_%d", s)], out[fmt.Sprintf("kps_%d", s)]
		if len(cls) != n*n || len(obj) != n*n || len(box) != 4*n*n || len(kps) != 10*n*n {
			return nil, fmt.Errorf("face detector: unexpected output at stride %d", s)
		}
		st := float32(s)
		for i := 0; i < n*n; i++ {
			score := float32(math.Sqrt(float64(clamp01(cls[i]) * clamp01(obj[i]))))
			if score < minScore {
				continue
			}
			c, r := float32(i%n), float32(i/n)
			cx, cy := (c+box[4*i])*st, (r+box[4*i+1])*st
			w := float32(math.Exp(float64(box[4*i+2]))) * st
			h := float32(math.Exp(float64(box[4*i+3]))) * st
			f := Face{Score: score, Box: vision.Box{X1: cx - w/2, Y1: cy - h/2, X2: cx + w/2, Y2: cy + h/2}}
			for k := range f.Marks {
				f.Marks[k] = Point{(c + kps[10*i+2*k]) * st, (r + kps[10*i+2*k+1]) * st}
			}
			fs = append(fs, f)
		}
	}
	sort.SliceStable(fs, func(i, j int) bool { return fs[i].Score > fs[j].Score })
	var keep []Face
next:
	for _, f := range fs {
		for _, k := range keep {
			if vision.IoU(f.Box, k.Box) > 0.3 {
				continue next
			}
		}
		keep = append(keep, f)
	}
	return keep, nil
}

func clamp01(v float32) float32 { return min(1, max(0, v)) }

// Shrink resizes img. Large reductions go through halvings, so detail is
// averaged instead of skipped.
func Shrink(img *vision.RGB, w, h int) *vision.RGB {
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
	for y := 0; y < o.H; y++ {
		for x := 0; x < o.W; x++ {
			a, b := (2*y*m.W+2*x)*3, ((2*y+1)*m.W+2*x)*3
			for k := 0; k < 3; k++ {
				o.Pix[(y*o.W+x)*3+k] = byte((int(m.Pix[a+k]) + int(m.Pix[a+3+k]) + int(m.Pix[b+k]) + int(m.Pix[b+3+k]) + 2) / 4)
			}
		}
	}
	return o
}
