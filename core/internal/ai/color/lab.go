package color

import "math"

// lin turns an sRGB byte into linear light.
var lin = func() (t [256]float32) {
	for i := range t {
		c := float64(i) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		t[i] = float32(c)
	}
	return t
}()

// Lab is a CIELAB colour (D65): L 0..100, a and b about -128..127.
type Lab struct{ L, A, B float32 }

// ToLab converts an sRGB pixel.
func ToLab(r, g, b byte) Lab {
	rl, gl, bl := lin[r], lin[g], lin[b]
	x := (0.4124*rl + 0.3576*gl + 0.1805*bl) / 0.95047
	y := 0.2126*rl + 0.7152*gl + 0.0722*bl
	z := (0.0193*rl + 0.1192*gl + 0.9505*bl) / 1.08883
	fx, fy, fz := labF(x), labF(y), labF(z)
	return Lab{L: 116*fy - 16, A: 500 * (fx - fy), B: 200 * (fy - fz)}
}

func labF(t float32) float32 {
	if t > 0.008856 {
		return float32(math.Cbrt(float64(t)))
	}
	return 7.787*t + 16.0/116
}

// Chroma is the colourfulness, 0 for greys.
func (c Lab) Chroma() float32 { return float32(math.Hypot(float64(c.A), float64(c.B))) }

// Hue is the hue angle in degrees, 0..360.
func (c Lab) Hue() float32 {
	h := math.Atan2(float64(c.B), float64(c.A)) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return float32(h)
}

func (c Lab) dist2(d Lab, wl float32) float32 {
	dl, da, db := (c.L-d.L)*wl, c.A-d.A, c.B-d.B
	return dl*dl + da*da + db*db
}
