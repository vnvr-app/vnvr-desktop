package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	// eventRetention is how long events are kept.
	eventRetention = 30 * 24 * time.Hour
	// maxEventsSpan bounds one events.list.
	maxEventsSpan = 31 * 24 * time.Hour
)

type eventSub struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Start begins the background work that outlives a call: one event
// subscription per device whose driver supports it, and the pruning of old
// events. Call it once after Register; Close stops it.
func (a *App) Start(ctx context.Context) error {
	now := time.Now()
	// Events left open by the last run will never get their end.
	if err := a.d.Store.EndOpenEvents(ctx, now); err != nil {
		return err
	}
	a.pruneEvents(ctx)
	a.alerts.Start(ctx)
	a.refreshAlertRules(ctx)
	a.startSecurity(ctx)
	a.startDebug(ctx)
	list, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return err
	}
	for i := range list {
		a.startEvents(&list[i])
	}
	a.evMu.Lock()
	defer a.evMu.Unlock()
	if a.evClosed {
		return nil
	}
	pctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	a.evPrune = &eventSub{cancel: cancel, done: done}
	go func() {
		defer close(done)
		tk := time.NewTicker(time.Hour)
		defer tk.Stop()
		over := time.NewTicker(overstayEvery)
		defer over.Stop()
		here := time.NewTicker(5 * time.Second)
		defer here.Stop()
		for {
			select {
			case <-pctx.Done():
				return
			case now := <-over.C:
				a.checkOverstay(pctx, now)
			case <-here.C:
				a.watchPresence()
			case <-tk.C:
				a.pruneEvents(pctx)
			}
		}
	}()
	return nil
}

func (a *App) pruneEvents(ctx context.Context) {
	n, err := a.d.Store.DeleteEventsBefore(ctx, time.Now().Add(-eventRetention))
	if err != nil {
		a.log.Warn("events: prune failed", "err", rpc.Redact(err.Error()))
	} else if n > 0 {
		a.log.Info("events: pruned", "count", n)
	}
	a.pruneEventPictures()
}

// startEvents subscribes to d's events if its driver can and the user did not
// turn them off. A subscription already running for d is left alone.
func (a *App) startEvents(d *model.Device) {
	drv, ok := a.d.Drivers.Get(d.Info.Vendor)
	if !ok {
		return
	}
	src, ok := drv.(drivers.EventSource)
	if !ok {
		return
	}
	creds, err := a.creds(d.ID)
	if err != nil {
		a.log.Warn("events: no credentials", "device", d.ID, "err", rpc.Redact(err.Error()))
		return
	}
	if a.awaitsPassword(context.Background(), d.ID, creds) {
		return
	}
	t := a.target(d, creds)

	a.evMu.Lock()
	defer a.evMu.Unlock()
	if a.evClosed || a.evSubs[d.ID] != nil || a.eventsOff(d) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sub := &eventSub{cancel: cancel, done: make(chan struct{})}
	a.evSubs[d.ID] = sub
	id := d.ID
	go func() {
		defer close(sub.done)
		failures := 0
		drivers.WatchEvents(ctx, src, t, func(e model.Event) { a.onEvent(id, e) }, drivers.WatchOptions{
			MinBackoff: a.d.EventBackoff,
			OnError: func(err error, retry time.Duration) {
				failures++
				msg := rpc.Redact(err.Error())
				switch {
				case errors.Is(err, drivers.ErrAuth), errors.Is(err, drivers.ErrLocked):
					a.log.Warn("events: login refused", "device", id, "err", msg, "retryIn", retry)
				case errors.Is(err, drivers.ErrUnsupported):
					a.log.Info("events: not supported by the device", "device", id, "retryIn", retry)
				case failures <= 3:
					a.log.Info("events: connection lost", "device", id, "err", msg, "retryIn", retry)
				default:
					a.log.Debug("events: connection lost", "device", id, "err", msg, "retryIn", retry)
				}
			},
		})
	}()
	a.log.Debug("events: subscribed", "device", id)
}

// stopEvents ends d's subscription and waits for it, so no event of a
// removed device is stored afterwards.
func (a *App) stopEvents(id string) {
	a.evMu.Lock()
	sub := a.evSubs[id]
	delete(a.evSubs, id)
	a.evMu.Unlock()
	if sub != nil {
		sub.cancel()
		<-sub.done
	}
}

// closeEvents stops every subscription and the pruning.
func (a *App) closeEvents() {
	a.evMu.Lock()
	a.evClosed = true
	subs := a.evSubs
	a.evSubs = map[string]*eventSub{}
	if a.evPrune != nil {
		subs["\x00prune"] = a.evPrune
		a.evPrune = nil
	}
	a.evMu.Unlock()
	for _, s := range subs {
		s.cancel()
	}
	for _, s := range subs {
		<-s.done
	}
}

func (a *App) onEvent(deviceID string, e model.Event) {
	e.DeviceID = deviceID
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// The recorder still reports cameras the user removed from it: those are
	// neither kept nor announced.
	if d, err := a.d.Store.GetDevice(ctx, deviceID); err == nil && slices.Contains(d.Info.Removed, e.Channel) {
		return
	}
	stored, changed, err := a.repeats.put(ctx, a.d.Store, e)
	if err != nil {
		a.log.Warn("events: store failed", "device", deviceID, "err", rpc.Redact(err.Error()))
		return
	}
	if !changed {
		return
	}
	a.publishEvent(stored)
	if stored.End.IsZero() && !stored.Snapshot && a.wantsEventSnapshot(stored) {
		go a.captureEventSnapshot(stored)
	}
}

// eventSnapGap is the shortest time between two event pictures of a channel:
// a busy camera raises events every few seconds and recorders serve one
// snapshot at a time.
const eventSnapGap = 15 * time.Second

func (a *App) wantsEventSnapshot(e model.Event) bool {
	if a.d.EventDir == "" || e.Channel <= 0 || e.Source == model.SourceAI {
		return false
	}
	switch e.Kind {
	case model.EventVideoLoss:
		return false // there is nothing to see
	case model.EventMotion, model.EventOther:
		// These come all day and say little: pictured only for an alert
		// about to be sent with it.
		if !a.alerts.Awaits(e.ID) {
			return false
		}
	}
	key := fmt.Sprintf("%s:%d", e.DeviceID, e.Channel)
	now := time.Now()
	if v, ok := a.evSnapAt.Load(key); ok && now.Sub(v.(time.Time)) < eventSnapGap {
		return false
	}
	a.evSnapAt.Store(key, now)
	return true
}

func (a *App) writeEventPicture(id int64, jpg []byte) error {
	return a.d.Pictures.Write(a.d.EventDir, fmt.Sprintf("%d.jpg", id), jpg)
}

// eventPicture reads the stored picture of event id.
func (a *App) eventPicture(id int64) ([]byte, error) {
	if a.d.EventDir == "" {
		return nil, os.ErrNotExist
	}
	return a.d.Pictures.Read(a.d.EventDir, fmt.Sprintf("%d.jpg", id))
}

// captureEventSnapshot asks the device for a picture of the event's channel
// and stores it; the event is then sent again with Snapshot set.
func (a *App) captureEventSnapshot(e model.Event) {
	ctx, cancel := context.WithTimeout(context.Background(), a.d.ProbeTimeout+2*time.Second)
	defer cancel()
	d, drv, t, err := a.loadDevice(ctx, e.DeviceID)
	if err != nil {
		return
	}
	m, _ := a.snapMu.LoadOrStore(d.ID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	// A picture may have waited for others of the same device.
	if a.eventsOff(d) {
		mu.Unlock()
		return
	}
	sctx, scancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	img, err := drv.Snapshot(sctx, t, e.Channel)
	scancel()
	mu.Unlock()
	if err != nil || len(img) == 0 {
		a.log.Debug("events: no picture", "device", e.DeviceID, "channel", e.Channel, "err", errText(err))
		return
	}
	if blackPicture(img) {
		a.log.Debug("events: black picture dropped", "device", e.DeviceID, "channel", e.Channel)
		return
	}
	// Turned off while the device was answering: the picture is dropped.
	a.evOff.RLock()
	defer a.evOff.RUnlock()
	if a.eventsOff(d) {
		return
	}
	if err := a.writeEventPicture(e.ID, img); err != nil {
		return
	}
	if err := a.d.Store.SetEventSnapshot(ctx, e.ID); err != nil {
		return
	}
	// Send the latest state: the event may have ended meanwhile.
	if cur, err := a.d.Store.GetEvent(ctx, e.ID); err == nil {
		a.publishEvent(cur)
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return rpc.Redact(err.Error())
}

func (a *App) eventsSnapshot(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.EventsSnapshotParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.ID <= 0 {
		return nil, invalid("Invalid parameters")
	}
	e, err := a.d.Store.GetEvent(ctx, p.ID)
	if err != nil {
		return nil, mapErr(err)
	}
	if !e.Snapshot {
		return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this event")
	}
	img, err := a.eventPicture(e.ID)
	if err != nil {
		return nil, rpc.NewError(rpc.CodeNotFound, "No picture for this event")
	}
	mime := http.DetectContentType(img)
	if !strings.HasPrefix(mime, "image/") {
		mime = "image/jpeg"
	}
	return rpc.SnapshotResult{Mime: mime, Data: img}, nil
}

// pruneEventPictures removes pictures older than the events they belong to.
func (a *App) pruneEventPictures() {
	if a.d.EventDir == "" {
		return
	}
	a.d.Pictures.RemoveOlder(a.d.EventDir, time.Now().Add(-eventRetention-24*time.Hour))
}

func (a *App) eventsList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.EventsListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.From.IsZero() || !p.To.After(p.From) || p.To.Sub(p.From) > maxEventsSpan ||
		p.Channel < 0 || (p.Channel > 0 && p.DeviceID == "") || p.Limit < 0 || p.Limit > 1000 {
		return nil, invalid("Invalid parameters")
	}
	if p.Kind != "" && !slices.Contains(model.EventKinds, p.Kind) {
		return nil, invalid("Invalid parameters")
	}
	if p.Source != "" && p.Source != model.SourceAI && p.Source != "device" {
		return nil, invalid("Invalid parameters")
	}
	if p.Limit == 0 {
		p.Limit = 200
	}
	list, err := a.d.Store.ListEvents(ctx, store.EventQuery{
		DeviceID: p.DeviceID, Channel: p.Channel, Kind: p.Kind, Source: p.Source, From: p.From, To: p.To, Limit: p.Limit,
	})
	if err != nil {
		return nil, err
	}
	a.fillPeople(list)
	return rpc.EventsListResult{Events: list}, nil
}
