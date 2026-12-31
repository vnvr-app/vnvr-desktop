package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // enrolled pictures
	_ "image/png"
	"os"
	"path/filepath"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/body"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ort"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Face models, as named in models/manifest.json.
const (
	modelFaceDet    = "face_detection_yunet_2023mar.onnx"
	modelFaceVec    = "face_recognition_sface_2021dec_int8bq.onnx"
	modelPersonReID = body.ModelFile
)

type ortBodyModel struct{ s *ort.Session }

func (m ortBodyModel) Run(shape []int64, in []float32) ([]float32, error) {
	out, err := m.s.Run(ort.Tensor{Shape: shape, Data: in})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("body reid: empty output")
	}
	return out[0].Data, nil
}

// ortFaceModel adapts a session to face.Model.
type ortFaceModel struct{ s *ort.Session }

func (m ortFaceModel) Run(shape []int64, in []float32) (map[string][]float32, error) {
	out, err := m.s.Run(ort.Tensor{Shape: shape, Data: in})
	if err != nil {
		return nil, err
	}
	r := make(map[string][]float32, len(out))
	for i, t := range out {
		r[m.s.Outputs()[i]] = t.Data
	}
	return r, nil
}

type faces struct{ det, vec, reid *ort.Session }

// loadFaces opens the face models in dir; nil when they are not there: the
// sidecar then cannot recognise people. The body Re-ID model is optional.
func loadFaces(rt *ort.Runtime, dir string, threads int) (*faces, error) {
	d, err1 := os.ReadFile(filepath.Join(dir, modelFaceDet))
	v, err2 := os.ReadFile(filepath.Join(dir, modelFaceVec))
	if err1 != nil || err2 != nil {
		return nil, nil
	}
	det, err := rt.NewSession(d, ort.Options{Threads: max(threads, 2)})
	if err != nil {
		return nil, fmt.Errorf("face detector: %w", err)
	}
	vec, err := rt.NewSession(v, ort.Options{Threads: max(threads, 2)})
	if err != nil {
		det.Close()
		return nil, fmt.Errorf("face vectors: %w", err)
	}
	var reid *ort.Session
	if rb, err := os.ReadFile(filepath.Join(dir, modelPersonReID)); err == nil {
		if s, err := rt.NewSession(rb, ort.Options{Threads: max(threads, 2)}); err == nil {
			reid = s
		}
	}
	return &faces{det: det, vec: vec, reid: reid}, nil
}

func (f *faces) close() {
	if f != nil {
		f.det.Close()
		f.vec.Close()
		if f.reid != nil {
			f.reid.Close()
		}
	}
}

func (f *faces) bodies() *body.Observer {
	if f == nil || f.reid == nil {
		return body.NewObserver(nil)
	}
	return body.NewObserver(&body.Embedder{Model: ortBodyModel{f.reid}})
}

func (f *faces) reader() *face.Reader {
	return &face.Reader{Det: &face.Detector{Model: ortFaceModel{f.det}}, Emb: &face.Embedder{Model: ortFaceModel{f.vec}}}
}

func (f *faces) collector(people []proto.Person) *face.Collector {
	g := &face.Gallery{}
	for _, p := range people {
		x := face.Person{ID: p.ID}
		for _, v := range p.Vectors {
			x.Vectors = append(x.Vectors, face.Vector(v))
		}
		for _, v := range p.Not {
			x.Not = append(x.Not, face.Vector(v))
		}
		g.People = append(g.People, x)
	}
	return face.NewCollector(f.reader(), g, face.Rule{}, face.Pace{})
}

// maxPicture bounds an enrolled picture (a phone camera's).
const maxPicture = 60_000_000 // pixels

var embedMu sync.Mutex // one picture at a time: a phone picture takes ~180 MB

// embed finds the biggest face in a picture and returns its vector.
func (f *faces) embed(b []byte) (proto.Embedding, error) {
	embedMu.Lock()
	defer embedMu.Unlock()
	r := proto.Embedding{Model: face.ModelName}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxPicture/cfg.Height {
		return r, errors.New("not a picture")
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return r, errors.New("not a picture")
	}
	img := vision.FromImage(src)
	rd := f.reader()
	fs, err := rd.Det.Find(img)
	if err != nil {
		return r, err
	}
	r.Faces = len(fs)
	x, ok := face.Largest(fs)
	if !ok {
		return r, nil
	}
	al, err := face.Align(img, x)
	if err != nil {
		return r, err
	}
	v, err := rd.Emb.Embed(al)
	if err != nil {
		return r, err
	}
	r.Vector, r.Eyes, r.Turn = v, x.EyeDist(), x.Turn()
	r.Sharp = al.Sharpness(vision.Box{X2: face.AlignedSize, Y2: face.AlignedSize})
	var sum float64
	for _, p := range al.Pix {
		sum += float64(p)
	}
	r.Light = sum / float64(len(al.Pix))
	if p := face.Portrait(img, x); p != nil {
		if r.Portrait, err = p.JPEG(92, 480); err != nil {
			return r, err
		}
	}
	return r, nil
}
