package pipeline

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

// The test frames are grey (like infrared at night): the object carries a
// thumb, but its colours are unknown, never a guess.
func TestObjectCarriesColourAndThumb(t *testing.T) {
	e := &Engine{NewDetector: func() Detector { return aitest.Detector{} }, StatsEvery: -1}
	msgs, err := play(e, 40)
	if err != nil {
		t.Fatal(err)
	}
	var obj *proto.Message
	for i := range msgs {
		if msgs[i].Type == proto.TypeObject {
			obj = &msgs[i]
		}
	}
	if obj == nil {
		t.Fatal("no object message")
	}
	if obj.Color != "unknown" || obj.Color2 != "unknown" || obj.Confidence != "low" {
		t.Errorf("colours %q %q %q", obj.Color, obj.Color2, obj.Confidence)
	}
	if len(obj.JPEG) < 100 || obj.JPEG[0] != 0xFF || obj.JPEG[1] != 0xD8 {
		t.Errorf("thumb: %d bytes", len(obj.JPEG))
	}
}
