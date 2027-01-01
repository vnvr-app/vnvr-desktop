package outage

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	// every is how often devices are asked whether they answer.
	every = 30 * time.Second
	// statesEvery is how often a recorder is asked about its cameras, and
	// linkEvery a device reached through a vendor's cloud, where every
	// question is slow.
	statesEvery = time.Minute
	linkEvery   = 2 * time.Minute
	// stable is how long something must be back before it counts.
	stable = time.Minute
	// together: losses (or returns) this close make one message.
	together = time.Minute
	// A thing lost flaps times within flapSpan is unstable: one message says
	// so, then none until it was steady for steadyFor.
	flaps     = 3
	flapSpan  = time.Hour
	steadyFor = 30 * time.Minute
	// gone is a silence of VNVR long enough to put in the history.
	gone = 3 * time.Minute
	// stale is how old an untold return may get, when nothing could be sent.
	stale = 24 * time.Hour
	keep  = 365 * 24 * time.Hour
	// resend spaces tries after a message could not be sent at all.
	resend    = time.Minute
	resendMax = 10 * time.Minute
	stopGrace = 5 * time.Second // for a message on its way when VNVR stops
	roundWait = 12 * time.Second
	// atOnce bounds the devices asked at the same time.
	atOnce = 16

	bitLost, bitBack = 1, 2
	told             = bitLost | bitBack
)

// Result is what one look at a device found.
type Result struct {
	// Skip: not to be judged now (waiting for its password, restarting on
	// the user's order, a camera of this computer).
	Skip bool
	Up   bool
	// Refused: the device answers, but not to this login.
	Refused bool
	// States is nil when not asked or not known.
	States *drivers.ChannelStates
}

// Recording is the state of recording on this computer.
type Recording struct {
	Full, Away bool
	Folder     string
	// Stopped are the cameras that should be recorded now and are not.
	Stopped []Ref
	// Idle are those not to be recorded at this hour: whether recording works
	// again is not known. NotWanted are no longer recorded at all.
	Idle, NotWanted []Ref
	// Off: recording is turned off. Unknown: nothing could be read.
	Off, Unknown bool
}

// Store is what the monitor keeps its things in.
type Store interface {
	store.Outages
	ListDevices(ctx context.Context) ([]model.Device, error)
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Options build a Monitor. Store and Probe are required.
type Options struct {
	Store Store
	// Probe looks at a device; states asks for its cameras too.
	Probe func(ctx context.Context, d model.Device, states bool) Result
	// Recording is nil when this computer cannot record.
	Recording func(ctx context.Context) Recording
	// Send delivers a message to the accounts (none: all). An error means
	// that nobody got it: it is tried again later.
	Send func(ctx context.Context, to []Target, b Batch) error
	// Notice puts a batch in the notification centre.
	Notice  func(b Batch)
	Changed func() // what Status returns changed
	Machine string
	// Restored: the store is an older one just put back, so the time since
	// its last entry was not an outage.
	Restored bool
	Logger   *slog.Logger
	Now      func() time.Time
}

type item struct {
	kind     string
	deviceID string
	channel  int

	bad     time.Time // first seen lost; zero: fine
	ok      time.Time // while open: first seen back
	open    *store.Outage
	drops   []time.Time // when it was lost lately
	flap    bool
	closed  time.Time // end of its last outage
	flapRow store.Outage
	tellBad bool // the unstable message is due
	tellOK  bool // the steady message is due
	noteBad bool // the same for the notification centre
	noteOK  bool
}

type device struct {
	last     Result
	have     bool
	busy     bool
	statesAt time.Time
	lookAt   time.Time
}

// Monitor watches. Create it with New, then Run.
type Monitor struct {
	o Options

	mu      sync.Mutex
	cfg     Config
	loaded  bool
	items   map[string]*item
	devs    map[string]*device
	list    []model.Device
	rows    map[int64]*store.Outage // open or not fully told
	seen    map[string][]int        // cameras seen with a picture at least once
	round   time.Time
	alive   time.Time
	pruned  time.Time
	slept   *store.Outage // the last sleep
	sending bool
	sendAt  time.Time // not before, after a failure
	failed  int       // messages not sent in a row
	wg      sync.WaitGroup
}

// New returns a Monitor.
func New(o Options) *Monitor {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Notice == nil {
		o.Notice = func(Batch) {}
	}
	if o.Changed == nil {
		o.Changed = func() {}
	}
	return &Monitor{o: o, cfg: Default(), items: map[string]*item{}, devs: map[string]*device{}, rows: map[int64]*store.Outage{}, seen: map[string][]int{}}
}

func (m *Monitor) now() time.Time { return m.o.Now().Round(0) } // wall clock: it runs on during sleep

func key(kind, dev string, ch int) string { return fmt.Sprintf("%s:%s:%d", kind, dev, ch) }

func (m *Monitor) item(kind, dev string, ch int) *item {
	k := key(kind, dev, ch)
	it := m.items[k]
	if it == nil {
		it = &item{kind: kind, deviceID: dev, channel: ch}
		m.items[k] = it
	}
	return it
}

// Run watches until ctx ends.
func (m *Monitor) Run(ctx context.Context) {
	m.Start(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		m.Round(ctx)
		select {
		case <-ctx.Done():
			m.Stop()
			return
		case <-t.C:
		}
	}
}

type aliveMark struct {
	At    time.Time `json:"at"`
	Clean bool      `json:"clean"`
}

// Start reads the settings and the outages that were going on, and notes how
// long VNVR was not running.
func (m *Monitor) Start(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked(ctx)
	now := m.now()
	recent, err := m.o.Store.RecentOutages(ctx, now.Add(-flapSpan))
	if err != nil {
		m.o.Logger.Warn("outages: cannot read the history", "err", err)
	}
	for _, r := range recent {
		if r.Kind == KindVNVR {
			if r.Noticed != told || r.Sent != told {
				m.rows[r.ID] = &r
			}
			continue
		}
		it := m.item(r.Kind, r.DeviceID, r.Channel)
		m.rows[r.ID] = &r
		if r.End.IsZero() {
			it.open, it.bad = &r, r.Start
		} else {
			it.closed = r.End
		}
		if now.Sub(r.Start) < flapSpan {
			it.drops = append(it.drops, r.Start)
		}
		if r.Muted {
			it.flap, it.flapRow = true, r
		}
	}
	m.tidyRows()
	var mark aliveMark
	if s, err := m.o.Store.GetSetting(ctx, aliveKey); err == nil && !m.o.Restored && json.Unmarshal([]byte(s), &mark) == nil && !mark.At.IsZero() && now.Sub(mark.At) >= gone {
		m.away(ctx, mark.At, now, mark.Clean, ReasonStopped)
	}
	m.markAlive(ctx, now, false)
}

// away puts a time VNVR did not run in the history. Only when it was cut off
// (power, a crash) is it worth a message: nobody needs to hear that they
// closed the app.
func (m *Monitor) away(ctx context.Context, from, to time.Time, onPurpose bool, reason string) {
	if !m.cfg.Enabled {
		return
	}
	if p := m.slept; reason == ReasonSleep && p != nil && from.Sub(p.End) < 2*gone {
		p.End = to // a sleeping computer wakes for a moment now and then
		m.put(ctx, p)
		return
	}
	r := store.Outage{Kind: KindVNVR, Device: m.o.Machine, Start: from, End: to}
	if onPurpose {
		r.Reason, r.Noticed, r.Sent = reason, told, told
	}
	m.put(ctx, &r)
	if !onPurpose {
		m.rows[r.ID] = &r
	} else if reason == ReasonSleep {
		m.slept = &r
	}
}

// Stop notes that VNVR was closed in order.
func (m *Monitor) Stop() {
	m.wg.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	m.markAlive(ctx, m.now(), true)
}

func (m *Monitor) markAlive(ctx context.Context, now time.Time, clean bool) {
	if !clean && now.Sub(m.alive) < time.Minute && !now.Before(m.alive) {
		return
	}
	m.alive = now
	b, _ := json.Marshal(aliveMark{At: now.UTC(), Clean: clean})
	if err := m.o.Store.SetSetting(ctx, aliveKey, string(b)); err != nil {
		m.o.Logger.Debug("outages: cannot save the time", "err", err)
	}
}

func (m *Monitor) loadLocked(ctx context.Context) {
	if m.loaded {
		return
	}
	m.loaded = true
	if s, err := m.o.Store.GetSetting(ctx, SettingKey); err == nil && s != "" {
		c := Default()
		if json.Unmarshal([]byte(s), &c) == nil && c.Normalize() == nil {
			m.cfg = c
		} else {
			m.o.Logger.Warn("outages: saved settings unreadable, using defaults")
		}
	}
	if s, err := m.o.Store.GetSetting(ctx, seenKey); err == nil && s != "" {
		_ = json.Unmarshal([]byte(s), &m.seen)
		if m.seen == nil {
			m.seen = map[string][]int{}
		}
	}
}

// Config returns the settings.
func (m *Monitor) Config(ctx context.Context) Config {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadLocked(ctx)
	return m.cfg
}

// SetConfig checks and saves the settings. What is no longer watched is
// closed without a word.
func (m *Monitor) SetConfig(ctx context.Context, c Config) error {
	if err := c.Normalize(); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.loadLocked(ctx)
	if err := m.o.Store.SetSetting(ctx, SettingKey, string(b)); err != nil {
		m.mu.Unlock()
		return err
	}
	m.cfg = c
	m.sendAt = time.Time{}
	m.dropUnwatched(ctx, m.now())
	m.mu.Unlock()
	m.o.Changed()
	return nil
}

// Round looks at every device once and tells what changed.
func (m *Monitor) Round(ctx context.Context) {
	list, err := m.o.Store.ListDevices(ctx)
	if err != nil {
		return
	}
	m.mu.Lock()
	m.loadLocked(ctx)
	now := m.now()
	if d := now.Sub(m.round); !m.round.IsZero() && (d >= gone || d < -time.Minute) {
		// The computer slept, or its clock was set: what was seen before
		// says nothing about now.
		if d > 0 {
			m.away(ctx, m.round, now, true, ReasonSleep)
		}
		m.devs = map[string]*device{}
		for _, it := range m.items {
			it.ok = time.Time{}
			if it.open == nil {
				it.bad = time.Time{}
			}
		}
	}
	m.round = now
	m.markAlive(ctx, now, false)
	if now.Sub(m.pruned) >= 24*time.Hour {
		m.pruned = now
		_ = m.o.Store.DeleteOutagesBefore(ctx, now.Add(-keep))
	}
	m.list = list
	m.dropUnwatched(ctx, now)
	on := m.cfg.Enabled
	var looks sync.WaitGroup
	if on {
		sem := make(chan struct{}, atOnce)
		for _, d := range list {
			if m.cfg.offDevice(d.ID) {
				continue
			}
			s := m.devs[d.ID]
			if s == nil {
				s = &device{}
				m.devs[d.ID] = s
			}
			link := d.Link != model.LinkDirect
			pause := time.Duration(0)
			if link && s.have && s.last.Up {
				pause = linkEvery
			} else if link {
				pause = statesEvery
			}
			if s.busy || !s.lookAt.IsZero() && now.Sub(s.lookAt) < pause {
				continue
			}
			s.busy, s.lookAt = true, now
			states := link || len(d.Channels) > 1 && now.Sub(s.statesAt) >= statesEvery
			looks.Add(1)
			m.wg.Add(1)
			go func() {
				defer m.wg.Done()
				defer looks.Done()
				sem <- struct{}{}
				r := m.o.Probe(ctx, d, states)
				<-sem
				m.took(ctx, s, r, states, now)
			}()
		}
	}
	m.mu.Unlock()
	if !on {
		return
	}
	done := make(chan struct{})
	go func() { looks.Wait(); close(done) }()
	t := time.NewTimer(roundWait) // a slow one counts in a later round
	select {
	case <-done:
	case <-t.C:
	case <-ctx.Done():
	}
	t.Stop()
	if ctx.Err() != nil {
		return
	}
	var rec *Recording
	if m.o.Recording != nil {
		r := m.o.Recording(ctx)
		rec = &r
	}
	m.mu.Lock()
	changed := m.judge(ctx, now, rec)
	m.tell(ctx, now)
	m.mu.Unlock()
	if changed {
		m.o.Changed()
	}
}

func (m *Monitor) took(ctx context.Context, s *device, r Result, asked bool, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.busy = false
	if ctx.Err() != nil {
		return
	}
	switch {
	case !r.Up || r.Skip:
		// Its cameras are asked anew once it is back.
		r.States, s.statesAt = nil, time.Time{}
	case asked:
		s.statesAt = now
		if r.States == nil && !r.Refused {
			r.States = s.last.States // one missed answer is no news
		}
	default:
		r.States, r.Refused = s.last.States, s.last.Refused
	}
	s.last, s.have = r, true
}

// judge turns what was seen into outages that start and end. m.mu is held.
func (m *Monitor) judge(ctx context.Context, now time.Time, rec *Recording) bool {
	changed, newSeen := false, false
	bad := map[string]bool{} // device id or device:channel not fine
	for _, d := range m.list {
		if m.cfg.offDevice(d.ID) {
			continue
		}
		s := m.devs[d.ID]
		if s == nil || !s.have {
			bad[d.ID] = true
			continue
		}
		it := m.item(KindDevice, d.ID, 0)
		if s.last.Skip {
			bad[d.ID] = true
			changed = m.unknown(it) || changed
			continue
		}
		changed = m.observe(ctx, it, !s.last.Up, now, store.Outage{Device: d.Name, Cameras: len(d.Channels)}) || changed
		if !s.last.Up {
			bad[d.ID] = true
			for _, c := range d.Channels {
				m.unknown(m.item(KindCamera, d.ID, c.Index))
			}
			continue
		}
		if len(d.Channels) < 2 {
			continue
		}
		for _, c := range d.Channels {
			if m.cfg.offCamera(d.ID, c.Index) {
				continue
			}
			it := m.item(KindCamera, d.ID, c.Index)
			st := drivers.StateUnknown
			if s.last.States != nil {
				st = s.last.States.Of(c.Index)
			}
			if st == drivers.StateUp && !slices.Contains(m.seen[d.ID], c.Index) {
				m.seen[d.ID] = append(m.seen[d.ID], c.Index)
				newSeen = true
			}
			switch {
			case st == drivers.StateUp:
				changed = m.observe(ctx, it, false, now, store.Outage{}) || changed
			case st == drivers.StateDown && (it.open != nil || slices.Contains(m.seen[d.ID], c.Index)):
				// An input that never had a picture has no camera on it.
				bad[key("", d.ID, c.Index)] = true
				changed = m.observe(ctx, it, true, now, store.Outage{Device: d.Name, Camera: c.Name}) || changed
			case st == drivers.StateUnused && it.open != nil:
				m.end(ctx, it, now, ReasonRemoved)
				changed = true
			default:
				changed = m.unknown(it) || changed
			}
		}
	}
	if newSeen {
		if b, err := json.Marshal(m.seen); err == nil {
			_ = m.o.Store.SetSetting(ctx, seenKey, string(b))
		}
	}
	if rec != nil && rec.Off {
		for _, it := range m.items {
			if it.kind == KindDiskFull || it.kind == KindDiskAway || it.kind == KindRecording {
				changed = m.notWanted(ctx, it, now) || changed
			}
		}
	} else if rec != nil && !rec.Unknown {
		changed = m.observe(ctx, m.item(KindDiskFull, "", 0), rec.Full, now, store.Outage{Device: rec.Folder}) || changed
		changed = m.observe(ctx, m.item(KindDiskAway, "", 0), rec.Away, now, store.Outage{Device: rec.Folder}) || changed
		for _, d := range m.list {
			for _, c := range d.Channels {
				it := m.item(KindRecording, d.ID, c.Index)
				switch {
				case m.cfg.offDevice(d.ID) || m.cfg.offCamera(d.ID, c.Index):
				case slices.Contains(rec.NotWanted, Ref{d.ID, c.Index}):
					changed = m.notWanted(ctx, it, now) || changed
				case slices.Contains(rec.Idle, Ref{d.ID, c.Index}):
					m.unknown(it)
				case rec.Full || bad[d.ID] || bad[key("", d.ID, c.Index)]:
					m.unknown(it) // told already, as the cause
				default:
					changed = m.observe(ctx, it, slices.Contains(rec.Stopped, Ref{d.ID, c.Index}), now, store.Outage{Device: d.Name, Camera: c.Name}) || changed
				}
			}
		}
	}
	for _, it := range m.items {
		if it.flap && it.open == nil && now.Sub(it.closed) >= steadyFor {
			it.flap, it.drops = false, nil
			it.tellOK, it.tellBad, it.noteOK = !it.tellBad, false, true
		}
	}
	return changed
}

// notWanted ends, without a message, a recording outage the user ended by
// turning that recording off.
func (m *Monitor) notWanted(ctx context.Context, it *item, now time.Time) bool {
	if it.open == nil {
		return m.unknown(it)
	}
	m.end(ctx, it, now, ReasonOff)
	return true
}

// unknown forgets a loss that was not certain yet.
func (m *Monitor) unknown(it *item) bool {
	was := it.bad
	it.ok = time.Time{}
	if it.open == nil {
		it.bad = time.Time{}
	}
	return was != it.bad
}

// observe takes one look at a thing: lost or not. It reports whether the
// state shown to the user changed.
func (m *Monitor) observe(ctx context.Context, it *item, lost bool, now time.Time, o store.Outage) bool {
	if !lost {
		if it.open == nil {
			was := !it.bad.IsZero()
			it.bad = time.Time{}
			return was
		}
		if it.ok.IsZero() {
			it.ok = now
		}
		if now.Sub(it.ok) >= stable {
			m.end(ctx, it, it.ok, "")
			return true
		}
		return false
	}
	it.ok = time.Time{}
	if it.open != nil {
		if it.open.Muted && now.Sub(it.open.Start) >= steadyFor {
			// Not dropping any more: gone.
			it.open.Muted, it.flap, it.drops, it.tellBad = false, false, nil, false
			m.put(ctx, it.open)
		}
		return false
	}
	if it.bad.IsZero() {
		it.bad = now
		return true
	}
	if now.Sub(it.bad) < time.Duration(m.cfg.WaitSec)*time.Second {
		return false
	}
	o.Kind, o.DeviceID, o.Channel, o.Start = it.kind, it.deviceID, it.channel, it.bad
	it.drops = slices.DeleteFunc(append(it.drops, it.bad), func(t time.Time) bool { return now.Sub(t) > flapSpan })
	if it.flap || len(it.drops) >= flaps {
		o.Muted = true
		if !it.flap {
			it.flap, it.tellBad, it.noteBad, it.tellOK, it.flapRow = true, true, true, false, o
		}
	}
	it.open = &o
	m.put(ctx, it.open)
	m.rows[o.ID] = it.open
	m.o.Logger.Info("outage: lost", "kind", it.kind, "device", it.deviceID, "channel", it.channel)
	return true
}

func (m *Monitor) end(ctx context.Context, it *item, at time.Time, reason string) {
	r := it.open
	r.End, r.Reason = at, reason
	if reason != "" {
		r.Noticed, r.Sent = told, told
	}
	m.put(ctx, r)
	it.open, it.bad, it.ok, it.closed = nil, time.Time{}, time.Time{}, at
	m.tidyRows()
	m.o.Logger.Info("outage: over", "kind", it.kind, "device", it.deviceID, "channel", it.channel, "reason", reason)
}

func (m *Monitor) put(ctx context.Context, r *store.Outage) {
	if r.ID < 0 {
		return // it was never stored
	}
	saved, err := m.o.Store.PutOutage(context.WithoutCancel(ctx), *r)
	if err != nil {
		m.o.Logger.Warn("outages: cannot save", "err", err)
		if r.ID == 0 {
			m.nextTemp(r)
		}
		return
	}
	r.ID = saved.ID
}

// nextTemp gives a row that could not be stored an id of its own in memory.
func (m *Monitor) nextTemp(r *store.Outage) {
	r.ID = -1
	for m.rows[r.ID] != nil {
		r.ID--
	}
}

func (m *Monitor) tidyRows() {
	for id, r := range m.rows {
		if !r.End.IsZero() && (r.Muted || r.Noticed == told && r.Sent == told) {
			delete(m.rows, id)
		}
	}
}

// dropUnwatched ends, without a message, what the user removed or turned off.
func (m *Monitor) dropUnwatched(ctx context.Context, now time.Time) {
	names := map[string]*model.Device{}
	for i := range m.list {
		names[m.list[i].ID] = &m.list[i]
	}
	for k, it := range m.items {
		reason := ""
		if it.deviceID != "" && m.list != nil {
			d := names[it.deviceID]
			if d == nil || it.channel > 0 && !slices.ContainsFunc(d.Channels, func(c model.Channel) bool { return c.Index == it.channel }) {
				reason = ReasonRemoved
			}
		}
		if reason == "" && (!m.cfg.Enabled || m.cfg.offDevice(it.deviceID) || m.cfg.offCamera(it.deviceID, it.channel)) {
			reason = ReasonOff
		}
		if reason == "" {
			continue
		}
		if it.open != nil {
			m.end(ctx, it, now, reason)
		}
		delete(m.items, k)
	}
	if !m.cfg.Enabled {
		m.devs = map[string]*device{}
	}
	if m.list != nil {
		for id := range m.devs {
			if names[id] == nil || m.cfg.offDevice(id) {
				delete(m.devs, id)
			}
		}
		for id := range m.seen {
			if names[id] == nil {
				delete(m.seen, id)
			}
		}
	}
}
