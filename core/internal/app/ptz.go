package app

import (
	"context"
	"encoding/json"
	"math"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// ptzDeadman stops a camera when no new move or stop arrives in time, so a
// lost UI connection never leaves a head turning.
const ptzDeadman = 500 * time.Millisecond

const ptzCallTimeout = 3 * time.Second

type ptzState struct {
	mu     sync.Mutex
	moving bool
	last   drivers.Move
	timer  *time.Timer
	gen    int
}

type ptzKey struct {
	device  string
	channel int
}

func (a *App) ptzFor(k ptzKey) *ptzState {
	v, _ := a.ptz.LoadOrStore(k, &ptzState{})
	return v.(*ptzState)
}

func (a *App) ptzDriver(ctx context.Context, id string, channel int) (drivers.PTZ, drivers.Target, error) {
	d, drv, t, err := a.loadDevice(ctx, id)
	if err != nil {
		return nil, t, err
	}
	if _, err := findChannel(d, channel); err != nil {
		return nil, t, err
	}
	p, ok := drv.(drivers.PTZ)
	if !ok {
		return nil, t, errUnsupported
	}
	return p, t, nil
}

func validSpeed(f float64) bool { return !math.IsNaN(f) && f >= -1 && f <= 1 }

func (a *App) ptzMove(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.PTZParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !validSpeed(p.Pan) || !validSpeed(p.Tilt) || !validSpeed(p.Zoom) {
		return nil, invalid("Invalid parameters")
	}
	drv, t, err := a.ptzDriver(ctx, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	m := drivers.Move{Pan: p.Pan, Tilt: p.Tilt, Zoom: p.Zoom}
	st := a.ptzFor(ptzKey{p.DeviceID, p.Channel})
	st.mu.Lock()
	defer st.mu.Unlock()

	if m.IsZero() {
		return struct{}{}, a.stopLocked(ctx, st, drv, t, p.Channel)
	}
	if !st.moving || st.last != m {
		cctx, cancel := context.WithTimeout(ctx, ptzCallTimeout)
		err := drv.PTZMove(cctx, t, p.Channel, m)
		cancel()
		if err != nil {
			return nil, mapErr(err)
		}
		st.moving, st.last = true, m
	}
	// Arm (or re-arm) the dead-man.
	st.gen++
	gen := st.gen
	if st.timer != nil {
		st.timer.Stop()
	}
	ch := p.Channel
	st.timer = time.AfterFunc(ptzDeadman, func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		if st.gen != gen || !st.moving {
			return
		}
		sctx, cancel := context.WithTimeout(context.Background(), ptzCallTimeout)
		defer cancel()
		if err := a.stopLocked(sctx, st, drv, t, ch); err != nil {
			a.log.Warn("ptz: dead-man stop failed", "device", p.DeviceID, "channel", ch, "err", rpc.Redact(err.Error()))
		}
	})
	return struct{}{}, nil
}

// stopLocked stops the head; st.mu must be held.
func (a *App) stopLocked(ctx context.Context, st *ptzState, drv drivers.PTZ, t drivers.Target, channel int) error {
	st.gen++
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	last := st.last
	st.moving, st.last = false, drivers.Move{}
	cctx, cancel := context.WithTimeout(ctx, ptzCallTimeout)
	defer cancel()
	return mapErr(drv.PTZStop(cctx, t, channel, last))
}

func (a *App) ptzStop(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.PTZChannelParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	drv, t, err := a.ptzDriver(ctx, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	st := a.ptzFor(ptzKey{p.DeviceID, p.Channel})
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := a.stopLocked(ctx, st, drv, t, p.Channel); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func (a *App) ptzPresetGoto(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.PTZPresetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Preset < 1 || p.Preset > 255 {
		return nil, invalid("Invalid parameters")
	}
	drv, t, err := a.ptzDriver(ctx, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, ptzCallTimeout)
	defer cancel()
	if err := drv.PTZGotoPreset(cctx, t, p.Channel, p.Preset); err != nil {
		return nil, mapErr(err)
	}
	return struct{}{}, nil
}
