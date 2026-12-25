package detector

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

func goodManifest() *Manifest {
	return &Manifest{Schema: 1, ID: "helmet-yolov8n", Name: "Helmet", Version: "1.0.0", File: "model.onnx", Format: FormatYOLOv8,
		Input:   Input{Width: 64, Height: 64},
		Labels:  []string{"person", "helmet", "no-helmet"},
		Classes: map[string]string{"person": "person", "no-helmet": "no-helmet"}}
}

func TestManifestDefaults(t *testing.T) {
	m := goodManifest()
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if m.Input.Color != "rgb" || *m.Input.Scale != 255 || m.Input.Letterbox != "center" || *m.Input.Pad != 114 || *m.Threshold != 0.35 {
		t.Fatalf("defaults %+v %v", m.Input, *m.Threshold)
	}
	if m.classOf[0] != vision.Person || m.classOf[1] != -1 || !m.classOf[2].Custom() || m.classOf[2].String() != "no-helmet" {
		t.Fatalf("classes %v", m.classOf)
	}
	if got := strings.Join(m.ClassNames(), ","); got != "no-helmet,person" {
		t.Fatalf("class names %s", got)
	}
}

func TestManifestDefaultClasses(t *testing.T) {
	m := goodManifest()
	m.Classes = nil
	m.Labels = []string{"person", "motorbike", "dog"}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	if m.classOf[0] != vision.Person || m.classOf[1] != vision.Motorcycle || m.classOf[2] != -1 {
		t.Fatalf("classes %v", m.classOf)
	}
	m = goodManifest()
	m.Classes, m.Labels = nil, []string{"dog"}
	if err := m.Validate(); err == nil {
		t.Fatal("no mapped label accepted")
	}
}

func TestManifestRejects(t *testing.T) {
	for name, f := range map[string]func(m *Manifest){
		"schema":      func(m *Manifest) { m.Schema = 2 },
		"id upper":    func(m *Manifest) { m.ID = "Helmet" },
		"id long":     func(m *Manifest) { m.ID = strings.Repeat("a", 41) },
		"id builtin":  func(m *Manifest) { m.ID = "builtin" },
		"no name":     func(m *Manifest) { m.Name = " " },
		"no version":  func(m *Manifest) { m.Version = "" },
		"name ctrl":   func(m *Manifest) { m.Name = "a\nb" },
		"file slash":  func(m *Manifest) { m.File = "sub/model.onnx" },
		"file bslash": func(m *Manifest) { m.File = `sub\model.onnx` },
		"file dots":   func(m *Manifest) { m.File = "..model.onnx" },
		"file up":     func(m *Manifest) { m.File = ".." },
		"no file":     func(m *Manifest) { m.File = "" },
		"sha256":      func(m *Manifest) { m.SHA256 = "abc" },
		"format":      func(m *Manifest) { m.Format = "rtdetr" },
		"width small": func(m *Manifest) { m.Input.Width = 0 },
		"width big":   func(m *Manifest) { m.Input.Width = 1312 },
		"height /32":  func(m *Manifest) { m.Input.Height = 100 },
		"color":       func(m *Manifest) { m.Input.Color = "yuv" },
		"scale":       func(m *Manifest) { m.Input.Scale = ptr(2.0) },
		"letterbox":   func(m *Manifest) { m.Input.Letterbox = "stretch" },
		"pad":         func(m *Manifest) { m.Input.Pad = ptr(256) },
		"no labels":   func(m *Manifest) { m.Labels = nil },
		"empty label": func(m *Manifest) { m.Labels = []string{"person", ""} },
		"class key":   func(m *Manifest) { m.Classes = map[string]string{"cat": "cat"} },
		"class value": func(m *Manifest) { m.Classes = map[string]string{"helmet": "Helmet!"} },
		"class long":  func(m *Manifest) { m.Classes = map[string]string{"helmet": strings.Repeat("h", 33)} },
		"thr low":     func(m *Manifest) { m.Threshold = ptr(0.01) },
		"thr high":    func(m *Manifest) { m.Threshold = ptr(0.99) },
		"thr nan":     func(m *Manifest) { m.Threshold = ptr(math.NaN()) },
	} {
		m := goodManifest()
		f(m)
		if err := m.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func writePack(t *testing.T, m *Manifest, model []byte) string {
	t.Helper()
	dir := t.TempDir()
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, ManifestName), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if model != nil {
		if err := os.WriteFile(filepath.Join(dir, m.File), model, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestReadManifestAndModel(t *testing.T) {
	model := []byte("not really onnx")
	sum := sha256.Sum256(model)
	m := goodManifest()
	m.SHA256 = strings.ToUpper(hex.EncodeToString(sum[:]))
	got, err := ReadManifest(writePack(t, m, model))
	if err != nil {
		t.Fatal(err)
	}
	if b, err := got.ReadModel(); err != nil || string(b) != string(model) {
		t.Fatalf("model %q %v", b, err)
	}

	m.SHA256 = strings.Repeat("0", 64)
	got, err = ReadManifest(writePack(t, m, model))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := got.ReadModel(); err == nil {
		t.Fatal("sha256 mismatch accepted")
	}

	if _, err := ReadManifest(writePack(t, goodManifest(), nil)); err == nil {
		t.Fatal("missing model accepted")
	}
	if _, err := ReadManifest(writePack(t, goodManifest(), []byte{})); err == nil {
		t.Fatal("empty model accepted")
	}
	dir := writePack(t, goodManifest(), nil)
	if err := os.Symlink(os.Args[0], filepath.Join(dir, "model.onnx")); err == nil {
		if _, err := ReadManifest(dir); err == nil {
			t.Fatal("symlinked model accepted")
		}
	}
	if _, err := ReadManifest(t.TempDir()); err == nil {
		t.Fatal("folder without manifest accepted")
	}
	bad := t.TempDir()
	_ = os.WriteFile(filepath.Join(bad, ManifestName), []byte("{"), 0o644)
	if _, err := ReadManifest(bad); err == nil {
		t.Fatal("bad JSON accepted")
	}
}

// fakeModel returns a canned output and records the input.
type fakeModel struct {
	out    [][]float32
	shapes [][]int64
	shape  []int64
	in     []float32
}

func (f *fakeModel) Run(shape []int64, data []float32) ([][]float32, error) {
	f.shape, f.in = shape, append([]float32(nil), data...)
	return f.out, nil
}

func (f *fakeModel) RunShaped(shape []int64, data []float32) ([][]int64, [][]float32, error) {
	out, err := f.Run(shape, data)
	return f.shapes, out, err
}

func solid(w, h int, r, g, b byte) *vision.RGB {
	img := vision.NewRGB(w, h)
	for i := 0; i < len(img.Pix); i += 3 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = r, g, b
	}
	return img
}

func near(t *testing.T, got, want vision.Box) {
	t.Helper()
	d := max(abs(got.X1-want.X1), abs(got.Y1-want.Y1), abs(got.X2-want.X2), abs(got.Y2-want.Y2))
	if d > 0.5 {
		t.Fatalf("box %+v want %+v", got, want)
	}
}

func abs(v float32) float32 { return float32(math.Abs(float64(v))) }

func TestPreprocess(t *testing.T) {
	const W, H = 64, 64
	img := solid(128, 64, 10, 20, 30) // scale 0.5 -> 64x32 content
	for _, tc := range []struct {
		color, letterbox string
		scale            float64
		pad              int
		first            [3]float32 // planes at a content pixel
		padAt            int        // a padded pixel
		contentAt        int
	}{
		{"rgb", "center", 255, 114, [3]float32{10. / 255, 20. / 255, 30. / 255}, 0, 16 * W},
		{"bgr", "topleft", 1, 0, [3]float32{30, 20, 10}, (H - 1) * W, 0},
	} {
		m := goodManifest()
		m.Input = Input{Width: W, Height: H, Color: tc.color, Scale: ptr(tc.scale), Letterbox: tc.letterbox, Pad: ptr(tc.pad)}
		if err := m.Validate(); err != nil {
			t.Fatal(err)
		}
		p := NewPack(m, nil)
		g := p.preprocess(img)
		div := float32(tc.scale)
		if tc.scale == 1 {
			div = 1
		}
		if got := p.buf[tc.padAt]; got != float32(tc.pad)/div {
			t.Errorf("%s: pad %v", tc.letterbox, got)
		}
		for k := 0; k < 3; k++ {
			if got := p.buf[k*W*H+tc.contentAt]; abs(got-tc.first[k]) > 1e-5 {
				t.Errorf("%s/%s plane %d: %v want %v", tc.color, tc.letterbox, k, got, tc.first[k])
			}
		}
		if g.r != 0.5 {
			t.Errorf("scale %v", g.r)
		}
	}
}

// pack returns a checked pack of the given format on a 64x64 input.
func pack(t *testing.T, format, letterbox string, w, h int, out []float32) (*Pack, *fakeModel) {
	t.Helper()
	m := goodManifest()
	m.Format = format
	m.Input = Input{Width: w, Height: h, Letterbox: letterbox}
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	fm := &fakeModel{out: [][]float32{out}}
	return NewPack(m, fm), fm
}

func TestYOLOv5Letterbox(t *testing.T) {
	// 128x64 image on a 64x64 input: scale 0.5, content 64x32, padded 16
	// above and below when centred.
	const C = 3
	row := func(cx, cy, w, h, obj float32, cls ...float32) []float32 {
		return append([]float32{cx, cy, w, h, obj}, cls...)
	}
	out := append(row(32, 32, 16, 8, 0.9, 0.1, 0.2, 0.95), // no-helmet
		row(32, 32, 16, 8, 0.9, 0.5, 0.99, 0.1)...) // helmet: not mapped, so best kept label is person 0.45
	out = append(out, row(10, 30, 8, 8, 0.2, 0.9, 0, 0)...) // below threshold
	if len(out) != 3*(5+C) {
		t.Fatal("bad fixture")
	}
	for _, lb := range []string{"center", "topleft"} {
		p, fm := pack(t, FormatYOLOv5, lb, 64, 64, out)
		dets, err := p.Detect(solid(128, 64, 50, 50, 50))
		if err != nil {
			t.Fatal(err)
		}
		if len(fm.shape) != 4 || fm.shape[1] != 3 || fm.shape[2] != 64 || fm.shape[3] != 64 {
			t.Fatalf("input shape %v", fm.shape)
		}
		if len(dets) != 2 {
			t.Fatalf("%s: dets %+v", lb, dets)
		}
		dy := float32(16)
		if lb == "topleft" {
			dy = 0
		}
		want := vision.Box{X1: 24 / 0.5, Y1: (28 - dy) / 0.5, X2: 40 / 0.5, Y2: min(64, (36-dy)/0.5)} // clipped to the image
		if dets[0].Class.String() != "no-helmet" || !dets[0].Class.Custom() || abs(dets[0].Score-Calibrate(0.9*0.95, 0.35)) > 1e-5 {
			t.Fatalf("first %+v", dets[0])
		}
		near(t, dets[0].Box, want)
		// Person and no-helmet overlap fully but are different groups.
		if dets[1].Class != vision.Person {
			t.Fatalf("second %+v", dets[1])
		}
	}
}

func TestYOLOv8(t *testing.T) {
	// [1, 4+C, N] with N=3; columns are candidates.
	const N = 3
	cols := [][]float32{
		{100, 30, 20, 40, 0.8, 0, 0},  // person
		{102, 30, 20, 40, 0.6, 0, 0},  // same person, removed by NMS
		{30, 30, 10, 10, 0, 0.9, 0.2}, // helmet (unmapped) - no-helmet 0.2 < threshold
	}
	out := make([]float32, (4+3)*N)
	for i, c := range cols {
		for k, v := range c {
			out[k*N+i] = v
		}
	}
	// 640x320 image on a 128x64 input: scale 0.2, no padding.
	p, _ := pack(t, FormatYOLOv8, "center", 128, 64, out)
	dets, err := p.Detect(solid(640, 320, 0, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(dets) != 1 || dets[0].Class != vision.Person {
		t.Fatalf("dets %+v", dets)
	}
	near(t, dets[0].Box, vision.Box{X1: 90 / 0.2, Y1: 10 / 0.2, X2: 110 / 0.2, Y2: 50 / 0.2})
	if _, err := p.decode(out[:5], geom{r: 1}, 10, 10); err == nil {
		t.Fatal("bad length accepted")
	}
}

func TestYOLOXNonSquare(t *testing.T) {
	// 64x32 input: grids 8x4, 4x2, 2x1 = 42 cells of 5+3 values.
	const W, H, stride = 64, 32, 8
	out := make([]float32, 42*stride)
	// Stride-16 cell gx=1, gy=1 is row 32 + 1*4 + 1.
	r := out[37*stride:]
	r[0], r[1] = 0.5, 0.5 // centre (24, 24)
	r[2], r[3] = float32(math.Log(1)), float32(math.Log(0.5))
	r[4], r[5+2] = 0.9, 0.9 // no-helmet, 16x8
	p, _ := pack(t, FormatYOLOX, "topleft", W, H, out)
	// 128x64 image: scale 0.5, so boxes come back doubled.
	dets, err := p.Detect(solid(128, 64, 0, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(dets) != 1 || dets[0].Class.String() != "no-helmet" {
		t.Fatalf("dets %+v", dets)
	}
	near(t, dets[0].Box, vision.Box{X1: 32, Y1: 40, X2: 64, Y2: 56})
	if _, err := p.decode(out[:41*stride], geom{r: 1}, 10, 10); err == nil {
		t.Fatal("bad length accepted")
	}
}

func TestCheck(t *testing.T) {
	m := goodManifest()
	if err := m.Validate(); err != nil {
		t.Fatal(err)
	}
	n := 10
	fm := &fakeModel{out: [][]float32{make([]float32, 7*n)}, shapes: [][]int64{{1, 7, int64(n)}}}
	res, err := Check(m, fm)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Inputs) != 1 || res.Inputs[0][2] != 64 || len(res.Outputs) != 1 || res.Outputs[0][1] != 7 {
		t.Fatalf("result %+v", res)
	}
	// Labels count off by one.
	fm.shapes = [][]int64{{1, 8, int64(n)}}
	if _, err := Check(m, fm); err == nil {
		t.Fatal("wrong label count accepted")
	}
	// Dynamic dims pass the shape check.
	fm.shapes = [][]int64{{-1, 7, -1}}
	if _, err := Check(m, fm); err != nil {
		t.Fatal(err)
	}
	m.Format = FormatYOLOX
	fm.shapes, fm.out = [][]int64{{1, 84, 8}}, [][]float32{make([]float32, 84*8)}
	if _, err := Check(m, fm); err != nil {
		t.Fatalf("yolox: %v", err)
	}
	fm.shapes = [][]int64{{1, 85, 8}}
	if _, err := Check(m, fm); err == nil {
		t.Fatal("yolox: wrong grid accepted")
	}
}
