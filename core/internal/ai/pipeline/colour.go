package pipeline

import (
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/color"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/count"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

// objectMessages are the "object" lines of finished tracks, with the
// colours and thumb of each one's best crop, and its plate when pl
// reads plates (pl may be nil).
func objectMessages(objs []count.Object, pick *color.Picker, pl *plateRun) []proto.Message {
	var out []proto.Message
	for _, o := range objs {
		m := objectMessage(o)
		if r, ok := pick.Finish(o.TrackID, o.Class); ok {
			m.Color, m.Color2, m.JPEG = string(r.Color), string(r.Color2), r.Thumb
			m.Confidence = color.Lower(scoreLevel(o.Score), r.Confidence)
		}
		out = append(out, pl.fill(m, o))
	}
	return out
}

// scoreLevel rates a detection score as a confidence level.
func scoreLevel(s float32) string {
	switch {
	case s >= 0.7:
		return color.High
	case s >= 0.5:
		return color.Medium
	}
	return color.Low
}
