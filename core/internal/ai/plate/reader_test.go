package plate

import (
	"math"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// fakeModel returns fixed outputs and records the input shape.
type fakeModel struct {
	shape []int64
	in    []float32
	outs  [][]float32
	dims  [][]int64
}

func (m *fakeModel) Run(shape []int64, f32 []float32, u8 []byte) ([][]int64, [][]float32, error) {
	m.shape, m.in = shape, f32
	return m.dims, m.outs, nil
}

func ocrOut(text string) *fakeModel {
	const slots = 10
	n := len(Alphabet)
	out := make([]float32, slots*n)
	for s := 0; s < slots; s++ {
		c := byte('_')
		if s < len(text) {
			c = text[s]
		}
		out[s*n+strings.IndexByte(Alphabet, c)] = 0.9
	}
	return &fakeModel{outs: [][]float32{out}, dims: [][]int64{{1, slots, int64(n)}}}
}

func TestFind(t *testing.T) {
	const size = 320
	cells := 40*40 + 20*20 + 10*10
	grid := make([]float32, cells*6)
	// Car 160x80 scales by 2 into the 320 input. A plate at (60,50)-(100,70)
	// in the car is (120,100)-(200,140) in the input: stride-8 cell (20,15).
	row := grid[(15*40+20)*6:]
	row[2], row[3] = float32(math.Log(10)), float32(math.Log(5))
	row[4], row[5] = 0.9, 0.8
	det := &fakeModel{outs: [][]float32{grid}, dims: [][]int64{{1, int64(cells), 6}}}
	r := &Reader{Det: det, DetSize: size, OCR: ocrOut("30E23510"), MinScore: 0.4}
	img := vision.NewRGB(400, 300)
	p, err := r.Find(img, vision.Box{X1: 100, Y1: 50, X2: 260, Y2: 130}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(det.shape) != 4 || det.shape[2] != size || det.shape[3] != size {
		t.Fatalf("detector input %v", det.shape)
	}
	// Top-left letterbox: the 320x160 car leaves grey 114 below it.
	if det.in[(size-1)*size] != 114 {
		t.Fatalf("padding %v", det.in[(size-1)*size])
	}
	if p == nil {
		t.Fatal("no plate")
	}
	want := vision.Box{X1: 160 - 2.4, Y1: 100 - 2, X2: 200 + 2.4, Y2: 120 + 2}
	b := p.Box
	if math.Abs(float64(b.X1-want.X1)) > 0.01 || math.Abs(float64(b.Y1-want.Y1)) > 0.01 ||
		math.Abs(float64(b.X2-want.X2)) > 0.01 || math.Abs(float64(b.Y2-want.Y2)) > 0.01 {
		t.Fatalf("box %+v want %+v", b, want)
	}
	if math.Abs(float64(p.Score)-0.72) > 1e-5 || p.Read.Text != "30E23510" {
		t.Fatalf("score %v read %q", p.Score, p.Read.Text)
	}

	// A skipped place: the next best is taken, here nothing.
	if p, err := r.Find(img, vision.Box{X1: 100, Y1: 50, X2: 260, Y2: 130}, []vision.Box{want}); err != nil || p != nil {
		t.Fatalf("skipped box: %+v %v", p, err)
	}
	// A vehicle box that starts outside the frame: the plate is where it is
	// in the picture.
	if p, err := r.Find(img, vision.Box{X1: -10, Y1: -6, X2: 160, Y2: 80}, nil); err != nil || p == nil || math.Abs(float64(p.Box.X1-(60-2.4))) > 0.01 {
		t.Fatalf("clipped vehicle: %+v %v", p, err)
	}

	// Below MinScore: no plate.
	row[4] = 0.3
	if p, err := r.Find(img, vision.Box{X1: 100, Y1: 50, X2: 260, Y2: 130}, nil); err != nil || p != nil {
		t.Fatalf("weak box: %+v %v", p, err)
	}
}
