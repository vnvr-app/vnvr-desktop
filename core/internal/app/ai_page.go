package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/registry"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// The AI page and detectors
// (docs/reference/ai-detectors.md). Remote Hub peers have their own method
// table, so none of these is reachable from away.

// SetAIRegistry attaches the detector registry (nil: built-in only).
func (a *App) SetAIRegistry(r *registry.Registry) { a.aiReg = r }

// NotifyAIStatus sends ai.status to every client, at most every 300 ms:
// channel stats and state changes come in bursts.
func (a *App) NotifyAIStatus() {
	a.aiNotifyMu.Lock()
	defer a.aiNotifyMu.Unlock()
	if a.aiNotifyPending {
		return
	}
	a.aiNotifyPending = true
	time.AfterFunc(300*time.Millisecond, func() {
		a.aiNotifyMu.Lock()
		a.aiNotifyPending = false
		a.aiNotifyMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if st, err := a.aiStatusNow(ctx); err == nil {
			a.notify(rpc.NotifyAIStatus, st)
		}
	})
}

func detectorRPC(d registry.Detector) rpc.AIDetector {
	return rpc.AIDetector{ID: d.ID, Kind: d.Kind, Name: d.Name, Version: d.Version, License: d.License, Source: d.Source, URL: d.URL, Classes: d.Classes, Bytes: d.Bytes, Error: d.Error}
}

func (a *App) activeDetector(ctx context.Context) rpc.AIDetector {
	if a.aiReg == nil {
		return rpc.AIDetector{ID: registry.BuiltinID, Kind: registry.KindBuiltin, Name: "YOLOX (built-in)", Classes: registry.BuiltinClasses}
	}
	d, err := a.aiReg.Get(ctx, a.aiReg.Active(ctx))
	if err != nil {
		d, _ = a.aiReg.Get(ctx, registry.BuiltinID)
	}
	return detectorRPC(d)
}

// enabledChannels lists every channel with AI turned on.
func (a *App) enabledChannels(ctx context.Context) ([]rpc.AIChannelState, error) {
	devs, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	var out []rpc.AIChannelState
	for _, d := range devs {
		for _, ch := range d.Channels {
			cs, err := ai.GetSettings(ctx, a.d.Store, d.ID, ch.Index)
			if err == nil && cs.Enabled {
				out = append(out, rpc.AIChannelState{DeviceID: d.ID, Channel: ch.Index, Enabled: true,
					Lines: len(zone.Lines(cs.Zones)), Rules: len(cs.Rules), ReadPlates: cs.Plates, KnownPeople: cs.People})
			}
		}
	}
	return out, nil
}

func (a *App) aiStatusNow(ctx context.Context) (st rpc.AIStatus, err error) {
	chans, err := a.enabledChannels(ctx)
	if err != nil {
		return rpc.AIStatus{}, err
	}
	st = rpc.AIStatus{Detector: a.activeDetector(ctx), Channels: chans, Paused: ai.Paused(ctx, a.d.Store), Off: ai.Off(ctx, a.d.Store), Background: a.inBackground(ctx)}
	if a.ai != nil && !st.Paused {
		if i, ok := a.ai.(interface{ Idle() int }); ok {
			st.Idle = i.Idle()
		}
	}
	if st.Channels == nil {
		st.Channels = []rpc.AIChannelState{}
	}
	defer func() { st.Features = a.aiFeatures(ctx, st.Channels) }()
	if a.ai == nil {
		st.State, st.Error = "failed", "AI detection is not installed"
		return st, nil
	}
	live := map[string]ai.ChannelState{}
	for _, c := range a.ai.Channels() {
		live[fmt.Sprintf("%s:%d", c.DeviceID, c.Channel)] = c
	}
	for i, c := range st.Channels {
		if l, ok := live[fmt.Sprintf("%s:%d", c.DeviceID, c.Channel)]; ok {
			st.Channels[i].Running, st.Channels[i].FPS, st.Channels[i].DetectMs, st.Channels[i].LastAt, st.Channels[i].Error = l.Running, l.FPS, l.DetectMs, l.LastAt, l.Error
			st.Channels[i].PeopleState, st.Channels[i].FaceView = l.People, faceView(l)
		}
	}
	s := a.ai.Status()
	st.Provider = s.Provider
	if st.Detector.Kind == registry.KindHTTP && st.Provider != "" {
		st.Provider = "http"
	}
	switch p := st.Provider; {
	case p == "cpu" || p == "":
		st.RecommendedMax = 4
	case p == "http":
		st.RecommendedMax = 16
	default:
		st.RecommendedMax = 8
	}
	needsRuntime := st.Detector.Kind != registry.KindHTTP
	missing := needsRuntime && a.aiAssets != nil && !a.aiAssets.Ready()
	if missing {
		p := a.aiAssets.Progress()
		st.Download = &p
	}
	switch {
	// Off only when nothing is analysed: a live search (ai.live.start) holds
	// channels that are off in the settings.
	// Nothing switched on needs any camera: the AI is not started at all.
	case (len(chans) == 0 || st.Idle >= len(chans)) && !a.live.any():
		st.State = "off"
	case st.Paused && !a.live.any():
		st.State = "paused"
	case missing && st.Download.State == "downloading":
		st.State = "downloading"
	case missing:
		st.State = "missing"
		if st.Download.State == "failed" {
			st.Error = st.Download.Error
		}
	case s.Running:
		st.State = "running"
	case s.Error != "" && s.Error != ai.ErrNoAssets:
		st.State, st.Error = "failed", s.Error
	default:
		st.State = "starting"
	}
	return st, nil
}

func (a *App) aiStatus(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	return a.aiStatusNow(ctx)
}

func (a *App) aiSettingsSetMany(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AISettingsSetManyParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Items) == 0 || len(p.Items) > 256 {
		return nil, invalid("Invalid parameters")
	}
	for _, it := range p.Items {
		if err := a.aiChannel(ctx, it.DeviceID, it.Channel); err != nil {
			return nil, err
		}
	}
	on := false
	for _, it := range p.Items {
		cs, err := ai.GetSettings(ctx, a.d.Store, it.DeviceID, it.Channel)
		if err != nil {
			return nil, err
		}
		cs.Enabled = it.Enabled // the channel's filter stays as it was
		if err := ai.PutSettings(ctx, a.d.Store, it.DeviceID, it.Channel, cs); err != nil {
			return nil, err
		}
		on = on || it.Enabled
	}
	if a.ai != nil {
		a.ai.Changed()
	}
	if on && a.aiAssets != nil && !a.aiAssets.Ready() && a.aiAssets.Supported() && a.activeDetector(ctx).Kind != registry.KindHTTP {
		a.aiAssets.Install()
	}
	a.log.Info("ai settings changed", "channels", len(p.Items))
	a.NotifyAIStatus()
	return a.aiStatusNow(ctx)
}

// ---- detectors ----

func (a *App) needReg() (*registry.Registry, error) {
	if a.aiReg == nil {
		return nil, rpc.NewError(rpc.CodeUnsupported, "AI detection is not installed")
	}
	return a.aiReg, nil
}

// regErr turns registry errors into RPC errors with message keys.
func regErr(err error) error {
	var p *registry.Problem
	switch {
	case err == nil:
		return nil
	case errors.As(err, &p):
		e := rpc.NewError(rpc.CodeInvalid, p.Message)
		if len(p.Params) > 0 {
			e.Data = p.Params
		}
		return e
	case errors.Is(err, registry.ErrNotFound):
		return rpc.NewError(rpc.CodeNotFound, err.Error())
	case errors.Is(err, registry.ErrInUse), errors.Is(err, registry.ErrBuiltin), errors.Is(err, registry.ErrExists), errors.Is(err, registry.ErrTooMany):
		return rpc.NewError(rpc.CodeInvalid, err.Error())
	case errors.Is(err, registry.ErrUnavailable):
		return rpc.NewError(rpc.CodeUnsupported, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		return rpc.NewError(rpc.CodeUnreachable, "The detector did not answer in time.")
	}
	return err
}

func (a *App) aiDetectorsList(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	r, err := a.needReg()
	if err != nil {
		d := a.activeDetector(ctx)
		return rpc.AIDetectorsListResult{Active: d.ID, Detectors: []rpc.AIDetector{d}}, nil
	}
	list, err := r.List(ctx)
	if err != nil {
		return nil, err
	}
	out := rpc.AIDetectorsListResult{Active: r.Active(ctx)}
	for _, d := range list {
		out.Detectors = append(out.Detectors, detectorRPC(d))
	}
	return out, nil
}

func (a *App) aiDetectorsAddPack(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIAddPackParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	r, err := a.needReg()
	if err != nil {
		return nil, err
	}
	d, err := r.AddPack(ctx, p.Path)
	if err != nil {
		return nil, regErr(err)
	}
	a.audit(ctx, x, "ai.detector.add", d.ID, map[string]any{"kind": d.Kind, "name": d.Name, "version": d.Version, "license": d.License})
	return detectorRPC(d), nil
}

func (a *App) aiDetectorsAddHTTP(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIAddHTTPParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	r, err := a.needReg()
	if err != nil {
		return nil, err
	}
	d, _, err := r.AddHTTP(ctx, registry.Plugin{Name: p.Name, URL: p.URL, Classes: p.Classes, MinConfidence: p.MinConfidence, TimeoutMs: p.TimeoutMs})
	if err != nil {
		return nil, regErr(err)
	}
	a.audit(ctx, x, "ai.detector.add", d.ID, map[string]any{"kind": d.Kind, "name": d.Name, "url": d.URL})
	return detectorRPC(d), nil
}

func (a *App) aiDetectorsTest(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIDetectorID
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	r, err := a.needReg()
	if err != nil {
		return nil, err
	}
	res, err := r.Test(ctx, p.ID)
	if err != nil {
		var pe *registry.Problem
		if errors.As(err, &pe) || errors.Is(err, registry.ErrNotFound) || errors.Is(err, registry.ErrUnavailable) {
			return nil, regErr(err)
		}
		return rpc.AITestResult{OK: false, Error: err.Error()}, nil
	}
	return rpc.AITestResult{OK: res.OK, Ms: res.Ms, Error: res.Error}, nil
}

func (a *App) aiDetectorsSelect(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIDetectorID
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	r, err := a.needReg()
	if err != nil {
		return nil, err
	}
	prev := r.Active(ctx)
	if err := r.Select(ctx, p.ID); err != nil {
		return nil, regErr(err)
	}
	if prev != p.ID {
		a.audit(ctx, x, "ai.detector.select", p.ID, map[string]any{"from": prev})
		if a.ai != nil {
			a.ai.Restart()
		}
		chans, _ := a.enabledChannels(ctx)
		if d := a.activeDetector(ctx); len(chans) > 0 && d.Kind != registry.KindHTTP && a.aiAssets != nil && !a.aiAssets.Ready() && a.aiAssets.Supported() {
			a.aiAssets.Install()
		}
	}
	a.NotifyAIStatus()
	return a.aiStatusNow(ctx)
}

func (a *App) aiDetectorsRemove(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIDetectorID
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	r, err := a.needReg()
	if err != nil {
		return nil, err
	}
	if err := r.Remove(ctx, p.ID); err != nil {
		return nil, regErr(err)
	}
	a.audit(ctx, x, "ai.detector.remove", p.ID, nil)
	return struct{}{}, nil
}

func (a *App) aiFilesRemove(ctx context.Context, x *rpc.Session, _ json.RawMessage) (any, error) {
	if a.aiAssets == nil {
		return nil, rpc.NewError(rpc.CodeUnsupported, "The AI files ship with this installation and cannot be removed.")
	}
	chans, err := a.enabledChannels(ctx)
	if err != nil {
		return nil, err
	}
	if len(chans) > 0 {
		return nil, rpc.NewError(rpc.CodeInvalid, "Turn AI off on every camera first.")
	}
	if err := a.aiAssets.Remove(); err != nil {
		return nil, err
	}
	a.audit(ctx, x, "ai.files.remove", "", nil)
	a.NotifyAIStatus()
	return a.aiStatusNow(ctx)
}
