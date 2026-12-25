package ai

import (
	"sync"
	"time"
)

// Each channel backs off on its own, but several failing together mean the
// recorder itself is in trouble, and their retries add up. Then they all
// leave it alone for a while.

const (
	gateChannels = 3   // different channels failing
	gateFailures = 5   // failures in a row on the device
	gateFirst    = 120 // times the backoff: 2 minutes
	gateMax      = 600 // times the backoff: 10 minutes
)

type deviceGate struct {
	mu      sync.Mutex
	devices map[string]*gateState
}

type gateState struct {
	failures int
	channels map[int]bool
	hold     time.Duration
	until    time.Time
}

// wait is how long device is still to be left alone.
func (g *deviceGate) wait(device string, now time.Time) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := g.devices[device]; s != nil {
		return max(s.until.Sub(now), 0)
	}
	return 0
}

// failed records a failed session and returns the hold it started, if any.
func (g *deviceGate) failed(device string, channel int, now time.Time, backoff time.Duration) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.devices == nil {
		g.devices = map[string]*gateState{}
	}
	s := g.devices[device]
	if s == nil {
		s = &gateState{channels: map[int]bool{}}
		g.devices[device] = s
	}
	s.failures++
	s.channels[channel] = true
	if s.failures < gateFailures || len(s.channels) < gateChannels || now.Before(s.until) {
		return 0
	}
	s.hold = min(max(s.hold*2, gateFirst*backoff), gateMax*backoff)
	s.until = now.Add(s.hold)
	return s.hold
}

// worked forgets the failures of a device that gave video again.
func (g *deviceGate) worked(device string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.devices, device)
}
