package app

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
)

func TestFaceView(t *testing.T) {
	for want, c := range map[string]ai.ChannelState{
		"":     {FaceLooks: 5, FaceFound: 5, FaceEyes: 40},
		"good": {FaceLooks: 100, FaceFound: 60, FaceEyes: 34, FaceTurn: 0.2},
		"fair": {FaceLooks: 100, FaceFound: 60, FaceEyes: 34, FaceTurn: 0.7},
		"poor": {FaceLooks: 100, FaceFound: 3, FaceEyes: 34, FaceTurn: 0.2},
	} {
		if g := faceView(c); g != want {
			t.Errorf("%+v = %q, want %q", c, g, want)
		}
	}
}
