package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// The switch of a device's own events. Off closes the subscription, so
// neither the device nor this computer works for them, and nothing is stored,
// announced or pictured. VNVR's own AI events are not the device's.

// eventsOff reads the switch as it is stored: d may have been read before the
// user changed it.
func (a *App) eventsOff(d *model.Device) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cur, err := a.d.Store.GetDevice(ctx, d.ID)
	if errors.Is(err, store.ErrNotFound) {
		return true // removed meanwhile
	}
	if err != nil {
		return d.EventsOff
	}
	return cur.EventsOff
}

func (a *App) devicesEventsSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DevicesEventsSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	// Once saved it must be carried out, even when the caller is gone.
	ctx = context.WithoutCancel(ctx)
	a.evSet.Lock()
	defer a.evSet.Unlock()
	d, err := a.d.Store.GetDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, mapErr(err)
	}
	// Saved before the subscription is touched: a restart of it at the same
	// time (a new address, a refresh) either sees the switch or is stopped here.
	a.evOff.Lock()
	err = a.d.Store.SetDeviceEventsOff(ctx, d.ID, !p.On)
	a.evOff.Unlock()
	if err != nil {
		return nil, mapErr(err)
	}
	d.EventsOff = !p.On
	if p.On {
		a.startEvents(d)
	} else {
		a.stopEvents(d.ID)
		a.endDeviceEvents(ctx, d.ID)
		a.repeats.forget(d.ID)
		a.alerts.ForgetTroubles(d.ID)
	}
	a.log.Info("events: of the device turned", "id", d.ID, "on", p.On)
	a.notify(rpc.NotifyDevicesChanged, nil)
	a.withCaps(d)
	return rpc.DeviceResult{Device: *d}, nil
}

// endDeviceEvents ends what the closed subscription left open. Drivers end
// their events themselves; this is for an end that could not be stored.
func (a *App) endDeviceEvents(ctx context.Context, id string) {
	ids, err := a.d.Store.EndDeviceEvents(ctx, id, time.Now())
	if err != nil {
		a.log.Warn("events: open ones not ended", "device", id, "err", rpc.Redact(err.Error()))
		return
	}
	for _, n := range ids {
		if e, err := a.d.Store.GetEvent(ctx, n); err == nil {
			a.publishEvent(e)
		}
	}
}

func (a *App) devicesEventsGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.DeviceIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	d, err := a.d.Store.GetDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, mapErr(err)
	}
	out := rpc.DeviceEventsInfo{On: !d.EventsOff, Recording: []rpc.DeviceEventsChannel{}, Alerts: []int{}, Flows: []rpc.DeviceEventsFlow{}, Clips: []int{}}
	if err := a.eventRecordings(ctx, d, &out); err != nil {
		return nil, err
	}
	rules, err := a.loadAlertRules(ctx)
	if err != nil {
		return nil, err
	}
	set := alerts.NewSet(rules)
	alerting := func(ch int) bool {
		r, ok := set.For(d.ID, ch, alerts.ScopeCamera)
		return ok && r.Enabled && len(r.Kinds) > 0
	}
	for _, ch := range d.Channels {
		if alerting(ch.Index) {
			out.Alerts = append(out.Alerts, ch.Index)
		}
	}
	if len(out.Alerts) == 0 && alerting(alerts.DeviceChannel) {
		out.Alerts = append(out.Alerts, alerts.DeviceChannel)
	}
	if h := a.flows.Load(); h != nil {
		h.mu.Lock()
		for i := range h.list {
			if f := &h.list[i]; f.HearsDevice(d.ID) {
				out.Flows = append(out.Flows, rpc.DeviceEventsFlow{ID: f.ID, Name: f.Name})
			}
		}
		h.mu.Unlock()
	}
	if o := a.offsite.Load(); o != nil {
		c := o.Config(ctx)
		for _, ch := range d.Channels {
			if c.Clips(d.ID, ch.Index) {
				out.Clips = append(out.Clips, ch.Index)
			}
		}
	}
	return out, nil
}

// eventRecordings adds the channels of d that record around events.
func (a *App) eventRecordings(ctx context.Context, d *model.Device, out *rpc.DeviceEventsInfo) error {
	if a.rec == nil {
		return nil
	}
	if c, err := a.rec.GetConfig(ctx); err != nil || !c.Enabled {
		return err
	}
	for _, ch := range d.Channels {
		cs, err := a.rec.GetChannel(ctx, d.ID, ch.Index)
		if err != nil {
			return err
		}
		around := cs.Mode == recorder.ModeEvents || cs.Mode == recorder.ModeSchedule && strings.IndexByte(cs.Schedule, byte(recorder.WindowEvents)) >= 0
		if !cs.Enabled || !around || len(cs.EventKinds) == 0 {
			continue
		}
		x := rpc.DeviceEventsChannel{Channel: ch.Index}
		if s, err := ai.GetSettings(ctx, a.d.Store, d.ID, ch.Index); err == nil && s.Enabled && a.ai != nil {
			x.AI = slices.ContainsFunc(cs.EventKinds, alerts.FromAI)
		}
		out.Recording = append(out.Recording, x)
	}
	return nil
}
