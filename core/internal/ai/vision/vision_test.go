package vision

import (
	"bytes"
	"errors"
	"image/jpeg"
	"io"
	"math"
	"testing"
)

func TestPPMRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	a := NewRGB(3, 2)
	for i := range a.Pix {
		a.Pix[i] = byte(i * 10)
	}
	b := NewRGB(1, 1)
	b.Pix[0] = 9
	_ = WritePPM(&buf, a)
	buf.WriteString("P6\n# comment\n1 1\n255\n")
	buf.Write(b.Pix)
	r := NewPPMReader(&buf)
	got, err := r.Next(nil)
	if err != nil || got.W != 3 || got.H != 2 || !bytes.Equal(got.Pix, a.Pix) {
		t.Fatalf("first frame: %v %+v", err, got)
	}
	got, err = r.Next(got)
	if err != nil || got.W != 1 || got.Pix[0] != 9 {
		t.Fatalf("second frame: %v %+v", err, got)
	}
	if _, err := r.Next(got); !errors.Is(err, io.EOF) {
		t.Fatalf("want EOF, got %v", err)
	}
}

func TestPPMRejects(t *testing.T) {
	for _, in := range []string{"P5\n1 1\n255\n\x00", "P6\n99999 1\n255\n", "P6\n1 1\n65535\n", "P6\n2 2\n255\n\x00\x00"} {
		if _, err := NewPPMReader(bytes.NewBufferString(in)).Next(nil); err == nil || errors.Is(err, io.EOF) {
			t.Errorf("%q: want error, got %v", in, err)
		}
	}
}

func TestIoUAndNMS(t *testing.T) {
	a := Box{0, 0, 10, 10}
	if got := IoU(a, Box{5, 0, 15, 10}); math.Abs(float64(got)-1.0/3) > 1e-6 {
		t.Fatalf("IoU %v", got)
	}
	if IoU(a, Box{20, 20, 30, 30}) != 0 {
		t.Fatal("disjoint IoU not 0")
	}
	dets := []Detection{
		{Box: a, Score: 0.6, Class: Car},
		{Box: Box{1, 0, 11, 10}, Score: 0.9, Class: Truck}, // same vehicle, other class
		{Box: Box{1, 0, 11, 10}, Score: 0.8, Class: Person},
	}
	got := NMS(dets, 0.45)
	if len(got) != 2 || got[0].Class != Truck || got[1].Class != Person {
		t.Fatalf("NMS kept %+v", got)
	}
}

// fakeModel returns a canned output and records the input.
type fakeModel struct {
	out   [][]float32
	shape []int64
	in    []float32
}

func (f *fakeModel) Run(shape []int64, data []float32) ([][]float32, error) {
	f.shape, f.in = shape, append([]float32(nil), data...)
	return f.out, nil
}

func TestYOLOXDecode(t *testing.T) {
	const size = 416
	n := 52*52 + 26*26 + 13*13
	out := make([]float32, n*85)
	// One person at stride-8 cell (gx=10, gy=20): centre ((10+0.5)*8, (20+0.5)*8) = (84, 164), 32x64.
	set := func(cell int, dx, dy, w, h, obj float32, cls int, p float32) {
		row := out[cell*85:]
		row[0], row[1] = dx, dy
		row[2], row[3] = float32(math.Log(float64(w/8))), float32(math.Log(float64(h/8)))
		row[4] = obj
		row[5+cls] = p
	}
	set(20*52+10, 0.5, 0.5, 32, 64, 0.9, int(Person), 0.95)
	set(20*52+11, 0.5, 0.5, 32, 64, 0.8, int(Person), 0.9) // duplicate, removed by NMS
	set(5*52+5, 0.5, 0.5, 16, 16, 0.9, 16, 0.99)           // a dog: not kept
	m := &fakeModel{out: [][]float32{out}}
	y := NewYOLOX(m, size)
	// 832x624 image: scale 0.5, so boxes come back doubled.
	img := NewRGB(832, 624)
	for i := 0; i < len(img.Pix); i += 3 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = 10, 20, 30
	}
	dets, err := y.Detect(img)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.shape) != 4 || m.shape[2] != size {
		t.Fatalf("input shape %v", m.shape)
	}
	// BGR planes; padding is 114 below the 416x312 letterbox.
	if m.in[0] != 30 || m.in[size*size] != 20 || m.in[2*size*size] != 10 {
		t.Fatalf("channel order: %v %v %v", m.in[0], m.in[size*size], m.in[2*size*size])
	}
	if m.in[(size-1)*size] != 114 {
		t.Fatalf("padding %v", m.in[(size-1)*size])
	}
	if len(dets) != 1 || dets[0].Class != Person {
		t.Fatalf("dets %+v", dets)
	}
	b := dets[0].Box
	want := Box{(84 - 16) * 2, (164 - 32) * 2, (84 + 16) * 2, (164 + 32) * 2}
	if math.Abs(float64(b.X1-want.X1)) > 0.5 || math.Abs(float64(b.Y2-want.Y2)) > 0.5 {
		t.Fatalf("box %+v want %+v", b, want)
	}
	if math.Abs(float64(dets[0].Score)-0.9*0.95) > 1e-5 {
		t.Fatalf("score %v", dets[0].Score)
	}
}

func noisy(w, h int) *RGB {
	img := NewRGB(w, h)
	s := uint32(1)
	for i := range img.Pix {
		s = s*1664525 + 1013904223
		img.Pix[i] = byte(s >> 24)
	}
	return img
}

func TestJPEGAndResize(t *testing.T) {
	img := noisy(1280, 720)
	b, err := img.JPEG(80, 640)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != 640 || cfg.Height != 360 {
		t.Fatalf("jpeg %v %+v", err, cfg)
	}
}

func TestSharpness(t *testing.T) {
	flat := NewRGB(64, 64)
	if s := flat.Sharpness(Box{0, 0, 64, 64}); s != 0 {
		t.Fatalf("flat sharpness %v", s)
	}
	if noisy(64, 64).Sharpness(Box{0, 0, 64, 64}) <= 0 {
		t.Fatal("noise has no sharpness")
	}
}

func TestClassNamed(t *testing.T) {
	for name, want := range map[string]Class{"person": Person, "car": Car, "motorbike": Motorcycle, "truck": Truck} {
		if c, err := ClassNamed(name); err != nil || c != want {
			t.Errorf("%s: %v %v", name, c, err)
		}
	}
	fire, err := ClassNamed("fire")
	if err != nil || !fire.Custom() || fire.Vehicle() || fire.String() != "fire" {
		t.Fatalf("fire: %v %v", fire, err)
	}
	if again, _ := ClassNamed("fire"); again != fire {
		t.Fatalf("fire registered twice: %v %v", fire, again)
	}
	if smoke, _ := ClassNamed("smoke"); smoke == fire || smoke.String() != "smoke" {
		t.Fatalf("smoke %v", smoke)
	}
	for _, bad := range []string{"", "Fire", "fire!", "a b", "x123456789012345678901234567890123"} {
		if _, err := ClassNamed(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if Person.Custom() || Truck.Custom() || Class(1234567).String() != "class1234567" {
		t.Fatal("built-in or unknown class misreported")
	}
}

func TestNMSCustomClasses(t *testing.T) {
	helmet, _ := ClassNamed("helmet")
	fire, _ := ClassNamed("fire")
	a := Box{0, 0, 10, 10}
	dets := []Detection{
		{Box: a, Score: 0.9, Class: Person},
		{Box: a, Score: 0.8, Class: helmet},
		{Box: Box{1, 0, 11, 10}, Score: 0.7, Class: helmet}, // duplicate helmet
		{Box: a, Score: 0.6, Class: fire},
		{Box: a, Score: 0.5, Class: Car},
	}
	got := NMS(dets, 0.45)
	if len(got) != 4 || got[1].Class != helmet || got[2].Class != fire || got[3].Class != Car {
		t.Fatalf("NMS kept %+v", got)
	}
}

func TestYOLOXOwnClasses(t *testing.T) {
	// A one-class model (the plate detector): rows of 6 values.
	const size = 320
	n := 40*40 + 20*20 + 10*10
	out := make([]float32, n*6)
	row := out[(40*40+3*20+4)*6:] // stride 16, gx=4, gy=3
	row[0], row[1] = 0.5, 0.5
	row[2], row[3] = float32(math.Log(48.0/16)), float32(math.Log(16.0/16))
	row[4], row[5] = 0.8, 0.9
	plate, err := ClassNamed("plate")
	if err != nil {
		t.Fatal(err)
	}
	y := NewYOLOX(&fakeModel{out: [][]float32{out}}, size)
	y.Classes = []Class{plate}
	dets, err := y.Detect(NewRGB(size, size))
	if err != nil {
		t.Fatal(err)
	}
	if len(dets) != 1 || dets[0].Class != plate {
		t.Fatalf("dets %+v", dets)
	}
	want := Box{72 - 24, 56 - 8, 72 + 24, 56 + 8}
	if b := dets[0].Box; math.Abs(float64(b.X1-want.X1)) > 0.01 || math.Abs(float64(b.Y2-want.Y2)) > 0.01 {
		t.Fatalf("box %+v want %+v", b, want)
	}
	// An 85-wide output for a one-class model is a mismatch, not garbage.
	y.Model = &fakeModel{out: [][]float32{make([]float32, n*85)}}
	if _, err := y.Detect(NewRGB(size, size)); err == nil {
		t.Fatal("want a size error")
	}
}
