package face

import (
	"errors"
	"fmt"
	"math"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// AlignedSize is the side of the upright face both models read.
const AlignedSize = 112

// template is where the five marks go in the aligned face (ArcFace's).
var template = [5]Point{{38.2946, 51.6963}, {73.5318, 51.5014}, {56.0252, 71.7366}, {41.5493, 92.3655}, {70.7299, 92.2041}}

// Align cuts the face out upright, eyes and mouth at the template's places.
func Align(img *vision.RGB, f Face) (*vision.RGB, error) {
	a, b, tx, ty, ok := similarity(f.Marks, template)
	if !ok {
		return nil, errors.New("face: marks in one point")
	}
	// A big face is shrunk first, so the warp does not skip pixels.
	src, k := img, 1.0
	for math.Hypot(a, b)/k < 0.5 && src.W >= 4 && src.H >= 4 {
		src, k = halve(src), k/2
	}
	// Inverse of [a -b tx; b a ty].
	d := a*a + b*b
	out := vision.NewRGB(AlignedSize, AlignedSize)
	for y := 0; y < AlignedSize; y++ {
		for x := 0; x < AlignedSize; x++ {
			dx, dy := float64(x)-tx, float64(y)-ty
			sx, sy := (a*dx+b*dy)/d, (-b*dx+a*dy)/d
			sample(src, (sx+0.5)*k-0.5, (sy+0.5)*k-0.5, out.Pix[(y*AlignedSize+x)*3:])
		}
	}
	return out, nil
}

// sample reads img at (x, y) with bilinear filtering; outside is black.
func sample(img *vision.RGB, x, y float64, dst []byte) {
	x0, y0 := int(math.Floor(x)), int(math.Floor(y))
	fx, fy := x-float64(x0), y-float64(y0)
	for k := 0; k < 3; k++ {
		at := func(px, py int) float64 {
			if px < 0 || py < 0 || px >= img.W || py >= img.H {
				return 0
			}
			return float64(img.Pix[(py*img.W+px)*3+k])
		}
		v := (at(x0, y0)*(1-fx)+at(x0+1, y0)*fx)*(1-fy) + (at(x0, y0+1)*(1-fx)+at(x0+1, y0+1)*fx)*fy
		dst[k] = byte(v + 0.5)
	}
}

// similarity finds the rotation, scale and shift (least squares) that takes
// from to to: x' = a·x − b·y + tx, y' = b·x + a·y + ty.
func similarity(from, to [5]Point) (a, b, tx, ty float64, ok bool) {
	var fx, fy, gx, gy float64
	for i := range from {
		fx += float64(from[i].X) / 5
		fy += float64(from[i].Y) / 5
		gx += float64(to[i].X) / 5
		gy += float64(to[i].Y) / 5
	}
	var num, cross, den float64
	for i := range from {
		px, py := float64(from[i].X)-fx, float64(from[i].Y)-fy
		qx, qy := float64(to[i].X)-gx, float64(to[i].Y)-gy
		num += px*qx + py*qy
		cross += px*qy - py*qx
		den += px*px + py*py
	}
	if den < 1e-6 {
		return 0, 0, 0, 0, false
	}
	a, b = num/den, cross/den
	return a, b, gx - a*fx + b*fy, gy - b*fx - a*fy, a*a+b*b > 1e-12
}

// Vector is a face's embedding, length 1.
type Vector []float32

// Cos is the cosine similarity of two vectors.
func (v Vector) Cos(o Vector) float64 {
	if len(v) != len(o) {
		return -1
	}
	var s float64
	for i := range v {
		s += float64(v[i]) * float64(o[i])
	}
	return s
}

// Embedder turns an aligned face into a vector. Input [1,3,112,112] RGB,
// each value v as (v − Mean) / Std.
type Embedder struct {
	Model     Model
	Mean, Std float32

	in []float32
}

// Embed returns the vector of an aligned face.
func (e *Embedder) Embed(al *vision.RGB) (Vector, error) {
	if al.W != AlignedSize || al.H != AlignedSize {
		return nil, fmt.Errorf("face: aligned picture is %dx%d", al.W, al.H)
	}
	const n = AlignedSize * AlignedSize
	if e.in == nil {
		e.in = make([]float32, 3*n)
	}
	std := e.Std
	if std == 0 {
		std = 1
	}
	for i := 0; i < n; i++ {
		for k := 0; k < 3; k++ {
			e.in[k*n+i] = (float32(al.Pix[i*3+k]) - e.Mean) / std
		}
	}
	out, err := e.Model.Run([]int64{1, 3, AlignedSize, AlignedSize}, e.in)
	if err != nil {
		return nil, err
	}
	if len(out) != 1 {
		return nil, fmt.Errorf("face: embedding model has %d outputs", len(out))
	}
	for _, v := range out {
		return normalise(v)
	}
	return nil, nil
}

func normalise(v []float32) (Vector, error) {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	if s == 0 || math.IsNaN(s) || math.IsInf(s, 0) {
		return nil, errors.New("face: bad embedding")
	}
	r := make(Vector, len(v))
	for i, x := range v {
		r[i] = float32(float64(x) / math.Sqrt(s))
	}
	return r, nil
}
