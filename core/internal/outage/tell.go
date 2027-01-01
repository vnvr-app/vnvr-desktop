package outage

import (
	"context"
	"slices"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// tell raises the notices and sends the messages that are due. m.mu is held.
func (m *Monitor) tell(ctx context.Context, now time.Time) {
	for _, it := range m.items {
		if it.noteBad {
			m.o.Notice(m.batch(TellUnstable, []store.Outage{it.flapRow}))
		}
		if it.noteOK {
			m.o.Notice(m.batch(TellSteady, []store.Outage{it.flapRow}))
		}
		it.noteBad, it.noteOK = false, false
	}
	lost, back := m.due(now, func(r *store.Outage) *int { return &r.Noticed })
	for _, b := range []struct {
		tell string
		rows []*store.Outage
	}{{TellLost, lost}, {TellBack, back}} {
		if len(b.rows) == 0 {
			continue
		}
		m.o.Notice(m.batch(b.tell, values(b.rows)))
		for _, r := range b.rows {
			r.Noticed |= bitFor(b.tell)
			m.put(ctx, r)
		}
	}
	m.send(ctx, now)
	m.tidyRows()
}

// bitFor: a return also covers a loss nobody was told of.
func bitFor(tell string) int {
	if tell == TellBack {
		return told
	}
	return bitLost
}

func (m *Monitor) batch(tell string, rows []store.Outage) Batch {
	b := Batch{Tell: tell, Items: rows, Machine: m.o.Machine, Wait: time.Duration(m.cfg.WaitSec) * time.Second}
	if tell == TellLost && len(rows) > 1 {
		b.All = true
		for id, s := range m.devs {
			if it := m.items[key(KindDevice, id, 0)]; s.have && !s.last.Skip && (s.last.Up || it == nil || it.bad.IsZero()) {
				b.All = false
			}
		}
	}
	return b
}

func values(rows []*store.Outage) []store.Outage {
	out := make([]store.Outage, len(rows))
	for i, r := range rows {
		out[i] = *r
	}
	slices.SortFunc(out, func(a, b store.Outage) int { return int(a.ID - b.ID) })
	return out
}

// due are the losses and the returns to tell now, by the bits flag points at.
// They wait for others that are about to follow: a switch that dies takes its
// cameras with it within seconds, but not in the same look.
func (m *Monitor) due(now time.Time, flag func(*store.Outage) *int) (lost, back []*store.Outage) {
	for _, r := range m.rows {
		f := *flag(r)
		switch {
		case r.Muted:
		case r.End.IsZero() && f&bitLost == 0:
			lost = append(lost, r)
		case !r.End.IsZero() && f&bitBack == 0:
			back = append(back, r)
		}
	}
	first := func(rows []*store.Outage, at func(*store.Outage) time.Time) time.Time {
		t := at(rows[0])
		for _, r := range rows {
			if x := at(r); x.Before(t) {
				t = x
			}
		}
		return t.Add(together)
	}
	if len(lost) > 0 {
		by := first(lost, func(r *store.Outage) time.Time { return r.Start })
		for _, it := range m.items {
			if it.open == nil && !it.bad.IsZero() && !it.bad.After(by) {
				lost = nil
				break
			}
		}
	}
	if len(back) > 0 {
		by := first(back, func(r *store.Outage) time.Time { return r.End })
		for _, it := range m.items {
			if it.open != nil && !it.open.Muted && !it.ok.IsZero() && !it.ok.After(by) {
				back = nil
				break
			}
		}
	}
	return lost, back
}

// send hands the messages that are due to Options.Send in the background.
// What could not be sent, or falls in the quiet hours, stays due. m.mu is held.
func (m *Monitor) send(ctx context.Context, now time.Time) {
	if !m.cfg.Send || m.o.Send == nil {
		// Turning messages on later does not send old news.
		for _, r := range m.rows {
			bit := bitLost
			if !r.End.IsZero() {
				bit = told
			}
			if r.Sent|bit != r.Sent {
				r.Sent |= bit
				m.put(ctx, r)
			}
		}
		for _, it := range m.items {
			it.tellBad, it.tellOK = false, false
		}
		return
	}
	for _, r := range m.rows {
		if !r.End.IsZero() && r.Sent != told && now.Sub(r.End) > stale {
			r.Sent = told
			m.put(ctx, r)
		}
	}
	if m.sending || now.Before(m.sendAt) || m.cfg.quiet(now.Local()) {
		return
	}
	type out struct {
		b    Batch
		done func()
	}
	var outs []out
	lost, back := m.due(now, func(r *store.Outage) *int { return &r.Sent })
	for _, x := range []struct {
		tell string
		rows []*store.Outage
	}{{TellLost, lost}, {TellBack, back}} {
		if len(x.rows) == 0 {
			continue
		}
		outs = append(outs, out{m.batch(x.tell, values(x.rows)), func() {
			for _, r := range x.rows {
				r.Sent |= bitFor(x.tell)
				m.put(context.WithoutCancel(ctx), r) // it was sent: remember it even while stopping
			}
		}})
	}
	for _, it := range m.items {
		if it.tellBad {
			outs = append(outs, out{m.batch(TellUnstable, []store.Outage{it.flapRow}), func() { it.tellBad = false }})
		}
		if it.tellOK {
			outs = append(outs, out{m.batch(TellSteady, []store.Outage{it.flapRow}), func() { it.tellOK = false }})
		}
	}
	if len(outs) == 0 {
		return
	}
	m.sending = true
	to := slices.Clone(m.cfg.To)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		// A message on its way when VNVR stops may have arrived already: cut
		// off, it would be sent again after the restart. It gets a moment.
		sctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		defer cancel()
		defer context.AfterFunc(ctx, func() { time.AfterFunc(stopGrace, cancel) })()
		for _, x := range outs {
			if ctx.Err() != nil {
				break
			}
			err := m.o.Send(sctx, to, x.b)
			m.mu.Lock()
			if err != nil {
				if m.failed == 0 {
					m.o.Logger.Warn("outages: message not sent, trying again later", "err", err)
				}
				m.sendAt = m.now().Add(min(resend<<min(m.failed, 4), resendMax))
				m.failed++
				m.mu.Unlock()
				break
			}
			m.failed = 0
			x.done()
			m.mu.Unlock()
		}
		m.mu.Lock()
		m.sending = false
		m.tidyRows()
		m.mu.Unlock()
	}()
}
