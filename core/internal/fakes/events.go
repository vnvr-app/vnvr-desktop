package fakes

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

var _ drivers.EventSource = (*Driver)(nil)

// Events implements drivers.EventSource: it emits what Emit sends and, with
// EventEvery set, a made-up motion event that lasts a few seconds.
func (d *Driver) Events(ctx context.Context, t drivers.Target, emit func(model.Event)) error {
	if err := d.check(t); err != nil {
		return err
	}
	if d.VendorName == model.VendorRTSP {
		return drivers.ErrUnsupported
	}
	ch := make(chan model.Event, 16)
	d.evMu.Lock()
	if d.evSubs == nil {
		d.evSubs = map[int]func(model.Event){}
	}
	id := d.evNext
	d.evNext++
	d.evSubs[id] = func(e model.Event) {
		select {
		case ch <- e:
		default:
		}
	}
	d.evMu.Unlock()
	defer func() {
		d.evMu.Lock()
		delete(d.evSubs, id)
		d.evMu.Unlock()
	}()

	var tick <-chan time.Time
	if d.EventEvery > 0 {
		tk := time.NewTicker(d.EventEvery)
		defer tk.Stop()
		tick = tk.C
	}
	tr := drivers.NewEventTracker(emit, 0)
	defer tr.Close()
	var end <-chan time.Time
	var open int
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case e := <-ch:
			emit(e)
		case <-tick:
			if open == 0 {
				open = 1 + rand.IntN(d.count())
				tr.Active(open, model.EventMotion, "FakeMotion")
				end = time.After(time.Duration(2+rand.IntN(6)) * time.Second)
			}
		case <-end:
			tr.Inactive(open, model.EventMotion, "FakeMotion")
			open, end = 0, nil
		}
	}
}

// Emit sends e to every open subscription of this driver (DeviceID is
// ignored: the app fills it in).
func (d *Driver) Emit(e model.Event) {
	d.evMu.Lock()
	defer d.evMu.Unlock()
	for _, f := range d.evSubs {
		f(e)
	}
}

// EventSubscribers counts open subscriptions.
func (d *Driver) EventSubscribers() int {
	d.evMu.Lock()
	defer d.evMu.Unlock()
	return len(d.evSubs)
}
