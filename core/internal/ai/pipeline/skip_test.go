package pipeline

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// flaky skips every third frame and reports people as a custom class; after
// failAt frames it fails for good (0: never).
type flaky struct {
	class  vision.Class
	n      int
	failAt int
}

func (f *flaky) Detect(img *vision.RGB) ([]vision.Detection, error) {
	f.n++
	if f.failAt > 0 && f.n >= f.failAt {
		return nil, errors.New("broken")
	}
	if f.n%3 == 0 {
		return nil, fmt.Errorf("%w: timeout", ErrSkipFrame)
	}
	dets, err := aitest.Detector{}.Detect(img)
	for i := range dets {
		dets[i].Class = f.class
	}
	return dets, err
}

func play(e *Engine, n int) ([]proto.Message, error) {
	frames := make(chan *vision.RGB)
	go func() {
		defer close(frames)
		for i := 0; i < n; i++ {
			var objs []aitest.Object
			if i < 25 {
				objs = append(objs, aitest.Object{Box: vision.Box{X1: 40, Y1: 40, X2: 70, Y2: 120}, Level: 240})
			}
			frames <- aitest.Frame(320, 240, objs...)
		}
	}()
	var out []proto.Message
	err := e.Run(context.Background(), frames, MediaClock(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 5), nil, func(m proto.Message) {
		out = append(out, m)
	})
	return out, err
}

func TestSkippedFramesAndCustomClass(t *testing.T) {
	helmet, _ := vision.ClassNamed("helmet")
	e := &Engine{NewDetector: func() Detector { return &flaky{class: helmet} }, StatsEvery: -1}
	out, err := play(e, 100)
	if err != nil {
		t.Fatal(err)
	}
	var start *proto.Message
	for i := range out {
		if out[i].Type == proto.TypeStart {
			start = &out[i]
		}
	}
	if start == nil || start.Kind != "object" || start.Class != "helmet" {
		t.Fatalf("messages %+v", out)
	}
}

func TestDetectorErrorEndsChannel(t *testing.T) {
	e := &Engine{NewDetector: func() Detector { return &flaky{class: vision.Person, failAt: 40} }, StatsEvery: -1}
	out, err := play(e, 100)
	if err == nil || errors.Is(err, ErrSkipFrame) {
		t.Fatalf("err %v", err)
	}
	if n := len(out); n == 0 || out[n-1].Type != proto.TypeEnd {
		t.Fatalf("open appearance not ended: %+v", out)
	}
}
