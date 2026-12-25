package plate

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Model runs one ONNX model with one input: float32 data, or uint8 when u8
// is set. It returns every output with its shape.
type Model interface {
	Run(shape []int64, f32 []float32, u8 []byte) ([][]int64, [][]float32, error)
}

// Alphabet of the OCR model (fast-plate-ocr global models); '_' pads.
const Alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ_"

// Reader finds and reads the plate in a vehicle. One Reader serves
// one channel at a time (it keeps buffers).
type Reader struct {
	// Det is the plate detector: a one-class YOLOX model (vnvr-models,
	// Apache-2.0) read like yolox_nano.onnx: [1,3,S,S] BGR in 0..255,
	// letterboxed top-left on grey 114; raw grid output [1,N,6].
	Det     Model
	DetSize int
	// OCR reads a plate: [1,64,128,3] RGB uint8; output [1,10,37]
	// probabilities per slot (fast-plate-ocr).
	OCR Model
	// MinScore is the least detector score (0.4).
	MinScore float32
	// SplitRows reads a two-row plate one row at a time and joins the
	// rows; otherwise the whole plate goes to the OCR at once (chosen by benchmark).
	SplitRows bool
	// Contrast stretches each crop's levels before the OCR.
	Contrast bool

	ocr   []byte
	yolox *vision.YOLOX
}

// Plate is a plate found in a frame.
type Plate struct {
	Box    vision.Box  // in the frame
	Score  float32     // detector
	Crop   *vision.RGB // the plate with a small margin
	TwoRow bool
	Read   Read
}

// TwoRowAspect: a plate narrower than this (width / height) has two rows.
// One-row plates are ~4.3:1 (520×110 mm), two-row ones ~1.4:1.
const TwoRowAspect = 2.2

// Find looks for the plate inside vehicle (a box in img) and reads it. A
// plate at one of the skip boxes of img is passed over. It returns nil when
// there is none.
func (r *Reader) Find(img *vision.RGB, vehicle vision.Box, skip []vision.Box) (*Plate, error) {
	if r.Det == nil || r.OCR == nil {
		return nil, errors.New("plate: no model")
	}
	car := Crop(img, vehicle)
	if car == nil {
		return nil, nil
	}
	// Crop cuts at the frame's edge and at whole pixels.
	ox, oy := max(float32(math.Floor(float64(vehicle.X1))), 0), max(float32(math.Floor(float64(vehicle.Y1))), 0)
	box, score, err := r.detect(car, func(b vision.Box) bool {
		b = vision.Box{X1: b.X1 + ox, Y1: b.Y1 + oy, X2: b.X2 + ox, Y2: b.Y2 + oy}
		return slices.ContainsFunc(skip, func(s vision.Box) bool { return samePlace(b, s) })
	})
	if err != nil || score < max(r.MinScore, 0.01) {
		return nil, err
	}
	// Back to frame coordinates, with a margin: the detector's box is
	// tight and the OCR was trained on looser crops.
	mw, mh := (box.X2-box.X1)*0.06, (box.Y2-box.Y1)*0.10
	fb := vision.Box{X1: ox + box.X1 - mw, Y1: oy + box.Y1 - mh,
		X2: ox + box.X2 + mw, Y2: oy + box.Y2 + mh}
	pc := Crop(img, fb)
	if pc == nil || pc.W < 12 || pc.H < 8 {
		return nil, nil
	}
	p := &Plate{Box: fb, Score: score, Crop: pc, TwoRow: float64(pc.W)/float64(pc.H) < TwoRowAspect}
	p.Read, err = r.ReadPlate(pc, p.TwoRow)
	if err != nil {
		return nil, err
	}
	return p, nil
}

// ReadPlate runs the OCR on a plate crop (splitting a two-row plate when
// SplitRows is set).
func (r *Reader) ReadPlate(pc *vision.RGB, twoRow bool) (Read, error) {
	if !twoRow || !r.SplitRows {
		return r.ocrOne(pc)
	}
	// Rows overlap a little: a cut through a character hurts more than a
	// sliver of the other row.
	top := Crop(pc, vision.Box{X2: float32(pc.W), Y2: float32(pc.H) * 0.55})
	bot := Crop(pc, vision.Box{Y1: float32(pc.H) * 0.45, X2: float32(pc.W), Y2: float32(pc.H)})
	a, err := r.ocrOne(top)
	if err != nil {
		return Read{}, err
	}
	b, err := r.ocrOne(bot)
	if err != nil {
		return Read{}, err
	}
	return Read{Text: a.Text + b.Text, Probs: append(a.Probs, b.Probs...), Weight: 1}, nil
}

func (r *Reader) ocrOne(pc *vision.RGB) (Read, error) {
	if r.Contrast {
		pc = Stretch(pc)
	}
	in := pc.Resize(128, 64)
	if cap(r.ocr) < len(in.Pix) {
		r.ocr = make([]byte, len(in.Pix))
	}
	r.ocr = r.ocr[:len(in.Pix)]
	copy(r.ocr, in.Pix)
	shapes, outs, err := r.OCR.Run([]int64{1, 64, 128, 3}, nil, r.ocr)
	if err != nil {
		return Read{}, err
	}
	if len(outs) == 0 || len(shapes[0]) != 3 {
		return Read{}, fmt.Errorf("plate ocr: unexpected output")
	}
	slots, n := int(shapes[0][1]), int(shapes[0][2])
	if n != len(Alphabet) || len(outs[0]) != slots*n {
		return Read{}, fmt.Errorf("plate ocr: output %v, want [1,slots,%d]", shapes[0], len(Alphabet))
	}
	return decodeSlots(outs[0], slots), nil
}

// decodeSlots takes each slot's most likely character; pads are dropped.
func decodeSlots(out []float32, slots int) Read {
	n := len(Alphabet)
	rd := Read{Weight: 1}
	var text []byte
	for s := 0; s < slots; s++ {
		row := out[s*n : (s+1)*n]
		best := 0
		for i, v := range row {
			if v > row[best] {
				best = i
			}
		}
		if c := Alphabet[best]; c != '_' {
			text = append(text, c)
			rd.Probs = append(rd.Probs, row[best])
		}
	}
	rd.Text = string(text)
	return rd
}

// plateClass names the one class of the plate detector.
var plateClass = func() vision.Class {
	c, err := vision.ClassNamed("plate")
	if err != nil {
		panic(err)
	}
	return c
}()

// visionModel runs a plate.Model as a vision.Model (float input only).
type visionModel struct{ m Model }

func (v visionModel) Run(shape []int64, data []float32) ([][]float32, error) {
	_, outs, err := v.m.Run(shape, data, nil)
	return outs, err
}

// detect returns the best plate box in car that is not skipped (car
// coordinates).
func (r *Reader) detect(car *vision.RGB, skip func(vision.Box) bool) (vision.Box, float32, error) {
	if r.yolox == nil {
		size := r.DetSize
		if size <= 0 {
			size = 416
		}
		r.yolox = vision.NewYOLOX(visionModel{r.Det}, size)
		r.yolox.Classes = []vision.Class{plateClass}
	}
	dets, err := r.yolox.Detect(car)
	if err != nil {
		return vision.Box{}, 0, fmt.Errorf("plate detector: %w", err)
	}
	var best vision.Detection
	for _, d := range dets {
		if d.Score > best.Score && !skip(d.Box) {
			best = d
		}
	}
	return best.Box, best.Score, nil
}

// Crop copies box (clipped to img) into a new image; nil when empty.
func Crop(img *vision.RGB, b vision.Box) *vision.RGB {
	x0 := min(max(int(math.Floor(float64(b.X1))), 0), img.W)
	y0 := min(max(int(math.Floor(float64(b.Y1))), 0), img.H)
	x1 := min(max(int(math.Ceil(float64(b.X2))), 0), img.W)
	y1 := min(max(int(math.Ceil(float64(b.Y2))), 0), img.H)
	if x1-x0 < 2 || y1-y0 < 2 {
		return nil
	}
	out := vision.NewRGB(x1-x0, y1-y0)
	for y := y0; y < y1; y++ {
		copy(out.Pix[(y-y0)*out.W*3:(y-y0+1)*out.W*3], img.Pix[(y*img.W+x0)*3:(y*img.W+x1)*3])
	}
	return out
}

// Stretch maps the 2nd..98th percentile of the grey levels to 0..255 (a
// dull, hazy plate gets its contrast back).
func Stretch(img *vision.RGB) *vision.RGB {
	var hist [256]int
	n := img.W * img.H
	for i := 0; i < n; i++ {
		p := img.Pix[i*3:]
		hist[(299*int(p[0])+587*int(p[1])+114*int(p[2]))/1000]++
	}
	lo, hi, acc := 0, 255, 0
	for i, c := range hist {
		acc += c
		if acc*50 >= n {
			lo = i
			break
		}
	}
	acc = 0
	for i := 255; i >= 0; i-- {
		acc += hist[i]
		if acc*50 >= n {
			hi = i
			break
		}
	}
	if hi-lo < 16 {
		return img
	}
	out := vision.NewRGB(img.W, img.H)
	for i, v := range img.Pix {
		out.Pix[i] = byte(min(max((int(v)-lo)*255/(hi-lo), 0), 255))
	}
	return out
}
