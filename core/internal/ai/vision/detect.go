package vision

import (
	"fmt"
	"math"
	"sort"
	"sync"
)

// Box is an axis-aligned rectangle in pixels, (X1,Y1) top-left.
type Box struct{ X1, Y1, X2, Y2 float32 }

func (b Box) W() float32    { return b.X2 - b.X1 }
func (b Box) H() float32    { return b.Y2 - b.Y1 }
func (b Box) Area() float32 { return max(0, b.W()) * max(0, b.H()) }

// IoU is the intersection over union of two boxes.
func IoU(a, b Box) float32 {
	iw := min(a.X2, b.X2) - max(a.X1, b.X1)
	ih := min(a.Y2, b.Y2) - max(a.Y1, b.Y1)
	if iw <= 0 || ih <= 0 {
		return 0
	}
	in := iw * ih
	return in / (a.Area() + b.Area() - in)
}

// Expand grows b by frac of its size on every side.
func (b Box) Expand(frac float32) Box {
	dw, dh := b.W()*frac, b.H()*frac
	return Box{b.X1 - dw, b.Y1 - dh, b.X2 + dw, b.Y2 + dh}
}

// Class is what a detection is. The six built-in classes keep their COCO ids
// (YOLOX is trained on COCO's 80); custom classes, which model packs and
// plugins may report (docs/reference/ai-detectors.md), get ids from CustomBase upwards in
// the order this process first meets their names.
type Class int

// COCO ids of the classes VNVR reports (YOLOX is trained on COCO's 80).
const (
	Person     Class = 0
	Bicycle    Class = 1
	Car        Class = 2
	Motorcycle Class = 3
	Bus        Class = 5
	Truck      Class = 7
)

// CustomBase is the first custom class id.
const CustomBase Class = 1000

// maxCustom bounds the registry: names come from files users add, and a
// class list longer than this is a mistake, not a model.
const maxCustom = 4096

var classNames = map[Class]string{Person: "person", Bicycle: "bicycle", Car: "car", Motorcycle: "motorcycle", Bus: "bus", Truck: "truck"}

// builtinByName also accepts "motorbike", the name some COCO exports use.
var builtinByName = map[string]Class{"person": Person, "bicycle": Bicycle, "car": Car, "motorcycle": Motorcycle, "motorbike": Motorcycle, "bus": Bus, "truck": Truck}

var (
	customMu     sync.RWMutex
	customByName = map[string]Class{}
	customNames  []string // index: id - CustomBase
)

func (c Class) String() string {
	if n, ok := classNames[c]; ok {
		return n
	}
	if c.Custom() {
		customMu.RLock()
		defer customMu.RUnlock()
		if i := int(c - CustomBase); i < len(customNames) {
			return customNames[i]
		}
	}
	return fmt.Sprintf("class%d", int(c))
}

// Vehicle reports whether c is one of the vehicle classes.
func (c Class) Vehicle() bool {
	return c == Bicycle || c == Car || c == Motorcycle || c == Bus || c == Truck
}

// Custom reports whether c is a class named by a model pack or plugin.
func (c Class) Custom() bool { return c >= CustomBase }

// ValidClassName reports whether name may name a class: lower case
// [a-z0-9_-], 1 to 32 characters.
func ValidClassName(name string) bool {
	if len(name) == 0 || len(name) > 32 {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// ClassNamed returns the class called name: a built-in one, or a custom one,
// registered on first use so the same name always gives the same class.
func ClassNamed(name string) (Class, error) {
	if c, ok := builtinByName[name]; ok {
		return c, nil
	}
	if !ValidClassName(name) {
		return 0, fmt.Errorf("invalid class name %q", name)
	}
	customMu.Lock()
	defer customMu.Unlock()
	if c, ok := customByName[name]; ok {
		return c, nil
	}
	if len(customNames) >= maxCustom {
		return 0, fmt.Errorf("too many classes")
	}
	c := CustomBase + Class(len(customNames))
	customNames = append(customNames, name)
	customByName[name] = c
	return c, nil
}

// Detection is one object in one frame.
type Detection struct {
	Box   Box
	Score float32
	Class Class
}

// Model runs a network on one float32 NCHW tensor and returns its outputs
// (ort.Session satisfies it through a small adapter in the sidecar).
type Model interface {
	Run(shape []int64, data []float32) ([][]float32, error)
}

// ---- YOLOX ----

// YOLOX pre- and post-processing for the official ONNX exports
// (Megvii-BaseDetection/YOLOX 0.1.1rc0): BGR input in 0..255, letterboxed to
// the top-left of a square padded with 114, raw grid outputs [1, N, 5+C]
// (C = 80 for the COCO models).
type YOLOX struct {
	Model Model
	Size  int     // input side, 416 for nano and tiny
	Conf  float32 // lowest score kept (the tracker uses low scores too)
	NMS   float32 // IoU above which the weaker box of a class is dropped
	// Classes names the model's output classes in order, for a model
	// trained on its own classes (the plate detector: one class). Nil
	// means the 80 COCO classes, of which only people and vehicles are
	// kept.
	Classes []Class

	buf []float32
}

// NewYOLOX returns a detector with the usual thresholds.
func NewYOLOX(m Model, size int) *YOLOX {
	return &YOLOX{Model: m, Size: size, Conf: 0.1, NMS: 0.45}
}

// Detect finds people and vehicles in img.
func (y *YOLOX) Detect(img *RGB) ([]Detection, error) {
	s := y.Size
	if len(y.buf) != 3*s*s {
		y.buf = make([]float32, 3*s*s)
	}
	scale := y.preprocess(img, y.buf)
	out, err := y.Model.Run([]int64{1, 3, int64(s), int64(s)}, y.buf)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("yolox: no output")
	}
	return y.decode(out[0], scale, float32(img.W), float32(img.H))
}

// preprocess letterboxes img into dst (planes B, G, R) and returns the scale
// from image to network pixels.
func (y *YOLOX) preprocess(img *RGB, dst []float32) float32 {
	s := y.Size
	r := min(float64(s)/float64(img.W), float64(s)/float64(img.H))
	nw, nh := max(1, int(float64(img.W)*r)), max(1, int(float64(img.H)*r))
	small := img
	if nw != img.W || nh != img.H {
		small = img.Resize(nw, nh)
	}
	plane := s * s
	for i := range dst {
		dst[i] = 114
	}
	for yy := 0; yy < nh; yy++ {
		for xx := 0; xx < nw; xx++ {
			p := (yy*nw + xx) * 3
			o := yy*s + xx
			dst[o] = float32(small.Pix[p+2])         // B
			dst[plane+o] = float32(small.Pix[p+1])   // G
			dst[2*plane+o] = float32(small.Pix[p+0]) // R
		}
	}
	return float32(r)
}

var keepClasses = []Class{Person, Bicycle, Car, Motorcycle, Bus, Truck}

func (y *YOLOX) decode(out []float32, scale, w, h float32) ([]Detection, error) {
	stride := 85
	if y.Classes != nil {
		stride = 5 + len(y.Classes)
	}
	n := 0
	for _, st := range []int{8, 16, 32} {
		g := y.Size / st
		n += g * g
	}
	if len(out) != n*stride {
		return nil, fmt.Errorf("yolox: output has %d values, want %d", len(out), n*stride)
	}
	var dets []Detection
	i := 0
	for _, st := range []int{8, 16, 32} {
		g := y.Size / st
		for gy := 0; gy < g; gy++ {
			for gx := 0; gx < g; gx++ {
				row := out[i*stride : (i+1)*stride]
				i++
				obj := row[4]
				if obj < y.Conf {
					continue
				}
				best, bestScore := Class(-1), float32(0)
				if y.Classes != nil {
					for k, c := range y.Classes {
						if sc := obj * row[5+k]; sc > bestScore {
							best, bestScore = c, sc
						}
					}
				} else {
					for _, c := range keepClasses {
						if sc := obj * row[5+int(c)]; sc > bestScore {
							best, bestScore = c, sc
						}
					}
				}
				if bestScore < y.Conf {
					continue
				}
				cx := (row[0] + float32(gx)) * float32(st)
				cy := (row[1] + float32(gy)) * float32(st)
				bw := float32(math.Exp(float64(row[2]))) * float32(st)
				bh := float32(math.Exp(float64(row[3]))) * float32(st)
				b := Box{(cx - bw/2) / scale, (cy - bh/2) / scale, (cx + bw/2) / scale, (cy + bh/2) / scale}
				b = Box{max(0, b.X1), max(0, b.Y1), min(w, b.X2), min(h, b.Y2)}
				if b.W() < 2 || b.H() < 2 {
					continue
				}
				dets = append(dets, Detection{Box: b, Score: bestScore, Class: best})
			}
		}
	}
	return NMS(dets, y.NMS), nil
}

// NMS keeps the highest-scoring box of every group that overlaps by more than
// iou. People are compared with people, vehicles with vehicles of any class
// (YOLOX often scores one vehicle as both car and truck), and a custom class
// only with itself: a helmet inside a person's box is not a duplicate.
func NMS(dets []Detection, iou float32) []Detection {
	sort.SliceStable(dets, func(i, j int) bool { return dets[i].Score > dets[j].Score })
	var keep []Detection
	for _, d := range dets {
		ok := true
		for _, k := range keep {
			if nmsGroup(k.Class) == nmsGroup(d.Class) && IoU(k.Box, d.Box) > iou {
				ok = false
				break
			}
		}
		if ok {
			keep = append(keep, d)
		}
	}
	return keep
}

// nmsGroup is the class NMS compares c with.
func nmsGroup(c Class) Class {
	if c.Vehicle() {
		return Car
	}
	return c
}

// SameGroup reports whether NMS compares a and b (see NMS).
func SameGroup(a, b Class) bool { return nmsGroup(a) == nmsGroup(b) }
