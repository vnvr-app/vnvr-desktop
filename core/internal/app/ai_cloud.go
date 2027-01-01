package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ask"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// StartCloudAI runs the checks of the cloud AI services. client is nil but in
// tests.
func (a *App) StartCloudAI(ctx context.Context, client *ask.Client, tick time.Duration) (stop func()) {
	exists := func(ctx context.Context, dev string, ch int) bool {
		d, err := a.d.Store.GetDevice(ctx, dev)
		if err != nil {
			return !errors.Is(err, store.ErrNotFound) // cannot tell: keep it
		}
		_, err = findChannel(d, ch)
		return err == nil
	}
	r := ask.New(ask.Options{Store: a.d.Store, Vault: a.d.Vault, Client: client, Logger: a.log, Tick: tick,
		Grab: func(ctx context.Context, dev string, ch int) ([]byte, error) {
			if !exists(ctx, dev, ch) {
				return nil, ask.ErrGone
			}
			return a.cameraPicture(ctx, dev, ch)
		},
		Exists: exists,
		Used:   a.flowUses,
		Zone: func(ctx context.Context, dev string, ch int, id string) (zone.Zone, bool) {
			cs, err := ai.GetSettings(ctx, a.d.Store, dev, ch)
			if err == nil {
				for _, z := range zone.Areas(cs.Zones) {
					if z.ID == id {
						return z, true
					}
				}
			}
			return zone.Zone{}, false
		},
		Paused: func(ctx context.Context) bool { return ai.Paused(ctx, a.d.Store) },
		On: func(ctx context.Context, dev string, ch int) bool {
			cs, err := ai.GetSettings(ctx, a.d.Store, dev, ch)
			return err == nil && cs.Enabled
		},
		Begin: a.beginCloudEvent,
		End:   a.endCloudEvent,
	})
	a.cloudAI = r
	r.Start(ctx)
	return r.Stop
}

func (a *App) beginCloudEvent(ctx context.Context, c ask.Check, jpg []byte, at time.Time) int64 {
	e, err := a.d.Store.PutEvent(ctx, model.Event{DeviceID: c.DeviceID, Channel: c.Channel, Kind: model.EventOther, Start: at, Raw: c.Name, Source: model.SourceAI})
	if err != nil {
		a.log.Warn("ai cloud: event not stored", "err", err)
		return 0
	}
	if c.Zone != "" {
		e.Zones = []string{c.Zone}
	}
	if a.d.EventDir != "" && a.writeEventPicture(e.ID, jpg) == nil {
		e.Snapshot = a.d.Store.SetEventSnapshot(ctx, e.ID) == nil
	}
	a.publishEvent(e)
	return e.ID
}

func (a *App) endCloudEvent(ctx context.Context, id int64, at time.Time) {
	e, err := a.d.Store.GetEvent(ctx, id)
	if err != nil {
		return
	}
	snap := e.Snapshot
	e.End = at
	if e, err = a.d.Store.PutEvent(ctx, e); err == nil {
		e.Snapshot = e.Snapshot || snap
		a.publishEvent(e)
	}
}

func cloudErr(err error) error {
	var p *ask.Problem
	if errors.As(err, &p) {
		if len(p.Data) == 0 {
			return rpc.NewError(rpc.CodeInvalid, p.Msg)
		}
		return &rpc.Error{Code: rpc.CodeInvalid, Message: p.Msg, Data: p.Data}
	}
	if errors.Is(err, ask.ErrGone) {
		return rpc.NewError(rpc.CodeNotFound, "This camera no longer exists.")
	}
	return mapErr(err)
}

func (a *App) needCloud() (*ask.Runner, error) {
	if a.cloudAI == nil {
		return nil, errUnsupported
	}
	return a.cloudAI, nil
}

func errCloudNotAccepted() error {
	return rpc.NewError(rpc.CodeInvalid, "Confirm that pictures may be sent to this AI provider.")
}

func (a *App) cloudList(ctx context.Context) (any, error) {
	r, err := a.needCloud()
	if err != nil {
		return nil, err
	}
	services, err := r.Services(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	checks, err := r.Checks(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	states, today := r.States()
	out := rpc.AICloud{Services: []rpc.AICloudService{}, Checks: []rpc.AICloudCheckState{}}
	for _, s := range services {
		out.Services = append(out.Services, rpc.AICloudService{ID: s.ID, Kind: s.Kind, Name: s.Name, URL: s.URL, Model: s.Model, DailyMax: s.DailyMax, HasKey: r.HasKey(s.ID), Today: today[s.ID]})
	}
	for _, c := range checks {
		// Checks of a camera that was removed stay out of sight and unused.
		d, err := a.d.Store.GetDevice(ctx, c.DeviceID)
		if err != nil {
			continue
		}
		if _, err := findChannel(d, c.Channel); err != nil {
			continue
		}
		s := ask.StateOf(states, c)
		out.Checks = append(out.Checks, rpc.AICloudCheckState{AICloudCheck: rpc.AICloudCheck{ID: c.ID, Service: c.Service, Name: c.Name, Question: c.Question, Every: c.Every, Zone: c.Zone, Schedule: c.Schedule, Enabled: c.Enabled},
			DeviceID: c.DeviceID, Channel: c.Channel, LastAt: s.LastAt, Answer: string(s.Answer), Reason: s.Reason, Error: s.Error, Data: s.Data})
	}
	return out, nil
}

func (a *App) aiCloudList(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	return a.cloudList(ctx)
}

func (a *App) aiCloudServiceSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AICloudServiceSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !p.Accept {
		return nil, errCloudNotAccepted()
	}
	r, err := a.needCloud()
	if err != nil {
		return nil, err
	}
	s, err := r.PutService(ctx, ask.Service{ID: p.ID, Kind: p.Kind, Name: p.Name, URL: p.URL, Model: p.Model, DailyMax: p.DailyMax}, p.Key)
	if err != nil {
		return nil, cloudErr(err)
	}
	a.audit(ctx, x, "ai.cloud.service", s.Name, map[string]any{"kind": s.Kind, "url": s.URL, "model": s.Model, "dailyMax": s.DailyMax, "accepted": true})
	return a.cloudList(ctx)
}

func (a *App) aiCloudServiceRemove(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AICloudServiceID
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	r, err := a.needCloud()
	if err != nil {
		return nil, err
	}
	if err := r.RemoveService(ctx, p.ID); err != nil {
		return nil, cloudErr(err)
	}
	a.audit(ctx, x, "ai.cloud.service", p.ID, map[string]any{"removed": true})
	return a.cloudList(ctx)
}

func askCheck(dev string, ch int, c rpc.AICloudCheck) ask.Check {
	return ask.Check{ID: c.ID, DeviceID: dev, Channel: ch, Service: c.Service, Name: c.Name, Question: c.Question, Every: c.Every, Zone: c.Zone, Schedule: c.Schedule, Enabled: c.Enabled}
}

func (a *App) aiCloudChecksSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AICloudChecksSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Checks) > 0 && !p.Accept {
		return nil, errCloudNotAccepted()
	}
	r, err := a.needCloud()
	if err != nil {
		return nil, err
	}
	if err := a.cameraExists(ctx, p.DeviceID, p.Channel); err != nil {
		return nil, err
	}
	var cs []ask.Check
	for _, c := range p.Checks {
		cs = append(cs, askCheck(p.DeviceID, p.Channel, c))
	}
	if err := r.PutChecks(ctx, p.DeviceID, p.Channel, cs); err != nil {
		return nil, cloudErr(err)
	}
	a.audit(ctx, x, "ai.cloud.checks", p.DeviceID, map[string]any{"channel": p.Channel, "checks": len(cs), "accepted": p.Accept})
	return a.cloudList(ctx)
}

func (a *App) cameraExists(ctx context.Context, dev string, ch int) error {
	d, err := a.d.Store.GetDevice(ctx, dev)
	if err != nil {
		return mapErr(err)
	}
	_, err = findChannel(d, ch)
	return err
}

func (a *App) aiCloudChecksTest(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AICloudChecksTestParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !p.Accept {
		return nil, errCloudNotAccepted()
	}
	r, err := a.needCloud()
	if err != nil {
		return nil, err
	}
	t0 := time.Now()
	ans, err := r.Try(ctx, askCheck(p.DeviceID, p.Channel, p.Check))
	if err != nil {
		return nil, cloudErr(err)
	}
	return rpc.AICloudAnswer{Answer: string(ans.Verdict), Reason: ans.Reason, Ms: time.Since(t0).Milliseconds()}, nil
}
