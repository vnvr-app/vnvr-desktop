// Package detector holds the detectors a user can choose instead of the
// built-in YOLOX (docs/reference/ai-detectors.md): model packs, an ONNX file
// with a vnvr-model.json manifest, and HTTP plugins that speak the
// DeepStack / CodeProject.AI detection API. Like package vision it does not
// depend on ONNX Runtime: the sidecar hands packs a vision.Model.
//
// Manifests and plugin settings are user files, so every value is checked
// before use; the core can call the same checks before it copies a pack.
package detector

import (
	"fmt"
	"slices"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// maxLabel bounds one label's length.
const maxLabel = 64

// cocoDefaults are the labels kept when a detector has no classes map.
var cocoDefaults = []string{"person", "bicycle", "car", "motorcycle", "motorbike", "bus", "truck"}

// classMap resolves a classes map (label -> class name) to classes; nil
// takes the COCO defaults.
func classMap(classes map[string]string) (map[string]vision.Class, error) {
	out := map[string]vision.Class{}
	if classes == nil {
		for _, l := range cocoDefaults {
			c, _ := vision.ClassNamed(l)
			out[l] = c
		}
		return out, nil
	}
	if len(classes) > 1000 {
		return nil, fmt.Errorf("classes: too many entries")
	}
	keys := make([]string, 0, len(classes))
	for k := range classes {
		keys = append(keys, k)
	}
	slices.Sort(keys) // stable errors and custom ids
	for _, label := range keys {
		name := classes[label]
		if label == "" || len(label) > maxLabel {
			return nil, fmt.Errorf("classes: bad label %q", truncate(label))
		}
		c, err := vision.ClassNamed(name)
		if err != nil {
			return nil, fmt.Errorf("classes: %q: class must be lower case a-z, 0-9, _ or -, at most 32 characters", truncate(label))
		}
		out[label] = c
	}
	return out, nil
}

// namesOf lists the distinct names of classes, sorted.
func namesOf(classes []vision.Class) []string {
	var out []string
	for _, c := range classes {
		if c < 0 {
			continue
		}
		if n := c.String(); !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

func truncate(s string) string {
	if len(s) > 40 {
		return s[:40] + "..."
	}
	return s
}

// Calibrate maps a score of an external detector onto the scale the tracker
// and appearance rules were tuned on with YOLOX (a track starts at 0.6 and
// an appearance needs scores of 0.5): the detector's own threshold becomes
// 0.5 and 1 stays 1. Without it a model whose real detections score about
// 0.4 would never raise an event, whatever threshold its pack declares.
func Calibrate(score, threshold float32) float32 {
	if threshold <= 0 || threshold >= 1 {
		return score
	}
	if score <= threshold {
		return 0.5 * score / threshold
	}
	return 0.5 + 0.5*(score-threshold)/(1-threshold)
}
