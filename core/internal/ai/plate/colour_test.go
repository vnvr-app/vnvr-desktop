package plate

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// fakePlate draws a plate: a dark border, the background and letter
// strokes (a third of the inside).
func fakePlate(bg, ink [3]byte) *vision.RGB {
	img := vision.NewRGB(120, 60)
	for y := 0; y < img.H; y++ {
		for x := 0; x < img.W; x++ {
			c := bg
			switch {
			case x < 4 || y < 4 || x >= img.W-4 || y >= img.H-4:
				c = [3]byte{20, 20, 20}
			case (x/6)%3 == 0 && y > 15 && y < 45:
				c = ink
			}
			i := (y*img.W + x) * 3
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = c[0], c[1], c[2]
		}
	}
	return img
}

func TestPlateBackground(t *testing.T) {
	black, white := [3]byte{25, 25, 25}, [3]byte{240, 240, 240}
	for _, c := range []struct {
		name   string
		bg     [3]byte
		ink    [3]byte
		tint   color.Tint
		want   color.Name
		strong bool
	}{
		{"white private", [3]byte{235, 235, 230}, black, color.Tint{}, color.White, true},
		{"yellow service", [3]byte{240, 200, 30}, black, color.Tint{}, color.Yellow, true},
		{"blue state", [3]byte{30, 70, 170}, white, color.Tint{}, color.Blue, true},
		{"red military", [3]byte{190, 30, 30}, white, color.Tint{}, color.Red, true},
		{"cream white under warm light", [3]byte{235, 220, 185}, black, color.Tint{}, color.White, false},
		// A white plate in a frame with a yellow cast stays white once the
		// frame's tint is taken out.
		{"white in a yellow frame", [3]byte{240, 225, 160}, black, color.Tint{A: 0, B: 28}, color.White, false},
		{"black plate", [3]byte{30, 30, 30}, white, color.Tint{}, color.Black, false},
	} {
		got, conf := Background(fakePlate(c.bg, c.ink), c.tint)
		if got != c.want || (c.strong && conf < 0.7) {
			t.Errorf("%s: %s %.2f, want %s", c.name, got, conf, c.want)
		}
	}
	if got, _ := Background(vision.NewRGB(4, 4), color.Tint{}); got != color.Unknown {
		t.Errorf("tiny crop: %s", got)
	}
}

func TestColourVote(t *testing.T) {
	v := colourVote{}
	if n, s := v.result(); n != color.Unknown || s != 0 {
		t.Fatalf("empty: %s %v", n, s)
	}
	v.add(color.Yellow, 0.9)
	v.add(color.White, 0.3)
	v.add(color.Unknown, 5)
	if n, s := v.result(); n != color.Yellow || s < 0.74 || s > 0.76 {
		t.Fatalf("got %s %v", n, s)
	}
}
