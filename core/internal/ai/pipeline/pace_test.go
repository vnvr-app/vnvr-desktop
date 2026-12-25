package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

func TestPacerSpreadsABurst(t *testing.T) {
	out := make(chan *vision.RGB, 1)
	lost := 0
	p := newPacer(context.Background(), 20, out, func(n int) { lost += n })
	for i := range 10 {
		p.push(&vision.RGB{W: i, H: 1, Pix: make([]byte, 3)})
	}
	start := time.Now()
	go p.close()
	for i := range 10 {
		if img := <-out; img.W != i {
			t.Fatalf("frame %d came %d-th", img.W, i)
		}
	}
	if d := time.Since(start); d < 350*time.Millisecond {
		t.Fatalf("a burst of 10 frames at 20 fps took %v", d)
	}
	if lost != 0 {
		t.Fatalf("%d frames dropped", lost)
	}
}
