// vnvr-ai-face measures face recognition on pictures on disk.
// It is a developer's tool and is not shipped. It finds the largest face in each picture, and writes one JSON
// line per picture with the marks, quality and one vector per model.
//
//	find DIR -name '*.jpg' | vnvr-ai-face -ort LIB -models DIR > faces.jsonl
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ort"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

type sess struct{ s *ort.Session }

func (m sess) Run(shape []int64, in []float32) (map[string][]float32, error) {
	out, err := m.s.Run(ort.Tensor{Shape: shape, Data: in})
	if err != nil {
		return nil, err
	}
	r := map[string][]float32{}
	for i, t := range out {
		r[m.s.Outputs()[i]] = t.Data
	}
	return r, nil
}

type line struct {
	Path  string               `json:"path"`
	Found bool                 `json:"found"`
	Score float32              `json:"score,omitempty"`
	Box   [4]float32           `json:"box"`
	Marks [5]face.Point        `json:"marks"`
	Eyes  float64              `json:"eyes,omitempty"`
	Turn  float64              `json:"turn,omitempty"`
	Sharp float64              `json:"sharp,omitempty"`
	Vec   map[string][]float32 `json:"vec,omitempty"`
}

func main() {
	lib := flag.String("ort", "", "ONNX Runtime library")
	dir := flag.String("models", "", "folder with the three models")
	eyes := flag.Float64("eyes", 0, "shrink each picture so the eyes are this many pixels apart (0: leave it)")
	threads := flag.Int("threads", 2, "threads per model")
	det := flag.Float64("det", 0.7, "least detector score")
	flag.Parse()
	if err := run(*lib, *dir, *eyes, *threads, float32(*det)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(lib, dir string, eyes float64, threads int, det float32) error {
	rt, err := ort.Load(lib)
	if err != nil {
		return err
	}
	defer rt.Close()
	open := func(file string) (sess, error) {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return sess{}, err
		}
		s, err := rt.NewSession(b, ort.Options{Threads: threads})
		return sess{s}, err
	}
	yn, err := open("face_detection_yunet_2023mar.onnx")
	if err != nil {
		return err
	}
	defer yn.s.Close()
	sf, err := open("face_recognition_sface_2021dec.onnx")
	if err != nil {
		return err
	}
	defer sf.s.Close()
	au, err := open("glintr100.onnx")
	if err != nil {
		return err
	}
	defer au.s.Close()
	d := &face.Detector{Model: yn, MinScore: det}
	models := []struct {
		name string
		e    *face.Embedder
	}{
		{"sface", &face.Embedder{Model: sf}},
		{"aura", &face.Embedder{Model: au, Mean: 127.5, Std: 127.5}},
	}
	took := map[string]time.Duration{}
	n := 0
	w := bufio.NewWriter(os.Stdout)
	defer w.Flush()
	enc := json.NewEncoder(w)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		// "path<TAB>x1,y1,x2,y2" looks inside that box only (a person's box).
		path, box, boxed := strings.Cut(in.Text(), "\t")
		img, err := load(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, in.Text(), err)
			continue
		}
		if boxed {
			var x1, y1, x2, y2 int
			if _, err := fmt.Sscanf(box, "%d,%d,%d,%d", &x1, &y1, &x2, &y2); err != nil {
				return fmt.Errorf("box %q: %w", box, err)
			}
			if img = crop(img, x1, y1, x2, y2); img == nil {
				continue
			}
		}
		t := time.Now()
		fs, err := d.Find(img)
		took["detect"] += time.Since(t)
		if err != nil {
			return err
		}
		if f, ok := largest(fs); ok && eyes > 0 && f.EyeDist() > eyes {
			// Made small as a far camera would see it, then found again.
			k := eyes / f.EyeDist()
			img = face.Shrink(img, max(8, int(float64(img.W)*k)), max(8, int(float64(img.H)*k)))
			if fs, err = d.Find(img); err != nil {
				return err
			}
		}
		n++
		l := line{Path: in.Text()}
		if f, ok := largest(fs); ok {
			al, err := face.Align(img, f)
			if err != nil {
				continue
			}
			l.Found, l.Score, l.Marks = true, f.Score, f.Marks
			l.Box = [4]float32{f.Box.X1, f.Box.Y1, f.Box.X2, f.Box.Y2}
			l.Eyes, l.Turn = f.EyeDist(), f.Turn()
			l.Sharp = al.Sharpness(vision.Box{X2: face.AlignedSize, Y2: face.AlignedSize})
			l.Vec = map[string][]float32{}
			for _, m := range models {
				t := time.Now()
				v, err := m.e.Embed(al)
				took[m.name] += time.Since(t)
				if err != nil {
					return err
				}
				l.Vec[m.name] = v
			}
		}
		if err := enc.Encode(l); err != nil {
			return err
		}
	}
	for k, v := range took {
		fmt.Fprintf(os.Stderr, "%s: %.1f ms a picture\n", k, float64(v.Milliseconds())/float64(max(n, 1)))
	}
	return in.Err()
}

func crop(m *vision.RGB, x1, y1, x2, y2 int) *vision.RGB {
	x1, y1, x2, y2 = max(x1, 0), max(y1, 0), min(x2, m.W), min(y2, m.H)
	if x2-x1 < 8 || y2-y1 < 8 {
		return nil
	}
	o := vision.NewRGB(x2-x1, y2-y1)
	for y := range o.H {
		copy(o.Pix[y*o.W*3:(y+1)*o.W*3], m.Pix[((y+y1)*m.W+x1)*3:])
	}
	return o
}

func largest(fs []face.Face) (face.Face, bool) {
	var b face.Face
	for _, f := range fs {
		if f.Box.Area() > b.Box.Area() {
			b = f
		}
	}
	return b, len(fs) > 0
}

func load(path string) (*vision.RGB, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return vision.FromImage(img), nil
}
