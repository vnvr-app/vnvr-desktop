package pipeline

import (
	"context"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// A live stream does not always arrive evenly: over a relay a second of video
// can come at once and then nothing. Keeping only the newest frame would lose
// the rest, and a vehicle that crosses the picture in a second with it. The
// pacer hands the frames of a burst over at the rate they were filmed, so the
// wall clock stays a true time for tracking and counting. An even stream
// passes straight through.

const (
	// paceSeconds is the longest burst held; paceBytes bounds its memory.
	paceSeconds = 3
	paceBytes   = 96 << 20
	// paceCatchUp shortens the step while more than a second waits.
	paceCatchUp = 0.8
)

type pacer struct {
	ctx     context.Context
	step    time.Duration
	fps     int
	out     chan<- *vision.RGB
	dropped func(int)

	mu     sync.Mutex
	queue  []*vision.RGB
	closed bool
	wake   chan struct{}
	done   chan struct{}
}

func newPacer(ctx context.Context, fps int, out chan<- *vision.RGB, dropped func(int)) *pacer {
	fps = max(fps, 1)
	p := &pacer{ctx: ctx, fps: fps, step: time.Second / time.Duration(fps), out: out, dropped: dropped,
		wake: make(chan struct{}, 1), done: make(chan struct{})}
	go p.run()
	return p
}

// limit is how many frames of img's size may wait.
func (p *pacer) limit(img *vision.RGB) int {
	n := p.fps * paceSeconds
	if size := len(img.Pix); size > 0 {
		n = min(n, paceBytes/size)
	}
	return max(n, 2)
}

func (p *pacer) push(img *vision.RGB) {
	p.mu.Lock()
	p.queue = append(p.queue, img)
	over := len(p.queue) - p.limit(img)
	if over > 0 {
		p.queue = p.queue[over:]
	}
	p.mu.Unlock()
	if over > 0 {
		p.dropped(over)
	}
	p.signal()
}

// close hands over what still waits and returns when that is done.
func (p *pacer) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.signal()
	<-p.done
}

func (p *pacer) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *pacer) run() {
	defer close(p.done)
	var due time.Time
	for {
		p.mu.Lock()
		waiting, closed := len(p.queue), p.closed
		p.mu.Unlock()
		if waiting == 0 {
			if closed {
				return
			}
			select {
			case <-p.wake:
				continue
			case <-p.ctx.Done():
				return
			}
		}
		if d := time.Until(due); d > 0 {
			select {
			case <-time.After(d):
			case <-p.ctx.Done():
				return
			}
		}
		p.mu.Lock()
		img := p.queue[0]
		p.queue = p.queue[1:]
		waiting = len(p.queue)
		p.mu.Unlock()
		start := time.Now()
		select {
		case p.out <- img:
		case <-p.ctx.Done():
			return
		}
		step := p.step
		if waiting > p.fps {
			step = time.Duration(float64(step) * paceCatchUp)
		}
		due = start.Add(step)
		// The consumer, not the stream, is the slow one: keep up with now.
		if time.Since(start) > 2*p.step {
			p.mu.Lock()
			old := max(len(p.queue)-1, 0)
			p.queue = p.queue[old:]
			p.mu.Unlock()
			if old > 0 {
				p.dropped(old)
			}
		}
	}
}
