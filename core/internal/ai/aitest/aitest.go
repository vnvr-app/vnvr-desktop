// Package aitest makes synthetic video for AI tests: no camera image is ever
// part of the repository. A "scene" is a dark frame with bright rectangles,
// and Detector finds those rectangles the way YOLOX would find objects.
package aitest

import (
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Object is a rectangle drawn on a frame. Tall ones are detected as people,
// wide ones as cars.
type Object struct {
	Box   vision.Box
	Level byte // brightness; Detector scores it Level/255
}

// Frame draws objects on a w x h dark background with a little texture, so
// sharpness is never zero.
func Frame(w, h int, objs ...Object) *vision.RGB {
	img := vision.NewRGB(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 3
			v := byte(20 + (x*7+y*13)%16)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = v, v, v
		}
	}
	for _, o := range objs {
		for y := max(0, int(o.Box.Y1)); y < min(h, int(o.Box.Y2)); y++ {
			for x := max(0, int(o.Box.X1)); x < min(w, int(o.Box.X2)); x++ {
				i := (y*w + x) * 3
				v := o.Level
				if (x/4+y/4)%2 == 0 { // checker texture
					v -= 20
				}
				img.Pix[i], img.Pix[i+1], img.Pix[i+2] = v, v, v
			}
		}
	}
	return img
}

// Detector finds connected bright regions (> 100) by scanning rows; it is
// good enough for well separated rectangles.
type Detector struct{}

func (Detector) Detect(img *vision.RGB) ([]vision.Detection, error) {
	w, h := img.W, img.H
	seen := make([]bool, w*h)
	var out []vision.Detection
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if seen[y*w+x] || img.Pix[(y*w+x)*3] <= 100 {
				continue
			}
			// Flood fill (4-neighbour) to find the region's bounds.
			x0, y0, x1, y1 := x, y, x, y
			var sum, n int
			stack := [][2]int{{x, y}}
			seen[y*w+x] = true
			for len(stack) > 0 {
				p := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				px, py := p[0], p[1]
				sum += int(img.Pix[(py*w+px)*3])
				n++
				x0, y0, x1, y1 = min(x0, px), min(y0, py), max(x1, px), max(y1, py)
				for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					qx, qy := px+d[0], py+d[1]
					if qx < 0 || qy < 0 || qx >= w || qy >= h || seen[qy*w+qx] || img.Pix[(qy*w+qx)*3] <= 100 {
						continue
					}
					seen[qy*w+qx] = true
					stack = append(stack, [2]int{qx, qy})
				}
			}
			if n < 20 {
				continue
			}
			b := vision.Box{X1: float32(x0), Y1: float32(y0), X2: float32(x1 + 1), Y2: float32(y1 + 1)}
			c := vision.Person
			if b.W() > b.H() {
				c = vision.Car
			}
			// Score from the brightest level used (texture subtracts 20).
			out = append(out, vision.Detection{Box: b, Score: min(1, float32(sum/n+10)/255), Class: c})
		}
	}
	return out, nil
}
