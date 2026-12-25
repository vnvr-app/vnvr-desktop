package pipeline

import (
	"math"
	"sort"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Region is part of a frame, in fractions of its width and height.
type Region struct{ X1, Y1, X2, Y2 float64 }

// Grid returns cols x rows regions covering the frame, each overlapping its
// neighbours by overlap of its own size.
func Grid(cols, rows int, overlap float64) []Region {
	var out []Region
	w := 1 / (float64(cols) - overlap*float64(cols-1))
	h := 1 / (float64(rows) - overlap*float64(rows-1))
	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			x := float64(c) * w * (1 - overlap)
			y := float64(r) * h * (1 - overlap)
			out = append(out, Region{x, y, math.Min(1, x+w), math.Min(1, y+h)})
		}
	}
	return out
}

// LineRegion is the part of a w x h frame a counting line needs: the
// lines' bounding box with a band above and below (vehicles are counted by
// their bottom edge, so the band above is larger), widened towards a square
// so the detector's square input is not wasted on padding. ok is false when
// the region would be most of the frame anyway.
func LineRegion(lines []zone.Zone, w, h int) (r Region, ok bool) {
	r = Region{1, 1, 0, 0}
	for _, l := range lines {
		for _, p := range l.Points {
			r.X1, r.Y1 = math.Min(r.X1, p.X), math.Min(r.Y1, p.Y)
			r.X2, r.Y2 = math.Max(r.X2, p.X), math.Max(r.Y2, p.Y)
		}
	}
	if r.X2 < r.X1 || w <= 0 || h <= 0 {
		return Region{}, false
	}
	r.X1, r.X2 = r.X1-0.05, r.X2+0.05
	r.Y1, r.Y2 = r.Y1-0.25, r.Y2+0.12
	// Towards a square, in pixels.
	pw, ph := (r.X2-r.X1)*float64(w), (r.Y2-r.Y1)*float64(h)
	if pw < ph {
		grow := (ph - pw) / float64(w) / 2
		r.X1, r.X2 = r.X1-grow, r.X2+grow
	} else {
		grow := (pw - ph) / float64(h) / 2
		r.Y1, r.Y2 = r.Y1-grow, r.Y2+grow
	}
	r = r.clamp()
	return r, (r.X2-r.X1)*(r.Y2-r.Y1) < 0.7
}

// clamp keeps r inside the frame, sliding it back in before cutting it.
func (r Region) clamp() Region {
	if r.X1 < 0 {
		r.X2, r.X1 = math.Min(1, r.X2-r.X1), 0
	}
	if r.X2 > 1 {
		r.X1, r.X2 = math.Max(0, r.X1-(r.X2-1)), 1
	}
	if r.Y1 < 0 {
		r.Y2, r.Y1 = math.Min(1, r.Y2-r.Y1), 0
	}
	if r.Y2 > 1 {
		r.Y1, r.Y2 = math.Max(0, r.Y1-(r.Y2-1)), 1
	}
	return r
}

// Tiled runs a detector on regions of each frame, and on the whole frame
// when Whole is set, and merges what they find. A region sees its objects at
// a larger scale than the whole frame does: far motorbikes a 416-pixel model
// misses in a whole 16:9 frame are found in a region around a counting line.
type Tiled struct {
	Inner   Detector
	Regions []Region
	Whole   bool
	// Lines, when set, replace Regions with LineRegion of the first frame.
	Lines []zone.Zone

	bufs []*vision.RGB
}

// Detect implements Detector.
func (t *Tiled) Detect(img *vision.RGB) ([]vision.Detection, error) {
	if t.Lines != nil {
		t.Regions = nil
		if r, ok := LineRegion(t.Lines, img.W, img.H); ok {
			t.Regions = []Region{r}
		}
		t.Lines = nil
	}
	if len(t.Regions) == 0 {
		return t.Inner.Detect(img)
	}
	var all []tiled
	if t.Whole {
		d, err := t.Inner.Detect(img)
		if err != nil {
			return nil, err
		}
		for _, x := range d {
			all = append(all, tiled{x, false})
		}
	}
	for i, r := range t.Regions {
		x0, y0 := int(r.X1*float64(img.W)), int(r.Y1*float64(img.H))
		x1, y1 := int(math.Ceil(r.X2*float64(img.W))), int(math.Ceil(r.Y2*float64(img.H)))
		x1, y1 = min(x1, img.W), min(y1, img.H)
		if x1-x0 < 8 || y1-y0 < 8 {
			continue
		}
		for len(t.bufs) <= i {
			t.bufs = append(t.bufs, nil)
		}
		t.bufs[i] = crop(img, x0, y0, x1, y1, t.bufs[i])
		d, err := t.Inner.Detect(t.bufs[i])
		if err != nil {
			return nil, err
		}
		const edge = 3 // pixels: a box this close to a cut edge was cut
		for _, x := range d {
			cut := (x0 > 0 && x.Box.X1 <= edge) || (y0 > 0 && x.Box.Y1 <= edge) ||
				(x1 < img.W && x.Box.X2 >= float32(x1-x0-edge)) || (y1 < img.H && x.Box.Y2 >= float32(y1-y0-edge))
			x.Box = vision.Box{X1: x.Box.X1 + float32(x0), Y1: x.Box.Y1 + float32(y0), X2: x.Box.X2 + float32(x0), Y2: x.Box.Y2 + float32(y0)}
			all = append(all, tiled{x, cut})
		}
	}
	return merge(all), nil
}

type tiled struct {
	d   vision.Detection
	cut bool // touches a cut edge of its region: probably part of an object
}

// merge keeps the best box of every object found more than once: boxes
// overlapping by IoU 0.45 (vision.NMS), and a box cut by a region's edge
// that lies mostly inside a whole box.
func merge(all []tiled) []vision.Detection {
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].cut != all[j].cut {
			return !all[i].cut // whole boxes first
		}
		return all[i].d.Score > all[j].d.Score
	})
	var keep []vision.Detection
	for _, x := range all {
		dup := false
		for _, k := range keep {
			if vision.SameGroup(k.Class, x.d.Class) && (vision.IoU(k.Box, x.d.Box) > 0.45 || (x.cut && ios(k.Box, x.d.Box) > 0.6)) {
				dup = true
				break
			}
		}
		if !dup {
			keep = append(keep, x.d)
		}
	}
	return keep
}

// ios is the intersection of a and b over the smaller of the two.
func ios(a, b vision.Box) float32 {
	ix := max(0, min(a.X2, b.X2)-max(a.X1, b.X1))
	iy := max(0, min(a.Y2, b.Y2)-max(a.Y1, b.Y1))
	s := min(a.Area(), b.Area())
	if s <= 0 {
		return 0
	}
	return ix * iy / s
}

func crop(img *vision.RGB, x0, y0, x1, y1 int, dst *vision.RGB) *vision.RGB {
	w, h := x1-x0, y1-y0
	if dst == nil || dst.W != w || dst.H != h {
		dst = vision.NewRGB(w, h)
	}
	for y := 0; y < h; y++ {
		copy(dst.Pix[y*w*3:(y+1)*w*3], img.Pix[((y0+y)*img.W+x0)*3:((y0+y)*img.W+x1)*3])
	}
	return dst
}
