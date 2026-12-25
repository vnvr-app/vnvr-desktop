package app_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/speedtest"
)

// fakeSpeed takes, for each run, the channel that ends it.
type fakeSpeed struct{ waits chan chan struct{} }

func (f fakeSpeed) Run(ctx context.Context, on func(speedtest.Progress)) (speedtest.Result, error) {
	wait := <-f.waits
	on(speedtest.Progress{Phase: "ping", Value: 12, Fraction: 1, PingMs: 12})
	select {
	case <-ctx.Done():
		return speedtest.Result{}, speedtest.ErrCancelled
	case <-wait:
	}
	return speedtest.Result{PingMs: 12, DownMbps: 95, UpMbps: 40, Bytes: 1e8}, nil
}

func speedState(t *testing.T, c *rpc.Client, done bool) app.ToolsSpeedState {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case n := <-c.Notifications:
			if n.Method != app.NotifyToolsSpeed {
				continue
			}
			var s app.ToolsSpeedState
			b, _ := json.Marshal(n.Params)
			if err := json.Unmarshal(b, &s); err != nil {
				t.Fatal(err)
			}
			if s.Running != done {
				return s
			}
		case <-deadline:
			t.Fatal("no tools.speed notification")
		}
	}
}

func TestToolsSpeed(t *testing.T) {
	wait := make(chan struct{})
	waits := make(chan chan struct{}, 2)
	waits <- wait
	waits <- make(chan struct{}) // the second run is cancelled
	e := newEnv(t, func(d *app.Deps) { d.SpeedTester = fakeSpeed{waits: waits} })
	c := e.connect()
	var s app.ToolsSpeedState
	if err := call(c, app.MethodToolsSpeedStart, struct{}{}, &s); err != nil || !s.Running || s.ID == "" {
		t.Fatal(err, s)
	}
	// A second start while one runs joins it.
	var s2 app.ToolsSpeedState
	if err := call(c, app.MethodToolsSpeedStart, struct{}{}, &s2); err != nil || s2.ID != s.ID {
		t.Fatal(err, s2)
	}
	if p := speedState(t, c, false); p.Progress == nil || p.Progress.PingMs != 12 {
		t.Fatalf("progress %+v", p)
	}
	close(wait)
	if r := speedState(t, c, true); r.Result == nil || r.Result.DownMbps != 95 || r.Error != "" {
		t.Fatalf("result %+v", r)
	}
	// Cancel ends a running test with "cancelled".
	if err := call(c, app.MethodToolsSpeedStart, struct{}{}, &s); err != nil {
		t.Fatal(err)
	}
	e2 := call(c, app.MethodToolsSpeedCancel, struct{}{}, nil)
	if e2 != nil {
		t.Fatal(e2)
	}
	if r := speedState(t, c, true); r.Error != "cancelled" {
		t.Fatalf("cancel %+v", r)
	}
}
