package detector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// ManifestName is the manifest's file name inside a pack folder.
const ManifestName = "vnvr-model.json"

// MaxModelBytes bounds a pack's ONNX file (500 MB).
const MaxModelBytes = 500 << 20

// maxManifestBytes bounds vnvr-model.json; real ones are a few KB.
const maxManifestBytes = 1 << 20

// Output formats.
const (
	FormatYOLOX  = "yolox"  // raw grid [1, N, 5+C], strides 8/16/32
	FormatYOLOv5 = "yolov5" // decoded [1, N, 5+C]: cx, cy, w, h, obj, classes
	FormatYOLOv8 = "yolov8" // decoded, transposed [1, 4+C, N]: cx, cy, w, h, classes
)

var idPattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// Manifest is vnvr-model.json. After ReadManifest or Validate every
// optional field holds its value or default.
type Manifest struct {
	Schema    int               `json:"schema"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Version   string            `json:"version"`
	License   string            `json:"license,omitempty"`
	Source    string            `json:"source,omitempty"`
	File      string            `json:"file"`
	SHA256    string            `json:"sha256,omitempty"`
	Format    string            `json:"format"`
	Input     Input             `json:"input"`
	Labels    []string          `json:"labels"`
	Classes   map[string]string `json:"classes,omitempty"`
	Threshold *float64          `json:"threshold,omitempty"`

	dir     string
	classOf []vision.Class // per label; -1: not reported
}

// Input describes the network input.
type Input struct {
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	Color     string   `json:"color,omitempty"`     // rgb (default) or bgr
	Scale     *float64 `json:"scale,omitempty"`     // 255 (default: divide by 255) or 1 (keep 0..255)
	Letterbox string   `json:"letterbox,omitempty"` // center (default) or topleft
	Pad       *int     `json:"pad,omitempty"`       // letterbox fill, 0..255 (default 114)
}

// ReadManifest reads and checks dir/vnvr-model.json, and checks that the
// model file it names is a regular file of at most MaxModelBytes. It does
// not read the model: ReadModel does, and checks sha256.
func ReadManifest(dir string) (*Manifest, error) {
	f, err := os.Open(filepath.Join(dir, ManifestName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s not found", ManifestName)
		}
		return nil, fmt.Errorf("cannot open %s", ManifestName)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read %s", ManifestName)
	}
	if len(b) > maxManifestBytes {
		return nil, fmt.Errorf("%s is too large", ManifestName)
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("%s: invalid JSON", ManifestName)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	m.dir = dir
	fi, err := os.Lstat(filepath.Join(dir, m.File))
	switch {
	case err != nil:
		return nil, fmt.Errorf("model file %s not found", m.File)
	case !fi.Mode().IsRegular():
		return nil, fmt.Errorf("model file %s is not a regular file", m.File)
	case fi.Size() > MaxModelBytes:
		return nil, fmt.Errorf("model file is larger than 500 MB")
	case fi.Size() == 0:
		return nil, fmt.Errorf("model file is empty")
	}
	return &m, nil
}

// Validate checks every field and fills in the defaults.
func (m *Manifest) Validate() error {
	if m.Schema != 1 {
		return fmt.Errorf("schema must be 1")
	}
	if !idPattern.MatchString(m.ID) || m.ID == "builtin" {
		return fmt.Errorf("id must be 1-40 characters a-z, 0-9 or - and not \"builtin\"")
	}
	for _, f := range []struct {
		name, v  string
		required bool
		max      int
	}{{"name", m.Name, true, 80}, {"version", m.Version, true, 40}, {"license", m.License, false, 100}, {"source", m.Source, false, 500}} {
		if f.required && strings.TrimSpace(f.v) == "" {
			return fmt.Errorf("%s is required", f.name)
		}
		if len(f.v) > f.max || strings.ContainsAny(f.v, "\x00\r\n") {
			return fmt.Errorf("%s is too long or has control characters", f.name)
		}
	}
	if !validFileName(m.File) {
		return fmt.Errorf("file must be a file name in the pack folder")
	}
	if m.SHA256 != "" {
		if b, err := hex.DecodeString(m.SHA256); err != nil || len(b) != sha256.Size {
			return fmt.Errorf("sha256 must be 64 hex digits")
		}
		m.SHA256 = strings.ToLower(m.SHA256)
	}
	switch m.Format {
	case FormatYOLOX, FormatYOLOv5, FormatYOLOv8:
	default:
		return fmt.Errorf("format must be yolox, yolov5 or yolov8")
	}
	in := &m.Input
	for _, d := range []int{in.Width, in.Height} {
		if d < 32 || d > 1280 || d%32 != 0 {
			return fmt.Errorf("input width and height must be 32 to 1280 and divisible by 32")
		}
	}
	switch in.Color {
	case "":
		in.Color = "rgb"
	case "rgb", "bgr":
	default:
		return fmt.Errorf("input.color must be rgb or bgr")
	}
	if in.Scale == nil {
		in.Scale = ptr(255.0)
	} else if *in.Scale != 255 && *in.Scale != 1 {
		return fmt.Errorf("input.scale must be 255 or 1")
	}
	switch in.Letterbox {
	case "":
		in.Letterbox = "center"
	case "center", "topleft":
	default:
		return fmt.Errorf("input.letterbox must be center or topleft")
	}
	if in.Pad == nil {
		in.Pad = ptr(114)
	} else if *in.Pad < 0 || *in.Pad > 255 {
		return fmt.Errorf("input.pad must be 0 to 255")
	}
	if len(m.Labels) == 0 || len(m.Labels) > 2000 {
		return fmt.Errorf("labels must list 1 to 2000 names")
	}
	for _, l := range m.Labels {
		if l == "" || len(l) > maxLabel {
			return fmt.Errorf("labels must be 1 to %d characters", maxLabel)
		}
	}
	for l := range m.Classes {
		if !containsLabel(m.Labels, l) {
			return fmt.Errorf("classes: %q is not in labels", truncate(l))
		}
	}
	cm, err := classMap(m.Classes)
	if err != nil {
		return err
	}
	m.classOf = make([]vision.Class, len(m.Labels))
	mapped := false
	for i, l := range m.Labels {
		c, ok := cm[l]
		if !ok {
			c = -1
		} else {
			mapped = true
		}
		m.classOf[i] = c
	}
	if !mapped {
		return fmt.Errorf("no label maps to a class (add classes)")
	}
	if m.Threshold == nil {
		m.Threshold = ptr(0.35)
	} else if t := *m.Threshold; !(t >= 0.05 && t <= 0.95) {
		return fmt.Errorf("threshold must be 0.05 to 0.95")
	}
	return nil
}

// ClassNames lists the VNVR classes the pack reports, sorted.
func (m *Manifest) ClassNames() []string { return namesOf(m.classOf) }

// ReadModel reads the model file and checks its size and sha256.
func (m *Manifest) ReadModel() ([]byte, error) {
	f, err := os.Open(filepath.Join(m.dir, m.File))
	if err != nil {
		return nil, fmt.Errorf("cannot open model file")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxModelBytes+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read model file")
	}
	if len(b) > MaxModelBytes {
		return nil, fmt.Errorf("model file is larger than 500 MB")
	}
	if m.SHA256 != "" {
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != m.SHA256 {
			return nil, fmt.Errorf("model file does not match sha256")
		}
	}
	return b, nil
}

func validFileName(f string) bool {
	return f != "" && len(f) <= 255 && !strings.ContainsAny(f, "/\\:\x00") && !strings.Contains(f, "..") &&
		filepath.Base(f) == f && f != "."
}

func containsLabel(labels []string, l string) bool {
	for _, x := range labels {
		if x == l {
			return true
		}
	}
	return false
}

func ptr[T any](v T) *T { return &v }

// ---- detector ----

// Pack runs a model pack. One Pack serves one channel (it keeps the input
// buffer); packs of several channels may share the model.
type Pack struct {
	m     *Manifest
	model vision.Model
	keep  []int   // label indices that map to a class
	NMS   float32 // IoU above which the weaker box of a group is dropped
	buf   []float32
}

// NewPack returns a detector for a checked manifest.
func NewPack(m *Manifest, model vision.Model) *Pack {
	p := &Pack{m: m, model: model, NMS: 0.45}
	for i, c := range m.classOf {
		if c >= 0 {
			p.keep = append(p.keep, i)
		}
	}
	return p
}

// geom maps network pixels back to image pixels.
type geom struct{ r, dx, dy float32 }

func (g geom) box(cx, cy, w, h float32) vision.Box {
	return vision.Box{X1: (cx - w/2 - g.dx) / g.r, Y1: (cy - h/2 - g.dy) / g.r, X2: (cx + w/2 - g.dx) / g.r, Y2: (cy + h/2 - g.dy) / g.r}
}

func (p *Pack) inputShape() []int64 {
	return []int64{1, 3, int64(p.m.Input.Height), int64(p.m.Input.Width)}
}

// Detect finds the pack's classes in img.
func (p *Pack) Detect(img *vision.RGB) ([]vision.Detection, error) {
	g := p.preprocess(img)
	out, err := p.model.Run(p.inputShape(), p.buf)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s: no output", p.m.Format)
	}
	return p.decode(out[0], g, float32(img.W), float32(img.H))
}

// preprocess letterboxes img into p.buf as NCHW planes in the manifest's
// colour order and scale.
func (p *Pack) preprocess(img *vision.RGB) geom {
	in := p.m.Input
	W, H := in.Width, in.Height
	plane := W * H
	if len(p.buf) != 3*plane {
		p.buf = make([]float32, 3*plane)
	}
	r := min(float64(W)/float64(img.W), float64(H)/float64(img.H))
	nw, nh := min(W, max(1, int(float64(img.W)*r))), min(H, max(1, int(float64(img.H)*r)))
	small := img
	if nw != img.W || nh != img.H {
		small = img.Resize(nw, nh)
	}
	dx, dy := 0, 0
	if in.Letterbox == "center" {
		// Floor of half the padding, as Ultralytics' letterbox does.
		dx, dy = (W-nw)/2, (H-nh)/2
	}
	div := float32(1)
	if *in.Scale == 255 {
		div = 255
	}
	pad := float32(*in.Pad) / div
	for i := range p.buf {
		p.buf[i] = pad
	}
	// src[k] is the pixel byte that feeds plane k.
	src := [3]int{0, 1, 2}
	if in.Color == "bgr" {
		src = [3]int{2, 1, 0}
	}
	for yy := 0; yy < nh; yy++ {
		for xx := 0; xx < nw; xx++ {
			s := (yy*nw + xx) * 3
			o := (yy+dy)*W + xx + dx
			p.buf[o] = float32(small.Pix[s+src[0]]) / div
			p.buf[plane+o] = float32(small.Pix[s+src[1]]) / div
			p.buf[2*plane+o] = float32(small.Pix[s+src[2]]) / div
		}
	}
	return geom{r: float32(r), dx: float32(dx), dy: float32(dy)}
}

var strides = []int{8, 16, 32}

// gridCells is the YOLOX row count for the input size.
func (p *Pack) gridCells() int {
	n := 0
	for _, st := range strides {
		n += (p.m.Input.Width / st) * (p.m.Input.Height / st)
	}
	return n
}

func (p *Pack) decode(out []float32, g geom, w, h float32) ([]vision.Detection, error) {
	C := len(p.m.Labels)
	thr := float32(*p.m.Threshold)
	var dets []vision.Detection
	add := func(cx, cy, bw, bh float32, label int, score float32) {
		b := g.box(cx, cy, bw, bh)
		b = vision.Box{X1: max(0, b.X1), Y1: max(0, b.Y1), X2: min(w, b.X2), Y2: min(h, b.Y2)}
		if b.W() < 2 || b.H() < 2 || !finite(b) {
			return
		}
		dets = append(dets, vision.Detection{Box: b, Score: Calibrate(score, thr), Class: p.m.classOf[label]})
	}
	// best picks the highest-scoring kept label of one candidate.
	best := func(cls func(c int) float32, obj float32) (int, float32) {
		bi, bs := -1, float32(0)
		for _, c := range p.keep {
			if s := obj * cls(c); s > bs {
				bi, bs = c, s
			}
		}
		return bi, bs
	}
	switch p.m.Format {
	case FormatYOLOX:
		stride := 5 + C
		n := p.gridCells()
		if len(out) != n*stride {
			return nil, fmt.Errorf("yolox: output has %d values, want %d", len(out), n*stride)
		}
		i := 0
		for _, st := range strides {
			gw, gh := p.m.Input.Width/st, p.m.Input.Height/st
			for gy := 0; gy < gh; gy++ {
				for gx := 0; gx < gw; gx++ {
					row := out[i*stride : (i+1)*stride]
					i++
					if row[4] < thr {
						continue
					}
					c, s := best(func(c int) float32 { return row[5+c] }, row[4])
					if c < 0 || s < thr {
						continue
					}
					fs := float32(st)
					add((row[0]+float32(gx))*fs, (row[1]+float32(gy))*fs,
						float32(math.Exp(float64(row[2])))*fs, float32(math.Exp(float64(row[3])))*fs, c, s)
				}
			}
		}
	case FormatYOLOv5:
		stride := 5 + C
		if len(out) == 0 || len(out)%stride != 0 {
			return nil, fmt.Errorf("yolov5: output has %d values, not a multiple of %d", len(out), stride)
		}
		for i := 0; i < len(out); i += stride {
			row := out[i : i+stride]
			if row[4] < thr {
				continue
			}
			c, s := best(func(c int) float32 { return row[5+c] }, row[4])
			if c < 0 || s < thr {
				continue
			}
			add(row[0], row[1], row[2], row[3], c, s)
		}
	case FormatYOLOv8:
		rows := 4 + C
		if len(out) == 0 || len(out)%rows != 0 {
			return nil, fmt.Errorf("yolov8: output has %d values, not a multiple of %d", len(out), rows)
		}
		n := len(out) / rows
		for i := 0; i < n; i++ {
			c, s := best(func(c int) float32 { return out[(4+c)*n+i] }, 1)
			if c < 0 || s < thr {
				continue
			}
			add(out[i], out[n+i], out[2*n+i], out[3*n+i], c, s)
		}
	}
	return vision.NMS(dets, p.NMS), nil
}

func finite(b vision.Box) bool {
	for _, v := range []float32{b.X1, b.Y1, b.X2, b.Y2} {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return false
		}
	}
	return true
}

// ---- check ----

// ShapedModel runs a network and also reports the output shapes, which
// Check compares with the manifest. The sidecar's ONNX Runtime adapter is
// one.
type ShapedModel interface {
	RunShaped(shape []int64, data []float32) (shapes [][]int64, outs [][]float32, err error)
}

// CheckResult is what -check-pack reports.
type CheckResult struct {
	Inputs  [][]int64
	Outputs [][]int64
	Ms      float64 // time of the test inference
}

// Check runs one grey frame through the model and verifies that the first
// output's shape matches the format and the label count. The input shape is
// checked by the run itself: ONNX Runtime refuses a tensor the model does
// not accept (a dynamic dimension accepts any size).
func Check(m *Manifest, model ShapedModel) (CheckResult, error) {
	var shapes [][]int64
	p := NewPack(m, runFunc(func(shape []int64, data []float32) ([][]float32, error) {
		s, out, err := model.RunShaped(shape, data)
		shapes = s
		return out, err
	}))
	img := vision.NewRGB(m.Input.Width, m.Input.Height)
	for i := range img.Pix {
		img.Pix[i] = 128
	}
	res := CheckResult{Inputs: [][]int64{p.inputShape()}}
	g := p.preprocess(img)
	t0 := time.Now()
	out, err := p.model.Run(p.inputShape(), p.buf)
	res.Ms = float64(time.Since(t0).Microseconds()) / 1000
	res.Outputs = shapes
	if err != nil {
		return res, err
	}
	if len(out) == 0 || len(shapes) == 0 {
		return res, fmt.Errorf("model has no output")
	}
	if err := p.checkShape(shapes[0]); err != nil {
		return res, err
	}
	if _, err := p.decode(out[0], g, float32(img.W), float32(img.H)); err != nil {
		return res, err
	}
	return res, nil
}

// checkShape compares an output shape with the format; -1 (a dynamic
// dimension) matches anything.
func (p *Pack) checkShape(shape []int64) error {
	C := int64(len(p.m.Labels))
	var want []int64
	switch p.m.Format {
	case FormatYOLOX:
		want = []int64{1, int64(p.gridCells()), 5 + C}
	case FormatYOLOv5:
		want = []int64{1, -1, 5 + C}
	case FormatYOLOv8:
		want = []int64{1, 4 + C, -1}
	}
	ok := len(shape) == len(want)
	for i := 0; ok && i < len(want); i++ {
		ok = shape[i] == -1 || want[i] == -1 || shape[i] == want[i]
	}
	if !ok {
		return fmt.Errorf("output shape %v does not match %s with %d labels (want %v)", shape, p.m.Format, C, want)
	}
	return nil
}

type runFunc func(shape []int64, data []float32) ([][]float32, error)

func (f runFunc) Run(shape []int64, data []float32) ([][]float32, error) { return f(shape, data) }
