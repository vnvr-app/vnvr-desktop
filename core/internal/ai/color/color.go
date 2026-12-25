// Package color names the colour of a vehicle's body and of a person's upper
// and lower clothes, without a model.
//
// The pixels of a part of the box are clustered in CIELAB (k-means), each
// cluster is given one of ten names, and the name covering most of the part
// wins. A frame with almost no colour anywhere (a camera in infrared at
// night) gives Unknown: a grey picture says nothing about the paint.
package color

import (
	"sort"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Name is a colour name as stored and searched.
type Name string

// The ten names and Unknown.
const (
	Unknown Name = "unknown"
	Black   Name = "black"
	White   Name = "white"
	Grey    Name = "grey" // grey and silver
	Red     Name = "red"
	Orange  Name = "orange"
	Yellow  Name = "yellow"
	Green   Name = "green"
	Blue    Name = "blue"
	Brown   Name = "brown"  // brown and beige
	Purple  Name = "purple" // pink and purple
)

// Names are the ten names, in the order the UI shows them.
var Names = []Name{White, Black, Grey, Red, Orange, Yellow, Green, Blue, Brown, Purple}

// Valid reports whether n is one of the ten names or Unknown.
func Valid(n string) bool {
	if Name(n) == Unknown {
		return true
	}
	for _, x := range Names {
		if string(x) == n {
			return true
		}
	}
	return false
}

// Confidence levels.
const (
	High   = "high"
	Medium = "medium"
	Low    = "low"
)

// Rank orders confidence levels: low 1, medium 2, high 3, others 0.
func Rank(c string) int {
	switch c {
	case High:
		return 3
	case Medium:
		return 2
	case Low:
		return 1
	}
	return 0
}

// Lower returns the lower of two levels ("" counts as unset).
func Lower(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "" || Rank(a) <= Rank(b):
		return a
	}
	return b
}

// NameOf names one colour.
func NameOf(c Lab) Name {
	ch, l := c.Chroma(), c.L
	// Very dark paint has little room for chroma: navy and dark green
	// cars look black on camera, and people call them so.
	if l < 22 && ch < 18 {
		return Black
	}
	if ch < achroma(l) {
		switch {
		case l < 32:
			return Black
		case l >= 72:
			return White
		}
		return Grey
	}
	h := c.Hue()
	switch {
	case h >= 345 || h < 22:
		if l >= 62 && ch < 45 {
			return Purple // pink
		}
		return Red
	case h < 52:
		if l < 38 && ch < 32 {
			return Brown
		}
		return Red
	case h < 82:
		if l >= 55 && ch >= 40 {
			return Orange
		}
		return Brown
	case h < 112:
		if l >= 58 && ch >= 35 {
			return Yellow
		}
		if l >= 58 {
			return Brown // beige, khaki
		}
		return Green // olive
	case h < 195:
		return Green
	case h < 318:
		return Blue
	}
	return Purple
}

// achroma is the chroma below which a colour of lightness l is a grey.
func achroma(l float32) float32 {
	switch {
	case l < 30:
		return 9
	case l > 80:
		return 9
	}
	return 11
}

// Part is a part of a box, in fractions of its width and height.
type Part struct{ X0, Y0, X1, Y1 float32 }

// The parts of the colour check.
var (
	// Body is the middle of a car, bus or truck: away from the road, the
	// roof edge and the background at the sides.
	Body = Part{0.2, 0.3, 0.8, 0.8}
	// TwoWheeler is the lower middle of a motorbike or bicycle box, below
	// the rider's body.
	TwoWheeler = Part{0.25, 0.55, 0.75, 0.9}
	// UpperBody and LowerBody are a person's clothes: 15–50% and 55–90% of the
	// height, the middle half of the width.
	UpperBody = Part{0.25, 0.15, 0.75, 0.5}
	LowerBody = Part{0.3, 0.55, 0.7, 0.9}
)

// Region is the colour of one part.
type Region struct {
	Name  Name
	Share float32 // of the part's pixels in clusters of that name
	Side  int     // the part's smaller side in pixels
}

// Confidence rates a region: a large part mostly of one colour is high.
func (r Region) Confidence() string {
	switch {
	case r.Name == Unknown:
		return Low
	case r.Share >= 0.55 && r.Side >= 16:
		return High
	case r.Share >= 0.4 && r.Side >= 8:
		return Medium
	}
	return Low
}

// maxSamples bounds the pixels one part is clustered from.
const maxSamples = 48

// Analyse names the colour of part p of box b (pixels of img). Vehicle
// bodies ignore glass and shadow when another colour covers a good share.
func Analyse(img *vision.RGB, b vision.Box, p Part, vehicle bool) Region {
	x0 := int(b.X1 + p.X0*b.W())
	x1 := int(b.X1 + p.X1*b.W())
	y0 := int(b.Y1 + p.Y0*b.H())
	y1 := int(b.Y1 + p.Y1*b.H())
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, img.W), min(y1, img.H)
	w, h := x1-x0, y1-y0
	if w < 2 || h < 2 {
		return Region{Name: Unknown}
	}
	step := max(1, max(w, h)/maxSamples)
	px := make([]Lab, 0, (w/step+1)*(h/step+1))
	for y := y0; y < y1; y += step {
		for x := x0; x < x1; x += step {
			i := (y*img.W + x) * 3
			px = append(px, ToLab(img.Pix[i], img.Pix[i+1], img.Pix[i+2]))
		}
	}
	r := name(px, vehicle)
	r.Side = min(w, h)
	return r
}

// Shade thresholds of a car's body with no colour (measured 2026-12-20 on
// 76 hand-labelled cars): it is black
// when its median lightness is RoadBlack below the road around it, white
// when its bright parts (90th percentile) are RoadWhite above the road and
// at least WhiteL, grey otherwise. The road is the reference because the
// light changes between scenes (overcast, haze, sun) and the road with it;
// the largest cluster alone is glass and shadow as often as paint.
const (
	RoadBlack = -15
	RoadWhite = 15
	WhiteL    = 60
	// ChromaShare is the share of a coloured name that beats grey glass
	// and shadow: a faded taxi is still yellow.
	ChromaShare = 0.2
)

// AnalyseBody names the body colour of a car, bus or truck in box b. Unlike
// Analyse it judges black, white and grey against the road around the box.
func AnalyseBody(img *vision.RGB, b vision.Box) Region {
	p := Body
	x0, x1 := max(int(b.X1+p.X0*b.W()), 0), min(int(b.X1+p.X1*b.W()), img.W)
	y0, y1 := max(int(b.Y1+p.Y0*b.H()), 0), min(int(b.Y1+p.Y1*b.H()), img.H)
	w, h := x1-x0, y1-y0
	if w < 2 || h < 2 {
		return Region{Name: Unknown}
	}
	step := max(1, max(w, h)/maxSamples)
	var px []Lab
	for y := y0; y < y1; y += step {
		for x := x0; x < x1; x += step {
			i := (y*img.W + x) * 3
			px = append(px, ToLab(img.Pix[i], img.Pix[i+1], img.Pix[i+2]))
		}
	}
	all := shares(px)
	r := Region{Name: all[0].n, Share: all[0].s, Side: min(w, h)}
	if !all[0].n.achromatic() {
		return r
	}
	grey := float32(0)
	for _, x := range all {
		if !x.n.achromatic() {
			if x.s >= ChromaShare {
				return Region{Name: x.n, Share: x.s, Side: r.Side}
			}
			continue
		}
		grey += x.s
	}
	road, ok := roadL(img, b)
	if !ok {
		return name(px, true) // the box fills the picture: no road to compare
	}
	ls := make([]float32, len(px))
	for i, c := range px {
		ls[i] = c.L
	}
	sort.Slice(ls, func(i, j int) bool { return ls[i] < ls[j] })
	l50, l90 := ls[len(ls)/2], ls[len(ls)*9/10]
	r.Share = grey
	switch {
	case l50-road < RoadBlack:
		r.Name = Black
	case l90-road >= RoadWhite && l90 >= WhiteL:
		r.Name = White
	default:
		r.Name = Grey
	}
	// Near a threshold white and silver are a coin toss: say so.
	if abs(l90-road-RoadWhite) < 8 || abs(l90-WhiteL) < 6 || abs(l50-road-RoadBlack) < 5 {
		r.Share = min(r.Share, 0.5)
	}
	return r
}

func (n Name) achromatic() bool { return n == Black || n == White || n == Grey }

func abs(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

// roadL is the median lightness of a band around b (a tenth of its size on
// each side): mostly the road under and beside a vehicle.
func roadL(img *vision.RGB, b vision.Box) (float32, bool) {
	mx, my := 0.1*b.W(), 0.1*b.H()
	ox0, oy0 := max(int(b.X1-mx), 0), max(int(b.Y1-my), 0)
	ox1, oy1 := min(int(b.X2+mx+0.5), img.W), min(int(b.Y2+my+0.5), img.H)
	step := max(1, max(ox1-ox0, oy1-oy0)/96)
	var ls []float32
	for y := oy0; y < oy1; y += step {
		for x := ox0; x < ox1; x += step {
			if float32(x) >= b.X1 && float32(x) < b.X2 && float32(y) >= b.Y1 && float32(y) < b.Y2 {
				continue
			}
			i := (y*img.W + x) * 3
			ls = append(ls, ToLab(img.Pix[i], img.Pix[i+1], img.Pix[i+2]).L)
		}
	}
	if len(ls) < 8 {
		return 0, false
	}
	return median(ls), true
}

type nameShare struct {
	n Name
	s float32
}

// shares clusters the pixels and adds up the share of each name, largest
// first.
func shares(px []Lab) []nameShare {
	cs := kmeans(px, 4, 8)
	m := map[Name]float32{}
	for _, c := range cs {
		m[NameOf(c.centre)] += float32(c.n) / float32(len(px))
	}
	var all []nameShare
	for n, s := range m {
		all = append(all, nameShare{n, s})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].s != all[j].s {
			return all[i].s > all[j].s
		}
		return all[i].n < all[j].n
	})
	return all
}

// name picks the name that covers most of the pixels.
func name(px []Lab, vehicle bool) Region {
	all := shares(px)
	best := all[0]
	// Windows, tyres and the shadow under a car are black whatever the
	// paint: a coloured share of a quarter or more is the paint.
	if vehicle && best.n == Black && best.s < 0.6 && len(all) > 1 && all[1].s >= 0.25 {
		best = all[1]
	}
	return Region{Name: best.n, Share: best.s}
}

type cluster struct {
	centre Lab
	n      int
}

// kmeans clusters px into at most k groups. Lightness weighs half, so
// shading on one panel stays one cluster. Seeds are spread over lightness,
// so the result does not depend on chance.
func kmeans(px []Lab, k, iters int) []cluster {
	const wl = 0.5
	if len(px) < k {
		k = len(px)
	}
	sorted := make([]Lab, len(px))
	copy(sorted, px)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].L < sorted[j].L })
	cs := make([]cluster, k)
	for i := range cs {
		cs[i].centre = sorted[(2*i+1)*len(sorted)/(2*k)]
	}
	assign := make([]int, len(px))
	for it := 0; it < iters; it++ {
		var sum [8]struct{ l, a, b float32 }
		for i := range cs {
			cs[i].n = 0
		}
		changed := false
		for j, p := range px {
			bi, bd := 0, float32(-1)
			for i, c := range cs {
				if d := p.dist2(c.centre, wl); bd < 0 || d < bd {
					bi, bd = i, d
				}
			}
			if assign[j] != bi {
				assign[j], changed = bi, true
			}
			cs[bi].n++
			sum[bi].l += p.L
			sum[bi].a += p.A
			sum[bi].b += p.B
		}
		for i := range cs {
			if n := float32(cs[i].n); n > 0 {
				cs[i].centre = Lab{sum[i].l / n, sum[i].a / n, sum[i].b / n}
			}
		}
		if !changed && it > 0 {
			break
		}
	}
	out := cs[:0]
	for _, c := range cs {
		if c.n > 0 {
			out = append(out, c)
		}
	}
	return out
}

// IRChroma is the chroma under which 99% of a frame's pixels must lie for
// the frame to count as infrared, after taking out the frame's own tint
// (some cameras give night pictures a faint green or purple cast). Measured
// 2026-12-20: hazy and overcast daylight streets 8.1 or more (one taxi or
// sign is enough), greyscale video through H.264 at most 3.9 (with noise).
const IRChroma = 6

// Greyscale reports whether a frame has almost no colour anywhere: a camera
// in infrared mode at night. Colours named from such a frame are noise.
func Greyscale(img *vision.RGB) bool {
	_, grey := FrameTint(img)
	return grey
}

// Tint is a frame's own colour cast in Lab a and b (its median pixel):
// taking it out of a part's pixels is a rough white balance.
type Tint struct{ A, B float32 }

// FrameTint measures img's cast, and whether the frame is greyscale
// (infrared; see IRChroma).
func FrameTint(img *vision.RGB) (Tint, bool) {
	const grid = 48
	if img.W < 2 || img.H < 2 {
		return Tint{}, true
	}
	px := make([]Lab, 0, grid*grid)
	for gy := 0; gy < grid; gy++ {
		y := (2*gy + 1) * img.H / (2 * grid)
		for gx := 0; gx < grid; gx++ {
			x := (2*gx + 1) * img.W / (2 * grid)
			i := (y*img.W + x) * 3
			px = append(px, ToLab(img.Pix[i], img.Pix[i+1], img.Pix[i+2]))
		}
	}
	as := make([]float32, len(px))
	bs := make([]float32, len(px))
	for i, p := range px {
		as[i], bs[i] = p.A, p.B
	}
	t := Tint{median(as), median(bs)}
	ch := make([]float32, len(px))
	for i, p := range px {
		ch[i] = Lab{0, p.A - t.A, p.B - t.B}.Chroma()
	}
	sort.Slice(ch, func(i, j int) bool { return ch[i] < ch[j] })
	return t, ch[len(ch)*99/100] < IRChroma
}

func median(v []float32) float32 {
	s := make([]float32, len(v))
	copy(s, v)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

// Near returns the names a vehicle's paint of colour n is often mistaken
// for at camera resolution: white and silver (grey) cannot be told apart on
// a 30–60 px car, so a search for
// one also finds the other, marked as near.
func Near(n Name) []Name {
	switch n {
	case White:
		return []Name{Grey}
	case Grey:
		return []Name{White}
	}
	return nil
}
