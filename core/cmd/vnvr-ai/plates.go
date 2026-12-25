package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ort"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
)

// Plate models, as named in models/manifest.json. The detector is YOLOX-Nano trained on vehicle crops in
// vnvr-models (Apache-2.0, licence-clean data); input 416 was chosen by benchmark. It replaced a
// YOLOv9 detector whose weights were trained with GPL code. The OCR is our
// own (vnvr-models ocr/), trained on synthetic and real Vietnamese plates;
// it replaced cct-s-v2, whose weights licence is not written down. Same
// input and output as cct-s-v2: whole plate, 128x64, 10 slots.
const (
	modelPlateDet = "vnvr_plate_yolox_nano_416.onnx"
	modelPlateOCR = "vnvr_plate_ocr_v1.onnx"
)

// plateDetFile, when set (vnvr-ai -plate-det), names another YOLOX plate
// detector in the models folder, for the bench; its input side is taken
// from the model.
var plateDetFile string

// ortPlateModel adapts a session to plate.Model.
type ortPlateModel struct{ s *ort.Session }

func (m ortPlateModel) Run(shape []int64, f32 []float32, u8 []byte) ([][]int64, [][]float32, error) {
	out, err := m.s.Run(ort.Tensor{Shape: shape, Data: f32, U8: u8})
	if err != nil {
		return nil, nil, err
	}
	shapes := make([][]int64, len(out))
	res := make([][]float32, len(out))
	for i, t := range out {
		shapes[i], res[i] = t.Shape, t.Data
	}
	return shapes, res, nil
}

// loadPlates opens the plate models in dir. Missing files are not an error:
// the sidecar then simply cannot read plates (name is empty).
func loadPlates(rt *ort.Runtime, dir string, threads int, accel bool) (factory func() *plate.Collector, name string, cleanup func(), err error) {
	detFile := modelPlateDet
	if plateDetFile != "" {
		detFile = plateDetFile
	}
	detB, err1 := os.ReadFile(filepath.Join(dir, detFile))
	ocrB, err2 := os.ReadFile(filepath.Join(dir, modelPlateOCR))
	if err1 != nil || err2 != nil {
		return nil, "", func() {}, nil
	}
	// Two threads at least: one look (detector 16 ms + OCR ~31 ms on one
	// M2 Pro core) must fit a 5 fps frame. The detector uses the
	// accelerator when the people and vehicle detector does (4 ms with
	// CoreML, same reads); the OCR stays on the CPU (CoreML does not take
	// its uint8 input).
	threads = max(threads, 2)
	det, err := rt.NewSession(detB, ort.Options{Threads: threads, Accelerate: accel})
	if err != nil {
		return nil, "", nil, fmt.Errorf("plate detector: %w", err)
	}
	size := plateInputSide(detFile)
	ocr, err := rt.NewSession(ocrB, ort.Options{Threads: threads})
	if err != nil {
		det.Close()
		return nil, "", nil, fmt.Errorf("plate ocr: %w", err)
	}
	factory = func() *plate.Collector {
		r := &plate.Reader{Det: ortPlateModel{det}, DetSize: size, OCR: ortPlateModel{ocr},
			MinScore: 0.4, SplitRows: plateSplitRows, Contrast: plateContrast}
		return plate.NewCollector(r, plate.Rules{})
	}
	return factory, fmt.Sprintf("yolox-nano-plate-%d+vnvr-plate-ocr-v1", size), func() { det.Close(); ocr.Close() }, nil
}

// plateInputSide reads the input side from a plate detector's file name
// (vnvr_plate_yolox_nano_416.onnx: 416); 416 when it has none.
func plateInputSide(file string) int {
	base := strings.TrimSuffix(filepath.Base(file), ".onnx")
	if i := strings.LastIndexByte(base, '_'); i >= 0 {
		if n, err := strconv.Atoi(base[i+1:]); err == nil && n >= 64 && n <= 1280 && n%32 == 0 {
			return n
		}
	}
	return 416
}

// plateSplitRows and plateContrast are the reading options the bench chose.
var (
	plateSplitRows = false
	plateContrast  = false
)

// plateDump writes every finished track's plate crop and reads to dir
// (vnvr-ai -file -plates-out): the bench and the proof sheets read it.
func plateDump(dir string) (func(pipeline.PlateDebug), func(), error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	f, err := os.Create(filepath.Join(dir, "plates.jsonl"))
	if err != nil {
		return nil, nil, err
	}
	var mu sync.Mutex
	enc := json.NewEncoder(f)
	return func(d pipeline.PlateDebug) {
		mu.Lock()
		defer mu.Unlock()
		rec := map[string]any{"track": d.TrackID, "class": d.Class.String(), "text": d.Result.Text,
			"display":    plate.Display(d.Result.Text, d.Class.String() == "motorcycle"),
			"confidence": d.Result.Confidence, "score": d.Result.Score, "alts": d.Result.Alts,
			"reads": d.Result.Reads, "agree": d.Result.Agree, "tried": d.Result.Tried}
		if p := d.Result.Plate; p != nil {
			name := fmt.Sprintf("%d-plate.jpg", d.TrackID)
			if b, err := p.Crop.JPEG(92, 0); err == nil && os.WriteFile(filepath.Join(dir, name), b, 0o644) == nil {
				rec["crop"] = name
			}
			rec["w"], rec["h"], rec["twoRow"], rec["detScore"], rec["bestRead"] = p.Crop.W, p.Crop.H, p.TwoRow, p.Score, p.Read.Text
		}
		if v := d.Result.Vehicle; v != nil {
			name := fmt.Sprintf("%d-vehicle.jpg", d.TrackID)
			if b, err := v.JPEG(80, 480); err == nil && os.WriteFile(filepath.Join(dir, name), b, 0o644) == nil {
				rec["vehicle"] = name
			}
		}
		_ = enc.Encode(rec)
	}, func() { f.Close() }, nil
}
