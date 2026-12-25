// Package recorder records channels on this computer, in parallel with the
// recorder (NVR): each channel turned on is pulled from go2rtc (the same
// stream Live uses), cut at keyframes into MP4 files of about ten minutes,
// and indexed in SQLite. A janitor deletes old files by age and when the
// disk runs low, and pauses recording when it is almost full.
package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Streams gives the recorder a channel's stream through go2rtc.
type Streams interface {
	Acquire(ctx context.Context, deviceID string, channel int, kind model.StreamKind) (name string, release func(), err error)
	Record(ctx context.Context, name string, w io.Writer) (int64, error)
}

// Store is what the recorder needs from the database.
type Store interface {
	ListDevices(ctx context.Context) ([]model.Device, error)
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	store.Recordings
}

// Config is the recording folder and the disk policy (recording.config.*).
type Config struct {
	// Enabled is the master switch (off by default): no channel records on
	// this computer until the user turns it on, whatever its own setting.
	Enabled bool   `json:"enabled"`
	Dir     string `json:"dir"`
	// RetentionDays deletes files older than this; 0 keeps them until the
	// disk policy needs the space.
	RetentionDays int `json:"retentionDays"`
	// MinFreePercent: below this much free space, the oldest files are
	// deleted (15).
	MinFreePercent int `json:"minFreePercent"`
}

// ChannelSettings turns recording on for one channel (recording.settings.*).
type ChannelSettings struct {
	Enabled bool             `json:"enabled"`
	Stream  model.StreamKind `json:"stream,omitempty"` // main (default) or sub
	// Mode is continuous (default), schedule or events.
	Mode Mode `json:"mode,omitempty"`
	// Schedule is the week for ModeSchedule: ScheduleHours windows, Monday
	// 00:00 first, in the computer's local time ("" is continuous).
	Schedule string `json:"schedule,omitempty"`
	// EventKinds start event recording (nil: DefaultEventKinds).
	EventKinds []model.EventKind `json:"eventKinds"`
	// PreSeconds is kept from before an event starts, PostSeconds after the
	// last one ends (nil: the defaults).
	PreSeconds  *int `json:"preSeconds,omitempty"`
	PostSeconds *int `json:"postSeconds,omitempty"`
}

// ChannelStatus is a channel's recording state for the UI.
type ChannelStatus struct {
	// State is "off", "starting", "recording", "retrying" or "paused";
	// "waiting" while an events-only window waits for an event, "idle"
	// while the schedule has the channel off.
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
	Bitrate int64  `json:"bitrate,omitempty"` // bits per second, last ~10 s
}

// Disk is the recording folder's disk.
type Disk struct {
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
	Used  int64  `json:"used"` // bytes of VNVR recordings
	// Paused is true while recording is stopped for lack of space.
	Paused bool `json:"paused,omitempty"`
}

// Options configure a Manager.
type Options struct {
	Store   Store
	Streams Streams
	// DefaultDir is the folder used until the user picks one.
	DefaultDir string
	Logger     *slog.Logger
	// SegmentLength is how long a file runs before a new one starts at the
	// next keyframe (10 minutes).
	SegmentLength time.Duration
	// Reconcile is how often settings are re-read (30 s); Janitor how often
	// the disk policy runs (1 minute).
	Reconcile, Janitor time.Duration
	// Backoff is the first wait before retrying a channel (2 s).
	Backoff time.Duration
	// DiskFree reports free and total bytes of the disk holding dir
	// (default: the operating system's).
	DiskFree func(dir string) (free, total uint64, err error)
	// Now is the clock (tests).
	Now func() time.Time
	// Awake, when set, is told whether at least one channel is in a window
	// where it may record (continuous or events-only), so the host can keep
	// the computer from sleeping meanwhile.
	Awake func(recording bool)
	// Location is the time zone of schedules (default: the computer's).
	Location *time.Location
	// RingBytes bounds each channel's pre-event buffer (48 MiB).
	RingBytes int
}

const (
	configKey = "rec.config"
	// pauseBelowPercent and pauseBelowBytes stop recording on a nearly full
	// disk, whatever the user's threshold.
	pauseBelowPercent = 10
	pauseBelowBytes   = 10 << 30
)

func channelKey(deviceID string, channel int) string {
	return fmt.Sprintf("rec.channel.%s.%d", deviceID, channel)
}

type chanKey struct {
	device  string
	channel int
}

// want is what a channel's worker does; a change restarts the worker.
type want struct {
	stream model.StreamKind
	window Window // WindowContinuous or WindowEvents
	pre    time.Duration
	post   time.Duration
}

type worker struct {
	cancel context.CancelFunc
	done   chan struct{}
	want   want
}

// Manager is safe for concurrent use.
type Manager struct {
	o   Options
	log *slog.Logger

	mu       sync.Mutex
	workers  map[chanKey]*worker
	status   map[chanKey]ChannelStatus
	settings map[chanKey]ChannelSettings // last read, for Observe
	trig     map[chanKey]*trigger
	open     map[int64]bool // recordings being written
	paused   bool
	awake    bool // last value given to Options.Awake
	kick     chan struct{}
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

// New returns a manager; call Start.
func New(o Options) *Manager {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.SegmentLength <= 0 {
		o.SegmentLength = 10 * time.Minute
	}
	if o.Reconcile <= 0 {
		o.Reconcile = 30 * time.Second
	}
	if o.Janitor <= 0 {
		o.Janitor = time.Minute
	}
	if o.Backoff <= 0 {
		o.Backoff = 2 * time.Second
	}
	if o.DiskFree == nil {
		o.DiskFree = existingDiskFree
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Location == nil {
		o.Location = time.Local
	}
	if o.RingBytes <= 0 {
		o.RingBytes = defaultRingBytes
	}
	return &Manager{
		o:        o,
		log:      o.Logger.With("component", "recorder"),
		workers:  map[chanKey]*worker{},
		status:   map[chanKey]ChannelStatus{},
		settings: map[chanKey]ChannelSettings{},
		trig:     map[chanKey]*trigger{},
		open:     map[int64]bool{},
		kick:     make(chan struct{}, 1),
	}
}

// Start runs the recorder until Stop.
func (m *Manager) Start(ctx context.Context) error {
	if m.o.Store == nil || m.o.Streams == nil {
		return errors.New("recorder: Store and Streams are required")
	}
	rctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.cancel = cancel
	m.mu.Unlock()
	m.wg.Add(2)
	go func() { defer m.wg.Done(); m.reconcileLoop(rctx) }()
	go func() { defer m.wg.Done(); m.janitorLoop(rctx) }()
	return nil
}

// Stop ends every channel; files being written are closed and indexed.
func (m *Manager) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		m.wg.Wait()
	}
}

// Changed re-reads settings now (after a settings change or device change).
func (m *Manager) Changed() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// ---- settings ----

// GetConfig returns the folder and policy, with defaults filled in.
func (m *Manager) GetConfig(ctx context.Context) (Config, error) {
	c := Config{Dir: m.o.DefaultDir, MinFreePercent: 15}
	v, err := m.o.Store.GetSetting(ctx, configKey)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return c, err
	}
	if v != "" {
		_ = json.Unmarshal([]byte(v), &c)
	}
	if c.Dir == "" {
		c.Dir = m.o.DefaultDir
	}
	if c.MinFreePercent <= 0 {
		c.MinFreePercent = 15
	}
	return c, nil
}

// ErrBadDir is returned by SetConfig for a folder that cannot be used.
var ErrBadDir = errors.New("the recording folder cannot be used")

// SetConfig validates and stores the folder and policy. Files already
// recorded stay where they are and remain playable.
func (m *Manager) SetConfig(ctx context.Context, c Config) error {
	if c.Dir == "" {
		c.Dir = m.o.DefaultDir
	}
	if !filepath.IsAbs(c.Dir) {
		return fmt.Errorf("%w: it must be a full path", ErrBadDir)
	}
	c.Dir = filepath.Clean(c.Dir)
	if err := os.MkdirAll(c.Dir, 0o750); err != nil {
		return fmt.Errorf("%w: %v", ErrBadDir, err)
	}
	probe, err := os.CreateTemp(c.Dir, ".vnvr-probe-*")
	if err != nil {
		return fmt.Errorf("%w: it is not writable", ErrBadDir)
	}
	probe.Close()
	os.Remove(probe.Name())
	if c.RetentionDays < 0 || c.RetentionDays > 3650 || c.MinFreePercent < 0 || c.MinFreePercent > 90 {
		return errors.New("invalid retention")
	}
	if c.MinFreePercent == 0 {
		c.MinFreePercent = 15
	}
	b, _ := json.Marshal(c)
	if err := m.o.Store.SetSetting(ctx, configKey, string(b)); err != nil {
		return err
	}
	m.Changed()
	return nil
}

// GetChannel returns a channel's settings (off by default, main stream,
// continuous), with every default filled in.
func (m *Manager) GetChannel(ctx context.Context, deviceID string, channel int) (ChannelSettings, error) {
	cs := ChannelSettings{Stream: model.StreamMain}
	v, err := m.o.Store.GetSetting(ctx, channelKey(deviceID, channel))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		cs.normalize()
		return cs, err
	}
	if v != "" {
		_ = json.Unmarshal([]byte(v), &cs)
	}
	cs.normalize()
	return cs, nil
}

// SetChannel stores a channel's settings and applies them. Omitted event
// settings take their defaults; seconds are clamped to their limits.
func (m *Manager) SetChannel(ctx context.Context, deviceID string, channel int, cs ChannelSettings) error {
	if !ValidSchedule(cs.Schedule) {
		return ErrBadSchedule
	}
	cs.normalize()
	b, _ := json.Marshal(cs)
	if err := m.o.Store.SetSetting(ctx, channelKey(deviceID, channel), string(b)); err != nil {
		return err
	}
	m.Changed()
	return nil
}

// Status returns a channel's state.
func (m *Manager) Status(deviceID string, channel int) ChannelStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.status[chanKey{deviceID, channel}]; ok {
		return s
	}
	return ChannelStatus{State: "off"}
}

// Disk reports the recording folder's disk and VNVR's use of it.
func (m *Manager) Disk(ctx context.Context) (Disk, error) {
	c, err := m.GetConfig(ctx)
	if err != nil {
		return Disk{}, err
	}
	var d Disk
	_ = os.MkdirAll(c.Dir, 0o750)
	d.Free, d.Total, _ = m.o.DiskFree(c.Dir)
	d.Used, _ = m.o.Store.RecordingsSize(ctx)
	m.mu.Lock()
	d.Paused = m.paused
	m.mu.Unlock()
	return d, nil
}

func (m *Manager) setStatus(k chanKey, s ChannelStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.State == "off" {
		delete(m.status, k)
		return
	}
	m.status[k] = s
}

// ---- channels ----

// wanted returns the channels that may record now and the channels turned
// on whose schedule has them off this hour. It also refreshes the settings
// Observe reads.
func (m *Manager) wanted(ctx context.Context) (map[chanKey]want, map[chanKey]bool, error) {
	devs, err := m.o.Store.ListDevices(ctx)
	if err != nil {
		return nil, nil, err
	}
	wants := map[chanKey]want{}
	idle := map[chanKey]bool{}
	settings := map[chanKey]ChannelSettings{}
	defer func() {
		m.mu.Lock()
		m.settings = settings
		for k := range m.trig {
			if _, ok := settings[k]; !ok {
				delete(m.trig, k)
			}
		}
		m.mu.Unlock()
	}()
	if c, err := m.GetConfig(ctx); err != nil {
		return nil, nil, err
	} else if !c.Enabled {
		return wants, idle, nil
	}
	now := m.o.Now()
	for _, d := range devs {
		var chans []int
		for _, ch := range d.Channels {
			chans = append(chans, ch.Index)
		}
		if len(chans) == 0 {
			for i := 1; i <= max(d.Info.ChannelCount, 1); i++ {
				chans = append(chans, i)
			}
		}
		for _, ch := range chans {
			cs, err := m.GetChannel(ctx, d.ID, ch)
			if err != nil || !cs.Enabled {
				continue
			}
			k := chanKey{d.ID, ch}
			settings[k] = cs
			switch w := cs.WindowAt(now, m.o.Location); w {
			case WindowContinuous:
				wants[k] = want{stream: cs.Stream, window: w}
			case WindowEvents:
				wants[k] = want{stream: cs.Stream, window: w, pre: cs.pre(), post: cs.post()}
			default:
				idle[k] = true
			}
		}
	}
	return wants, idle, nil
}

func (m *Manager) reconcileLoop(ctx context.Context) {
	t := time.NewTicker(m.o.Reconcile)
	defer t.Stop()
	for {
		m.reconcile(ctx)
		// Also wake when the wall-clock hour changes, for schedules.
		now := m.o.Now()
		hour := time.NewTimer(NextHourChange(now, m.o.Location).Sub(now) + 50*time.Millisecond)
		select {
		case <-ctx.Done():
			m.mu.Lock()
			ws := m.workers
			m.workers = map[chanKey]*worker{}
			m.mu.Unlock()
			for _, w := range ws {
				w.cancel()
			}
			for _, w := range ws {
				<-w.done
			}
			m.mu.Lock()
			if m.awake && m.o.Awake != nil {
				m.o.Awake(false)
			}
			m.awake = false
			m.mu.Unlock()
			hour.Stop()
			return
		case <-t.C:
		case <-hour.C:
		case <-m.kick:
		}
		hour.Stop()
	}
}

func (m *Manager) reconcile(ctx context.Context) {
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	wants, idle, err := m.wanted(qctx)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			m.log.Warn("recorder: cannot read settings", "err", err)
		}
		return
	}
	m.mu.Lock()
	paused := m.paused
	var stop []*worker
	for k, w := range m.workers {
		if s, ok := wants[k]; !ok || s != w.want || paused {
			stop = append(stop, w)
			delete(m.workers, k)
		}
	}
	m.mu.Unlock()
	for _, w := range stop {
		w.cancel()
		<-w.done
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for k := range m.status {
		if _, ok := wants[k]; !ok {
			delete(m.status, k)
		}
	}
	for k := range idle {
		m.status[k] = ChannelStatus{State: "idle"}
	}
	defer func() {
		// Keep the computer awake while at least one channel is in a window
		// where it may record: continuous, or waiting for events.
		active := len(m.workers) > 0
		if active != m.awake && m.o.Awake != nil {
			m.o.Awake(active)
		}
		m.awake = active
	}()
	for k, s := range wants {
		if paused {
			m.status[k] = ChannelStatus{State: "paused", Error: "The disk is almost full"}
			continue
		}
		if m.workers[k] != nil {
			continue
		}
		wctx, wcancel := context.WithCancel(ctx)
		w := &worker{cancel: wcancel, done: make(chan struct{}), want: s}
		m.workers[k] = w
		m.status[k] = ChannelStatus{State: "starting"}
		m.log.Info("recorder: channel on", "device", k.device, "channel", k.channel, "stream", s.stream, "window", string(s.window))
		go func(k chanKey) {
			defer close(w.done)
			m.run(wctx, k, s)
		}(k)
	}
}

// run records one channel until ctx ends, reconnecting with backoff.
func (m *Manager) run(ctx context.Context, k chanKey, kind want) {
	backoff := m.o.Backoff
	for ctx.Err() == nil {
		t0 := m.o.Now()
		err := m.session(ctx, k, kind)
		if ctx.Err() != nil {
			return
		}
		msg := "The stream stopped"
		if err != nil {
			msg = err.Error()
		}
		m.log.Warn("recorder: channel stopped", "device", k.device, "channel", k.channel, "err", msg)
		m.setStatus(k, ChannelStatus{State: "retrying", Error: msg})
		if m.o.Now().Sub(t0) > time.Minute {
			backoff = m.o.Backoff
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func (m *Manager) session(ctx context.Context, k chanKey, w want) error {
	cfg, err := m.GetConfig(ctx)
	if err != nil {
		return err
	}
	name, release, err := m.o.Streams.Acquire(ctx, k.device, k.channel, w.stream)
	if err != nil {
		return err
	}
	defer release()
	rot := &rotator{m: m, k: k, kind: w.stream, dir: cfg.Dir, events: w.window == WindowEvents, pre: w.pre, post: w.post}
	defer rot.close()
	fr := &fragmenter{
		onInit: func(init []byte) error {
			rot.init = append([]byte(nil), init...)
			return nil
		},
		onFragment: rot.fragment,
	}
	_, err = m.o.Streams.Record(ctx, name, fr)
	if err == nil && ctx.Err() == nil {
		err = errors.New("The stream ended")
	}
	return err
}

// rotator writes fragments into files, starting a new file at the first
// keyframe after SegmentLength. In an events-only window it keeps the
// latest fragments in memory and writes only while the channel's events ask
// for it, starting with that buffer.
type rotator struct {
	m    *Manager
	k    chanKey
	kind model.StreamKind
	dir  string
	init []byte

	events    bool
	pre, post time.Duration
	buf       ring
	waiting   bool // status says "waiting"

	f       *os.File
	id      int64
	path    string
	start   time.Time
	size    int64
	flushed time.Time

	base map[uint32]uint64 // first tfdt of each track in this file

	// bitrate window
	winStart time.Time
	winBytes int64
}

func (r *rotator) fragment(frag []byte, key bool) error {
	now := r.m.o.Now()
	if !r.events {
		return r.write(frag, key, now)
	}
	on := r.m.triggered(r.k, now, r.post)
	switch {
	case !on && r.f != nil:
		r.close()
		fallthrough
	case !on:
		r.buf.push(frame{data: frag, key: key, at: now}, r.pre, r.m.o.RingBytes)
		if !r.waiting {
			r.waiting = true
			r.m.setStatus(r.k, ChannelStatus{State: "waiting"})
		}
		return nil
	case r.f == nil:
		// An event started: the buffer goes first, from its keyframe.
		for _, x := range r.buf.take() {
			if err := r.write(x.data, x.key, x.at); err != nil {
				return err
			}
		}
	}
	r.waiting = false
	return r.write(frag, key, now)
}

// write adds a fragment received at now to the current file.
func (r *rotator) write(frag []byte, key bool, now time.Time) error {
	if r.f == nil && !key {
		return nil // wait for a keyframe to start a file
	}
	if r.f != nil && key && now.Sub(r.start) >= r.m.o.SegmentLength {
		r.close()
	}
	if r.f == nil {
		if r.init == nil {
			return errors.New("recorder: fragment before init segment")
		}
		if err := r.openFile(now); err != nil {
			return err
		}
	}
	rebase(frag, r.base)
	if _, err := r.f.Write(frag); err != nil {
		return fmt.Errorf("recorder: write: %w", err)
	}
	r.size += int64(len(frag))
	if r.winStart.IsZero() {
		r.winStart = now
	}
	r.winBytes += int64(len(frag))
	if d := now.Sub(r.winStart); d >= 10*time.Second {
		r.m.setStatus(r.k, ChannelStatus{State: "recording", Bitrate: r.winBytes * 8 * int64(time.Second) / int64(d)})
		r.winStart, r.winBytes = now, 0
	}
	if now.Sub(r.flushed) >= 5*time.Second {
		r.flushed = now
		r.update(now)
	}
	return nil
}

func (r *rotator) openFile(now time.Time) error {
	local := now.Local()
	rel := filepath.Join(r.k.device, fmt.Sprintf("%02d", r.k.channel), local.Format("2006-01-02"),
		fmt.Sprintf("%s-%s.mp4", local.Format("150405"), r.kind))
	p := filepath.Join(r.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return fmt.Errorf("recorder: %w", err)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if errors.Is(err, os.ErrExist) {
		p = p[:len(p)-4] + fmt.Sprintf("-%d.mp4", now.UnixMilli()%1000)
		f, err = os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	}
	if err != nil {
		return fmt.Errorf("recorder: %w", err)
	}
	if _, err := f.Write(r.init); err != nil {
		f.Close()
		os.Remove(p)
		return fmt.Errorf("recorder: write: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	trig := TriggerContinuous
	if r.events {
		trig = TriggerEvent
	}
	id, err := r.m.o.Store.AddRecording(ctx, store.Recording{
		DeviceID: r.k.device, Channel: r.k.channel, Stream: string(r.kind),
		Path: p, Start: now, End: now, Size: int64(len(r.init)), Trigger: trig,
	})
	if err != nil {
		f.Close()
		os.Remove(p)
		return fmt.Errorf("recorder: index: %w", err)
	}
	r.f, r.id, r.path, r.start, r.size, r.flushed = f, id, p, now, int64(len(r.init)), now
	r.base = map[uint32]uint64{}
	r.m.mu.Lock()
	r.m.open[id] = true
	r.m.mu.Unlock()
	if st := r.m.Status(r.k.device, r.k.channel); st.State != "recording" {
		r.m.setStatus(r.k, ChannelStatus{State: "recording", Bitrate: st.Bitrate})
	}
	return nil
}

func (r *rotator) update(now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.m.o.Store.UpdateRecording(ctx, r.id, now, r.size); err != nil {
		r.m.log.Warn("recorder: index update failed", "err", err)
	}
}

func (r *rotator) close() {
	if r.f == nil {
		return
	}
	_ = r.f.Sync()
	_ = r.f.Close()
	r.update(r.m.o.Now())
	r.m.mu.Lock()
	delete(r.m.open, r.id)
	r.m.mu.Unlock()
	r.f = nil
}

// ---- janitor ----

func (m *Manager) janitorLoop(ctx context.Context) {
	m.cleanMissing(ctx)
	t := time.NewTicker(m.o.Janitor)
	defer t.Stop()
	for {
		m.janitor(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// cleanMissing drops index rows whose file is gone (deleted by hand).
func (m *Manager) cleanMissing(ctx context.Context) {
	recs, err := m.o.Store.ListRecordings(ctx, store.RecordingQuery{})
	if err != nil {
		return
	}
	for _, r := range recs {
		if _, err := os.Stat(r.Path); errors.Is(err, os.ErrNotExist) {
			_ = m.o.Store.DeleteRecording(ctx, r.ID)
		}
	}
}

// remove deletes a file and its index row, then the day, channel and device
// folders once empty, never root (the recording folder) or anything above.
func (m *Manager) remove(ctx context.Context, r store.Recording, root string) bool {
	m.mu.Lock()
	open := m.open[r.ID]
	m.mu.Unlock()
	if open {
		return false
	}
	if err := os.Remove(r.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		m.log.Warn("recorder: cannot delete a file", "err", err)
		return false
	}
	root = filepath.Clean(root)
	for d := filepath.Dir(r.Path); ; d = filepath.Dir(d) {
		rel, err := filepath.Rel(root, d)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			break
		}
		if os.Remove(d) != nil {
			break
		}
	}
	return m.o.Store.DeleteRecording(ctx, r.ID) == nil
}

func (m *Manager) janitor(ctx context.Context) {
	cfg, err := m.GetConfig(ctx)
	if err != nil {
		return
	}
	now := m.o.Now()
	if cfg.RetentionDays > 0 {
		old, err := m.o.Store.ListRecordings(ctx, store.RecordingQuery{To: now.AddDate(0, 0, -cfg.RetentionDays), Limit: 500})
		if err == nil {
			for _, r := range old {
				if r.End.Before(now.AddDate(0, 0, -cfg.RetentionDays)) {
					m.remove(ctx, r, cfg.Dir)
				}
			}
		}
	}
	low := func() (bool, bool) {
		free, total, err := m.o.DiskFree(cfg.Dir)
		if err != nil || total == 0 {
			return false, false
		}
		pct := free * 100 / total
		return pct < uint64(cfg.MinFreePercent), pct < pauseBelowPercent || free < pauseBelowBytes
	}
	// Oldest first, one file at a time, until free space is back over the
	// threshold (at most 1000 files a pass).
	removed := 0
	for removed < 1000 {
		if needSpace, _ := low(); !needSpace {
			break
		}
		oldest, err := m.o.Store.ListRecordings(ctx, store.RecordingQuery{OldestFirst: true, Limit: 20})
		if err != nil || len(oldest) == 0 {
			break
		}
		progress := false
		for _, r := range oldest {
			if m.remove(ctx, r, cfg.Dir) {
				removed++
				progress = true
				break
			}
		}
		if !progress {
			break
		}
	}
	if removed > 0 {
		m.log.Info("recorder: deleted old files for space", "files", removed)
	}
	_, pause := low()
	m.mu.Lock()
	changed := pause != m.paused
	m.paused = pause
	m.mu.Unlock()
	if changed {
		if pause {
			m.log.Warn("recorder: paused, the disk is almost full", "dir", cfg.Dir)
		} else {
			m.log.Info("recorder: resumed")
		}
		m.Changed()
	}
}

// existingDiskFree measures the disk of dir, or of its nearest existing
// parent when dir is not created yet (the policy must hold before the first
// file is written).
func existingDiskFree(dir string) (uint64, uint64, error) {
	for d := filepath.Clean(dir); ; {
		if _, err := os.Stat(d); err == nil {
			return diskFree(d)
		}
		up := filepath.Dir(d)
		if up == d {
			return diskFree(dir)
		}
		d = up
	}
}
