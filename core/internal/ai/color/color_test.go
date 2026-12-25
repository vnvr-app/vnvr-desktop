package color

import (
	"math/rand"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

type rgb struct{ r, g, b byte }

func TestNameOf(t *testing.T) {
	cases := []struct {
		c    rgb
		want Name
	}{
		{rgb{0, 0, 0}, Black},
		{rgb{25, 25, 30}, Black},
		{rgb{20, 25, 45}, Black}, // navy at night-ish exposure
		{rgb{255, 255, 255}, White},
		{rgb{230, 232, 235}, White},
		{rgb{128, 128, 128}, Grey},
		{rgb{170, 172, 176}, Grey}, // silver
		{rgb{200, 20, 25}, Red},
		{rgb{120, 10, 20}, Red}, // maroon
		{rgb{250, 140, 20}, Orange},
		{rgb{245, 215, 30}, Yellow},
		{rgb{30, 140, 50}, Green},
		{rgb{70, 100, 40}, Green}, // olive
		{rgb{20, 60, 180}, Blue},
		{rgb{80, 160, 220}, Blue}, // sky blue
		{rgb{0, 128, 140}, Blue},  // teal
		{rgb{120, 70, 30}, Brown},
		{rgb{200, 175, 130}, Brown}, // beige
		{rgb{130, 40, 150}, Purple},
		{rgb{240, 150, 190}, Purple}, // pink
	}
	for _, c := range cases {
		if got := NameOf(ToLab(c.c.r, c.c.g, c.c.b)); got != c.want {
			l := ToLab(c.c.r, c.c.g, c.c.b)
			t.Errorf("%v (L %.0f C %.0f h %.0f): %s, want %s", c.c, l.L, l.Chroma(), l.Hue(), got, c.want)
		}
	}
}

// fill paints a rectangle, with noise of ±n on each channel.
func fill(img *vision.RGB, x0, y0, x1, y1 int, c rgb, n int, rnd *rand.Rand) {
	j := func(v byte) byte {
		if n == 0 {
			return v
		}
		x := int(v) + rnd.Intn(2*n+1) - n
		return byte(min(255, max(0, x)))
	}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := (y*img.W + x) * 3
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = j(c.r), j(c.g), j(c.b)
		}
	}
}

// street is a colourful background: grey road, green trees, a blue sign.
func street(w, h int, rnd *rand.Rand) *vision.RGB {
	img := vision.NewRGB(w, h)
	fill(img, 0, 0, w, h, rgb{110, 110, 112}, 6, rnd)
	fill(img, 0, 0, w, h/4, rgb{60, 120, 50}, 10, rnd)
	fill(img, w-40, 10, w-10, 30, rgb{20, 70, 170}, 5, rnd)
	return img
}

// car draws a car: paint, a dark windscreen on top, dark tyres below.
func car(img *vision.RGB, b vision.Box, paint rgb, rnd *rand.Rand) {
	x0, y0, x1, y1 := int(b.X1), int(b.Y1), int(b.X2), int(b.Y2)
	h := y1 - y0
	fill(img, x0, y0, x1, y1, paint, 8, rnd)
	fill(img, x0+(x1-x0)/6, y0+h/10, x1-(x1-x0)/6, y0+h*4/10, rgb{30, 32, 36}, 6, rnd) // glass
	fill(img, x0, y1-h/8, x1, y1, rgb{20, 20, 20}, 4, rnd)                             // tyres, shadow
}

func TestVehicleColours(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	b := vision.Box{X1: 100, Y1: 100, X2: 260, Y2: 220}
	for _, c := range []struct {
		paint rgb
		want  Name
	}{
		{rgb{235, 235, 238}, White},
		{rgb{20, 20, 22}, Black},
		{rgb{125, 127, 130}, Grey},
		{rgb{190, 25, 30}, Red},
		{rgb{25, 70, 170}, Blue},
		{rgb{240, 200, 20}, Yellow},
	} {
		img := street(400, 300, rnd)
		car(img, b, c.paint, rnd)
		r := Describe(img, b, vision.Car, Greyscale(img))
		if r.Color != c.want || r.Color2 != "" {
			t.Errorf("paint %v: %+v, want %s", c.paint, r, c.want)
		}
		if r.Confidence == Low || (c.want != Grey && r.Confidence != High) {
			t.Errorf("paint %v: confidence %s", c.paint, r.Confidence)
		}
	}
}

// Black, white and grey are judged against the road around the car: the
// same pale paint is white on dark wet asphalt and grey on light concrete
// (measured on real cars, see AnalyseBody). A dark car in haze, lifted to
// mid grey, is still darker than the road.
func TestBodyAgainstRoad(t *testing.T) {
	rnd := rand.New(rand.NewSource(8))
	b := vision.Box{X1: 100, Y1: 100, X2: 260, Y2: 220}
	for _, c := range []struct {
		road, paint rgb
		want        Name
	}{
		{rgb{60, 60, 62}, rgb{175, 176, 178}, White},
		{rgb{185, 185, 183}, rgb{175, 176, 178}, Grey},
		{rgb{150, 150, 152}, rgb{80, 82, 86}, Black}, // haze
		{rgb{90, 90, 92}, rgb{95, 96, 98}, Grey},
	} {
		img := vision.NewRGB(400, 300)
		fill(img, 0, 0, 400, 300, c.road, 5, rnd)
		car(img, b, c.paint, rnd)
		if r := AnalyseBody(img, b); r.Name != c.want {
			t.Errorf("paint %v on road %v: %s, want %s", c.paint, c.road, r.Name, c.want)
		}
	}
	// A faded yellow taxi: a fifth of the body in colour is enough.
	img := street(400, 300, rnd)
	car(img, b, rgb{150, 150, 150}, rnd)
	fill(img, 120, 160, 240, 200, rgb{200, 180, 60}, 5, rnd)
	if r := AnalyseBody(img, b); r.Name != Yellow {
		t.Errorf("taxi: %+v", r)
	}
}

func TestPersonClothes(t *testing.T) {
	rnd := rand.New(rand.NewSource(2))
	img := street(400, 300, rnd)
	b := vision.Box{X1: 150, Y1: 60, X2: 200, Y2: 260}
	h := b.H()
	fill(img, 165, 60, 185, int(b.Y1+0.13*h), rgb{200, 160, 130}, 5, rnd)               // head
	fill(img, 152, int(b.Y1+0.13*h), 198, int(b.Y1+0.52*h), rgb{240, 240, 240}, 6, rnd) // white shirt
	fill(img, 158, int(b.Y1+0.52*h), 192, int(b.Y1+0.95*h), rgb{25, 25, 28}, 5, rnd)    // black trousers
	r := Describe(img, b, vision.Person, Greyscale(img))
	if r.Color != White || r.Color2 != Black {
		t.Fatalf("got %+v, want white over black", r)
	}
	if r.Confidence != High {
		t.Errorf("confidence %s", r.Confidence)
	}
}

func TestInfraredIsUnknown(t *testing.T) {
	rnd := rand.New(rand.NewSource(3))
	img := street(400, 300, rnd)
	b := vision.Box{X1: 100, Y1: 100, X2: 260, Y2: 220}
	car(img, b, rgb{190, 25, 30}, rnd)
	// Infrared: luminance only, with the faint purple cast some cameras give.
	for i := 0; i < len(img.Pix); i += 3 {
		y := (299*int(img.Pix[i]) + 587*int(img.Pix[i+1]) + 114*int(img.Pix[i+2])) / 1000
		img.Pix[i], img.Pix[i+1], img.Pix[i+2] = byte(min(255, y+4)), byte(y), byte(min(255, y+5))
	}
	if !Greyscale(img) {
		t.Fatal("infrared frame not seen as greyscale")
	}
	if r := Describe(img, b, vision.Car, true); r.Color != Unknown || r.Confidence != Low {
		t.Errorf("car: %+v", r)
	}
	if r := Describe(img, b, vision.Person, true); r.Color != Unknown || r.Color2 != Unknown {
		t.Errorf("person: %+v", r)
	}
	// A grey car in a colour frame is grey, not unknown.
	day := street(400, 300, rnd)
	car(day, b, rgb{128, 128, 130}, rnd)
	if Greyscale(day) {
		t.Fatal("colour street seen as greyscale")
	}
	if r := Describe(day, b, vision.Car, false); r.Color != Grey {
		t.Errorf("grey car: %+v", r)
	}
}

func TestOvercastDayIsNotInfrared(t *testing.T) {
	// A dull scene: mostly grey road and walls, a few coloured cars.
	rnd := rand.New(rand.NewSource(4))
	img := vision.NewRGB(480, 270)
	fill(img, 0, 0, 480, 270, rgb{120, 120, 118}, 5, rnd)
	fill(img, 40, 150, 110, 200, rgb{180, 30, 30}, 6, rnd)
	fill(img, 200, 160, 270, 210, rgb{30, 60, 160}, 6, rnd)
	fill(img, 330, 140, 400, 190, rgb{230, 230, 230}, 6, rnd)
	fill(img, 0, 0, 480, 40, rgb{90, 110, 80}, 8, rnd)
	if Greyscale(img) {
		t.Fatal("overcast colour frame seen as infrared")
	}
}

func TestSmallAndMixedAreLowConfidence(t *testing.T) {
	rnd := rand.New(rand.NewSource(5))
	img := street(400, 300, rnd)
	// A tiny car: 16×12 px.
	b := vision.Box{X1: 100, Y1: 100, X2: 116, Y2: 112}
	car(img, b, rgb{190, 25, 30}, rnd)
	if r := Describe(img, b, vision.Car, false); r.Confidence == High {
		t.Errorf("tiny car: %+v", r)
	}
	// Stripes of four colours.
	b = vision.Box{X1: 200, Y1: 100, X2: 360, Y2: 220}
	cols := []rgb{{200, 20, 20}, {20, 150, 40}, {20, 50, 180}, {240, 200, 20}}
	for i := 0; i < 16; i++ {
		fill(img, 200+i*10, 100, 210+i*10, 220, cols[i%4], 4, rnd)
	}
	if r := Describe(img, b, vision.Car, false); r.Confidence == High {
		t.Errorf("striped car: %+v", r)
	}
}

func TestMotorbikeNeverHigh(t *testing.T) {
	rnd := rand.New(rand.NewSource(6))
	img := street(400, 300, rnd)
	b := vision.Box{X1: 100, Y1: 100, X2: 180, Y2: 260}
	fill(img, 100, 100, 180, 260, rgb{190, 25, 30}, 6, rnd)
	r := Describe(img, b, vision.Motorcycle, false)
	if r.Color != Red || r.Confidence != Medium {
		t.Errorf("motorbike: %+v", r)
	}
}

func TestPickerKeepsBestCrop(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	tr := track.New(track.Config{})
	p := NewPicker()
	t0 := time.Unix(1_700_000_000, 0)
	// A red car grows as it approaches; in frame 3 a white van covers most
	// of it (the van's box comes later, so the car keeps its best crop).
	var last []*track.Track
	for i := 0; i < 5; i++ {
		img := street(640, 360, rnd)
		s := float32(60 + 20*i)
		b := vision.Box{X1: 200, Y1: 150, X2: 200 + s, Y2: 150 + 0.75*s}
		car(img, b, rgb{190, 25, 30}, rnd)
		dets := []vision.Detection{{Box: b, Score: 0.9, Class: vision.Car}}
		if i == 4 {
			v := vision.Box{X1: 210, Y1: 140, X2: 400, Y2: 290}
			fill(img, 210, 140, 400, 290, rgb{240, 240, 240}, 5, rnd)
			dets = append(dets, vision.Detection{Box: v, Score: 0.9, Class: vision.Truck})
		}
		alive, _ := tr.Update(t0.Add(time.Duration(i)*200*time.Millisecond), dets)
		p.Update(img, alive)
		last = alive
	}
	if p.Len() == 0 {
		t.Fatal("nothing kept")
	}
	var carID uint64
	for _, a := range last {
		if a.Class() == vision.Car {
			carID = a.ID
		}
	}
	r, ok := p.Finish(carID, vision.Car)
	if !ok || r.Color != Red {
		t.Fatalf("car: %+v %v (the occluded frame was kept?)", r.Color, ok)
	}
	if len(r.Thumb) < 100 || r.Thumb[0] != 0xFF || r.Thumb[1] != 0xD8 {
		t.Errorf("thumb is not a JPEG (%d bytes)", len(r.Thumb))
	}
	if _, ok := p.Finish(carID, vision.Car); ok {
		t.Error("finished twice")
	}
	p.Drop(last)
	if p.Len() != 0 {
		t.Errorf("%d crops left after Drop", p.Len())
	}
}

func TestLower(t *testing.T) {
	if Lower(High, Low) != Low || Lower("", Medium) != Medium || Lower(Medium, "") != Medium || Lower(High, High) != High {
		t.Error("Lower")
	}
	if !Valid("grey") || !Valid("unknown") || Valid("silver") {
		t.Error("Valid")
	}
}

func BenchmarkDescribe(b *testing.B) {
	rnd := rand.New(rand.NewSource(1))
	img := street(192, 192, rnd)
	box := vision.Box{X1: 16, Y1: 16, X2: 176, Y2: 176}
	car(img, box, rgb{190, 25, 30}, rnd)
	for b.Loop() {
		Describe(img, box, vision.Car, false)
	}
}
