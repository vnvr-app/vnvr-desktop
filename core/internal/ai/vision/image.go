// Package vision holds the image handling of vnvr-ai: decoded frames and the
// YOLOX pre/post-processing. It does not depend on ONNX Runtime: models are
// reached through the Model interface.
package vision

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
	"strconv"
)

// RGB is an 8-bit RGB image, rows top to bottom, 3 bytes per pixel.
type RGB struct {
	W, H int
	Pix  []byte
}

// NewRGB returns a black image.
func NewRGB(w, h int) *RGB { return &RGB{W: w, H: h, Pix: make([]byte, w*h*3)} }

// Clone copies the image.
func (m *RGB) Clone() *RGB {
	c := &RGB{W: m.W, H: m.H, Pix: make([]byte, len(m.Pix))}
	copy(c.Pix, m.Pix)
	return c
}

// image.Image, so the standard JPEG encoder can write it.
func (m *RGB) ColorModel() color.Model { return color.RGBAModel }
func (m *RGB) Bounds() image.Rectangle { return image.Rect(0, 0, m.W, m.H) }
func (m *RGB) At(x, y int) color.Color {
	i := (y*m.W + x) * 3
	return color.RGBA{m.Pix[i], m.Pix[i+1], m.Pix[i+2], 255}
}

// FromImage converts any image (tests, fixtures).
func FromImage(src image.Image) *RGB {
	b := src.Bounds()
	m := NewRGB(b.Dx(), b.Dy())
	for y := 0; y < m.H; y++ {
		for x := 0; x < m.W; x++ {
			r, g, bl, _ := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			i := (y*m.W + x) * 3
			m.Pix[i], m.Pix[i+1], m.Pix[i+2] = byte(r>>8), byte(g>>8), byte(bl>>8)
		}
	}
	return m
}

// JPEG encodes the image at quality q, scaled down so its long side is at
// most maxSide (0: no limit).
func (m *RGB) JPEG(q, maxSide int) ([]byte, error) {
	img := m
	if maxSide > 0 && max(m.W, m.H) > maxSide {
		r := float64(maxSide) / float64(max(m.W, m.H))
		img = m.Resize(max(1, int(float64(m.W)*r+0.5)), max(1, int(float64(m.H)*r+0.5)))
	}
	rgba := image.NewRGBA(image.Rect(0, 0, img.W, img.H))
	for i, j := 0, 0; i < len(img.Pix); i, j = i+3, j+4 {
		rgba.Pix[j], rgba.Pix[j+1], rgba.Pix[j+2], rgba.Pix[j+3] = img.Pix[i], img.Pix[i+1], img.Pix[i+2], 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgba, &jpeg.Options{Quality: q}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Resize scales the image with bilinear filtering.
func (m *RGB) Resize(w, h int) *RGB {
	out := NewRGB(w, h)
	sx := float64(m.W) / float64(w)
	sy := float64(m.H) / float64(h)
	for y := 0; y < h; y++ {
		fy := (float64(y)+0.5)*sy - 0.5
		y0 := int(math.Floor(fy))
		wy := fy - float64(y0)
		y1 := min(max(y0+1, 0), m.H-1)
		y0 = min(max(y0, 0), m.H-1)
		for x := 0; x < w; x++ {
			fx := (float64(x)+0.5)*sx - 0.5
			x0 := int(math.Floor(fx))
			wx := fx - float64(x0)
			x1 := min(max(x0+1, 0), m.W-1)
			x0 = min(max(x0, 0), m.W-1)
			o := (y*w + x) * 3
			a, b := (y0*m.W+x0)*3, (y0*m.W+x1)*3
			c, d := (y1*m.W+x0)*3, (y1*m.W+x1)*3
			for k := 0; k < 3; k++ {
				top := float64(m.Pix[a+k])*(1-wx) + float64(m.Pix[b+k])*wx
				bot := float64(m.Pix[c+k])*(1-wx) + float64(m.Pix[d+k])*wx
				out.Pix[o+k] = byte(top*(1-wy) + bot*wy + 0.5)
			}
		}
	}
	return out
}

// Sharpness is the variance of the Laplacian of the grey image inside r: a
// blurred picture has a low value.
func (m *RGB) Sharpness(r Box) float64 {
	x0, y0, x1, y1 := m.clip(r)
	if x1-x0 < 3 || y1-y0 < 3 {
		return 0
	}
	grey := func(x, y int) float64 {
		i := (y*m.W + x) * 3
		return 0.299*float64(m.Pix[i]) + 0.587*float64(m.Pix[i+1]) + 0.114*float64(m.Pix[i+2])
	}
	// Sample at most ~64x64 points so a big box costs the same as a small one.
	step := max(1, max(x1-x0, y1-y0)/64)
	var sum, sum2, n float64
	for y := y0 + 1; y < y1-1; y += step {
		for x := x0 + 1; x < x1-1; x += step {
			l := grey(x-1, y) + grey(x+1, y) + grey(x, y-1) + grey(x, y+1) - 4*grey(x, y)
			sum += l
			sum2 += l * l
			n++
		}
	}
	if n == 0 {
		return 0
	}
	mean := sum / n
	return sum2/n - mean*mean
}

// clip returns r as integer pixel bounds inside the image.
func (m *RGB) clip(r Box) (x0, y0, x1, y1 int) {
	x0 = min(max(int(math.Floor(float64(r.X1))), 0), m.W)
	y0 = min(max(int(math.Floor(float64(r.Y1))), 0), m.H)
	x1 = min(max(int(math.Ceil(float64(r.X2))), 0), m.W)
	y1 = min(max(int(math.Ceil(float64(r.Y2))), 0), m.H)
	return
}

// ---- PPM stream (ffmpeg -c:v ppm -f image2pipe) ----

// maxFrameSide bounds a frame's width and height (an 8K main stream is 7680).
const maxFrameSide = 8192

// PPMReader reads binary PPM (P6, maxval 255) images one after another.
type PPMReader struct {
	r *bufio.Reader
}

// NewPPMReader reads frames from r.
func NewPPMReader(r io.Reader) *PPMReader { return &PPMReader{r: bufio.NewReaderSize(r, 1<<20)} }

// Next returns the next frame, reusing dst's buffer when the size matches.
// It returns io.EOF at a clean end of stream.
func (p *PPMReader) Next(dst *RGB) (*RGB, error) {
	magic, err := p.token()
	if err != nil {
		return nil, err
	}
	if magic != "P6" {
		return nil, fmt.Errorf("ppm: bad magic %q", magic)
	}
	var v [3]int
	for i := range v {
		t, err := p.token()
		if err != nil {
			return nil, unexpected(err)
		}
		n, err := strconv.Atoi(t)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("ppm: bad header value %q", t)
		}
		v[i] = n
	}
	w, h, maxval := v[0], v[1], v[2]
	if w > maxFrameSide || h > maxFrameSide || maxval != 255 {
		return nil, fmt.Errorf("ppm: unsupported %dx%d maxval %d", w, h, maxval)
	}
	// Exactly one whitespace byte separates the header from the pixels.
	if _, err := p.r.ReadByte(); err != nil {
		return nil, unexpected(err)
	}
	if dst == nil || dst.W != w || dst.H != h {
		dst = NewRGB(w, h)
	}
	if _, err := io.ReadFull(p.r, dst.Pix); err != nil {
		return nil, unexpected(err)
	}
	return dst, nil
}

func (p *PPMReader) token() (string, error) {
	var b []byte
	for {
		c, err := p.r.ReadByte()
		if err != nil {
			if len(b) > 0 {
				return "", io.ErrUnexpectedEOF
			}
			return "", err
		}
		switch {
		case c == '#':
			if _, err := p.r.ReadString('\n'); err != nil {
				return "", unexpected(err)
			}
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if len(b) > 0 {
				_ = p.r.UnreadByte()
				return string(b), nil
			}
		default:
			b = append(b, c)
			if len(b) > 16 {
				return "", errors.New("ppm: header token too long")
			}
		}
	}
}

func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// WritePPM writes m as one P6 image (tests and fixtures).
func WritePPM(w io.Writer, m *RGB) error {
	if _, err := fmt.Fprintf(w, "P6\n%d %d\n255\n", m.W, m.H); err != nil {
		return err
	}
	_, err := w.Write(m.Pix)
	return err
}
