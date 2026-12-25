package plate

import (
	"math"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Text that the camera or the recorder prints on the picture (its name, an
// address, the clock) looks like a plate to the detector when a vehicle
// passes behind it. It is told from a plate by its pixels: the letters stay
// exactly the same at the same place while the picture between them changes,
// because one sees through to what passes behind. Two vehicles stopping at
// the same place at a gate have different plates, and between the letters of
// a parked car's plate nothing changes. Text on a solid bar is not told
// apart.

// Measured on 11 street videos:
// none of 2,207 pairs of real plates found at one place is both this alike
// and this changed.
const (
	// textAlike is the least likeness (correlation of the edges) of the
	// same printed text in two frames, to call it printed; stillAlike the
	// least to say a known text is still there.
	textAlike  = 0.8
	stillAlike = 0.6
	// behindChanged is the least mean change of grey level between the
	// letters that says something else is behind them now.
	behindChanged = 20
	// flatEdge is the edge strength below which a pixel is between letters.
	flatEdge = 40
	// maxSightings is how many plates found are kept to compare with, and
	// maxPrinted how many printed texts a channel can have.
	maxSightings = 32
	maxPrinted   = 8
)

// sighting is where a plate was found, with the grey picture of the place.
type sighting struct {
	box    vision.Box
	pic    *greyPic
	x0, y0 int // of pic in the frame
}

type greyPic struct {
	w, h int
	pix  []uint8
}

func (g *greyPic) at(x, y int) int { return int(g.pix[y*g.w+x]) }

func (g *greyPic) edge(x, y int) float64 {
	dx, dy := g.at(x+1, y)-g.at(x-1, y), g.at(x, y+1)-g.at(x, y-1)
	return math.Hypot(float64(dx), float64(dy))
}

// see takes the picture of box and a pixel around it.
func see(img *vision.RGB, box vision.Box) *sighting {
	x0, y0 := max(int(box.X1)-1, 0), max(int(box.Y1)-1, 0)
	c := Crop(img, vision.Box{X1: float32(x0), Y1: float32(y0), X2: box.X2 + 1, Y2: box.Y2 + 1})
	if c == nil {
		return nil
	}
	g := &greyPic{w: c.W, h: c.H, pix: make([]uint8, c.W*c.H)}
	for i := range g.pix {
		p := c.Pix[i*3:]
		g.pix[i] = uint8((299*int(p[0]) + 587*int(p[1]) + 114*int(p[2])) / 1000)
	}
	return &sighting{box: box, pic: g, x0: x0, y0: y0}
}

// compare returns how alike the edges of a and b are where both lie (-1..1),
// and how much the picture between the edges differs (mean grey levels). ok is
// false when too little is shared.
func (a *sighting) compare(b *sighting) (alike, behind float64, ok bool) {
	x0, y0 := max(a.x0, b.x0)+1, max(a.y0, b.y0)+1
	x1, y1 := min(a.x0+a.pic.w, b.x0+b.pic.w)-1, min(a.y0+a.pic.h, b.y0+b.pic.h)-1
	var n, sa, sb, saa, sbb, sab, m, diff float64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			ea, eb := a.pic.edge(x-a.x0, y-a.y0), b.pic.edge(x-b.x0, y-b.y0)
			n++
			sa, sb, saa, sbb, sab = sa+ea, sb+eb, saa+ea*ea, sbb+eb*eb, sab+ea*eb
			if ea < flatEdge && eb < flatEdge {
				m++
				diff += math.Abs(float64(a.pic.at(x-a.x0, y-a.y0) - b.pic.at(x-b.x0, y-b.y0)))
			}
		}
	}
	va, vb := saa*n-sa*sa, sbb*n-sb*sb
	if n < 64 || m < 32 || va <= 0 || vb <= 0 {
		return 0, 0, false
	}
	return (sab*n - sa*sb) / math.Sqrt(va*vb), diff / m, true
}

// samePlace reports whether a and b cover the same spot of the frame: one
// lies mostly inside the other (text cut by the vehicle's box is found
// smaller than the whole text).
func samePlace(a, b vision.Box) bool {
	in := vision.Box{X1: max(a.X1, b.X1), Y1: max(a.Y1, b.Y1), X2: min(a.X2, b.X2), Y2: min(a.Y2, b.Y2)}
	if in.X2 <= in.X1 || in.Y2 <= in.Y1 {
		return false
	}
	return in.Area() >= 0.6*min(a.Area(), b.Area())
}

// printedText knows the texts printed on one channel's picture.
type printedText struct {
	seen  []*sighting // the last plates found, oldest first
	texts []*sighting
}

// here returns the printed texts that are on img now: one that the user
// removed or moved is no longer skipped.
func (p *printedText) here(img *vision.RGB) []vision.Box {
	var out []vision.Box
	for _, t := range p.texts {
		if s := see(img, t.box); s != nil {
			if alike, _, ok := t.compare(s); ok && alike >= stillAlike {
				out = append(out, t.box)
			}
		}
	}
	return out
}

// check reports whether the plate found at box is printed text, comparing
// it with the plates found before.
func (p *printedText) check(img *vision.RGB, box vision.Box) bool {
	now := see(img, box)
	if now == nil {
		return false
	}
	for _, s := range p.seen {
		if !samePlace(s.box, box) {
			continue
		}
		alike, behind, ok := s.compare(now)
		if ok && alike >= textAlike && behind >= behindChanged {
			p.add(s, now)
			return true
		}
	}
	if p.seen = append(p.seen, now); len(p.seen) > maxSightings {
		p.seen = p.seen[1:]
	}
	return false
}

// add keeps the larger of two pictures of a text (the smaller one was cut).
func (p *printedText) add(a, b *sighting) {
	if b.box.Area() > a.box.Area() {
		a = b
	}
	for i, t := range p.texts {
		if samePlace(t.box, a.box) {
			if a.box.Area() > t.box.Area() {
				p.texts[i] = a
			}
			return
		}
	}
	if p.texts = append(p.texts, a); len(p.texts) > maxPrinted {
		p.texts = p.texts[1:]
	}
}
