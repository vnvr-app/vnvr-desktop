package plate

import (
	"sort"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// A plate's background colour says what kind of vehicle it is in many
// countries (Vietnam: white private, yellow commercial service, blue state,
// red military). The colour is measured here; what it means is the user's
// plate classes (classes.go), so no country is built in.

// Plate background colours: a subset of package color's names.
var PlateColors = []color.Name{color.White, color.Yellow, color.Blue, color.Red, color.Green, color.Black}

// plateChroma is the chroma (after the frame's tint) from which a plate
// pixel counts as coloured: printed plate blue, red and yellow are far
// above it, white paint and black letters far below.
const plateChroma = 20

// yellowChroma is higher for yellow: a white plate under warm light (dusk,
// a car's rear lamps) is cream, chroma 27-32 on the 2026-12-21 Ho Chi Minh
// City clip, printed yellow plates 36-63 there.
const yellowChroma = 34

// colouredShare is the share of coloured pixels that makes the background
// coloured: on a coloured plate the background is most of the inside
// (letters are about a third), on a white one almost nothing is coloured.
const colouredShare = 0.3

// Background names the background colour of a plate crop, with the frame's
// tint taken out, and how sure it is (0..1). The border is left out: many
// plates have a dark frame.
func Background(crop *vision.RGB, t color.Tint) (color.Name, float64) {
	if crop == nil || crop.W < 8 || crop.H < 6 {
		return color.Unknown, 0
	}
	x0, x1 := crop.W/10, crop.W-crop.W/10
	y0, y1 := crop.H*15/100, crop.H-crop.H*15/100
	var ls []float32
	hues := map[color.Name]int{}
	n, coloured := 0, 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := (y*crop.W + x) * 3
			c := color.ToLab(crop.Pix[i], crop.Pix[i+1], crop.Pix[i+2])
			c.A, c.B = c.A-t.A, c.B-t.B
			n++
			ls = append(ls, c.L)
			if c.Chroma() < plateChroma || c.L < 15 {
				continue
			}
			h := plateHue(c.Hue())
			if h == color.Yellow && c.Chroma() < yellowChroma {
				continue
			}
			coloured++
			hues[h]++
		}
	}
	if n == 0 {
		return color.Unknown, 0
	}
	if share := float64(coloured) / float64(n); share >= colouredShare {
		best, bn := color.Unknown, 0
		for h, k := range hues {
			if k > bn {
				best, bn = h, k
			}
		}
		// Sure when the coloured part is clearly the background and one
		// hue holds it.
		return best, min(1, share/0.55) * float64(bn) / float64(coloured)
	}
	sort.Slice(ls, func(i, j int) bool { return ls[i] < ls[j] })
	// The background is the lighter majority on a white plate, the darker
	// one on a black plate (white letters): look at the 70th percentile.
	switch l := ls[len(ls)*7/10]; {
	case l >= 55:
		return color.White, min(1, float64(l-40)/40)
	case l < 30:
		return color.Black, 0.5
	}
	return color.White, 0.3 // a dim white plate (dusk, shade)
}

// plateHue names a coloured plate pixel by its Lab hue.
func plateHue(h float32) color.Name {
	switch {
	case h >= 330 || h < 50:
		return color.Red
	case h < 115:
		return color.Yellow
	case h < 200:
		return color.Green
	case h < 320:
		return color.Blue
	}
	return color.Red
}

// colourVote adds up a track's plate colours, weighted.
type colourVote map[color.Name]float64

func (v colourVote) add(n color.Name, w float64) {
	if n != color.Unknown && w > 0 {
		v[n] += w
	}
}

// result is the winner and its share of the votes ("unknown", 0 when none).
func (v colourVote) result() (color.Name, float64) {
	best, bw, total := color.Unknown, 0.0, 0.0
	for n, w := range v {
		total += w
		if w > bw {
			best, bw = n, w
		}
	}
	if total == 0 {
		return color.Unknown, 0
	}
	return best, bw / total
}
