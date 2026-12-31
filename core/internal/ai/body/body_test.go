package body

import (
	"math"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

type fakeReID struct {
	shape []int64
	in    []float32
}

func (f *fakeReID) Run(shape []int64, in []float32) ([]float32, error) {
	f.shape = append([]int64(nil), shape...)
	f.in = append([]float32(nil), in...)
	out := make([]float32, 768)
	out[0], out[1] = 3, 4
	return out, nil
}

func solidFrame(w, h int, r, g, b byte) *vision.RGB {
	img := vision.NewRGB(w, h)
	for i := 0; i < len(img.Pix); i += 3 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = r, g, b
	}
	return img
}

func TestEmbedderONNXPreprocessingAndL2(t *testing.T) {
	fr := &fakeReID{}
	emb := &Embedder{Model: fr}
	crop := solidFrame(64, 128, 255, 0, 128)
	v, err := emb.Embed(crop, color.Tint{})
	if err != nil {
		t.Fatal(err)
	}
	if len(fr.shape) != 4 || fr.shape[0] != 1 || fr.shape[1] != 3 || fr.shape[2] != Height || fr.shape[3] != Width {
		t.Fatalf("unexpected shape: %v", fr.shape)
	}
	wantR := float32((1.0 - 0.485) / 0.229)
	wantG := float32((0.0 - 0.456) / 0.224)
	n := Width * Height
	if math.Abs(float64(fr.in[0]-wantR)) > 1e-4 || math.Abs(float64(fr.in[n]-wantG)) > 1e-4 {
		t.Fatalf("bad ImageNet norm: got R=%f G=%f want R=%f G=%f", fr.in[0], fr.in[n], wantR, wantG)
	}
	if len(v) != 768 || math.Abs(float64(v[0]-0.6)) > 1e-4 || math.Abs(float64(v[1]-0.8)) > 1e-4 {
		t.Fatalf("expected L2-normalized 768-D vector (0.6, 0.8, ...), got len=%d v0=%f v1=%f", len(v), v[0], v[1])
	}
}

func TestObserverFallbackHeightIRAndCap(t *testing.T) {
	obs := NewObserver(nil)
	// Blue top, black bottom standing person in a 640x480 frame.
	drawPerson := func(img *vision.RGB, b vision.Box) {
		mid := int((b.Y1 + b.Y2) / 2)
		for y := int(b.Y1); y < int(b.Y2); y++ {
			for x := int(b.X1); x < int(b.X2); x++ {
				i := (y*img.W + x) * 3
				if y < mid {
					img.Pix[i], img.Pix[i+1], img.Pix[i+2] = 30, 80, 220
				} else {
					img.Pix[i], img.Pix[i+1], img.Pix[i+2] = 20, 20, 20
				}
			}
		}
	}
	img := solidFrame(640, 480, 120, 130, 125)
	tr := track.New(track.Config{})
	now := time.Now()
	bNear := vision.Box{X1: 200, Y1: 120, X2: 300, Y2: 420} // h=300, foot=420 -> normH=300/420=0.714
	drawPerson(img, bNear)
	for i := range 5 {
		alive, _ := tr.Update(now.Add(time.Duration(i)*500*time.Millisecond), []vision.Detection{{Class: vision.Person, Score: 0.9, Box: bNear}})
		obs.Push(now.Add(time.Duration(i)*500*time.Millisecond), img, alive)
	}
	s, ok := obs.Peek(1)
	if !ok || len(s.Vector) != 48 || s.Gray {
		t.Fatalf("expected 48-D RGB summary, got ok=%v len=%d gray=%v", ok, len(s.Vector), s.Gray)
	}
	if s.Upper != "blue" {
		t.Fatalf("expected upper=blue, got %q", s.Upper)
	}
	if obs.tracks[1].n != maxSamples {
		t.Fatalf("expected sample cap %d, got %d", maxSamples, obs.tracks[1].n)
	}
	// Farther box at half the foot-Y scales height linearly (~0.714 normH invariant).
	obs2 := NewObserver(nil)
	img2 := solidFrame(640, 480, 120, 130, 125)
	bFar := vision.Box{X1: 200, Y1: 60, X2: 250, Y2: 210} // h=150, foot=210 -> normH=150/210=0.714
	drawPerson(img2, bFar)
	tr2 := track.New(track.Config{})
	alive2, _ := tr2.Update(now, []vision.Detection{{Class: vision.Person, Score: 0.9, Box: bFar}})
	obs2.Push(now, img2, alive2)
	s2, ok2 := obs2.End(1)
	if !ok2 || math.Abs(float64(s2.NormHeight-s.NormHeight)) > 0.05 {
		t.Fatalf("perspective height mismatch: near=%f far=%f", s.NormHeight, s2.NormHeight)
	}
	// IR grayscale detection.
	obsIR := NewObserver(nil)
	ir := solidFrame(640, 480, 110, 110, 110)
	trIR := track.New(track.Config{})
	aliveIR, _ := trIR.Update(now, []vision.Detection{{Class: vision.Person, Score: 0.9, Box: bNear}})
	obsIR.Push(now, ir, aliveIR)
	sIR, okIR := obsIR.End(1)
	if !okIR || !sIR.Gray || sIR.Upper != "" {
		t.Fatalf("expected IR gray summary without color, got ok=%v %+v", okIR, sIR)
	}
}
