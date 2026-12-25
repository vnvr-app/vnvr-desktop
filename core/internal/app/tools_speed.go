package app

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/speedtest"
)

// Internet speed test on the Tools page: one test
// at a time, run by the core (the page's web view may not reach outside),
// reported with tools.speed notifications. Local only; nothing is stored.

const (
	MethodToolsSpeedStart  = "tools.speed.start"
	MethodToolsSpeedCancel = "tools.speed.cancel"
	// NotifyToolsSpeed carries a ToolsSpeedState while a test runs and when it ends.
	NotifyToolsSpeed = "tools.speed"
)

// ToolsSpeedState is a test in progress or finished.
type ToolsSpeedState struct {
	ID       string              `json:"id"`
	Running  bool                `json:"running"`
	Progress *speedtest.Progress `json:"progress,omitempty"`
	Result   *speedtest.Result   `json:"result,omitempty"`
	// Error: offline, timeout, server or cancelled.
	Error string `json:"error,omitempty"`
}

type speedRun struct {
	mu     sync.Mutex
	id     string
	cancel context.CancelFunc
	// last throttles progress notifications.
	last time.Time
}

// SpeedTester runs a speed test (speedtest.Tester; tests replace it).
type SpeedTester interface {
	Run(ctx context.Context, on func(speedtest.Progress)) (speedtest.Result, error)
}

func (a *App) registerToolsSpeed(s *rpc.Server) {
	s.Handle(MethodToolsSpeedStart, a.local(a.toolsSpeedStart))
	s.Handle(MethodToolsSpeedCancel, a.local(a.toolsSpeedCancel))
}

func (a *App) toolsSpeedStart(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct{}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	r := &a.speed
	r.mu.Lock()
	if r.cancel != nil {
		id := r.id
		r.mu.Unlock()
		return ToolsSpeedState{ID: id, Running: true}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	id := "speed-" + randomID()
	r.id, r.cancel, r.last = id, cancel, time.Time{}
	r.mu.Unlock()

	var tester SpeedTester = &speedtest.Tester{}
	if a.d.SpeedTester != nil {
		tester = a.d.SpeedTester
	}
	go func() {
		res, err := tester.Run(ctx, func(p speedtest.Progress) {
			r.mu.Lock()
			due := time.Since(r.last) >= 250*time.Millisecond || p.Fraction >= 1
			if due {
				r.last = time.Now()
			}
			r.mu.Unlock()
			if due {
				a.notify(NotifyToolsSpeed, ToolsSpeedState{ID: id, Running: true, Progress: &p})
			}
		})
		r.mu.Lock()
		r.id, r.cancel = "", nil
		r.mu.Unlock()
		cancel()
		st := ToolsSpeedState{ID: id}
		if err != nil {
			st.Error = speedCode(err)
		} else {
			st.Result = &res
		}
		a.notify(NotifyToolsSpeed, st)
	}()
	return ToolsSpeedState{ID: id, Running: true}, nil
}

func (a *App) toolsSpeedCancel(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p struct{}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.speed.mu.Lock()
	if a.speed.cancel != nil {
		a.speed.cancel()
	}
	a.speed.mu.Unlock()
	return struct{}{}, nil
}

func speedCode(err error) string {
	switch {
	case errors.Is(err, speedtest.ErrOffline):
		return "offline"
	case errors.Is(err, speedtest.ErrServer):
		return "server"
	case errors.Is(err, speedtest.ErrCancelled):
		return "cancelled"
	}
	return "timeout"
}
