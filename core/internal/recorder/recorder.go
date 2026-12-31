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
	// Offline: the chosen folder cannot be reached.
	Offline bool `json:"offline,omitempty"`
	// Fallback is the default folder while it is used instead; Free and
	// Total are then its disk's.
	Fallback string `json:"fallback,omitempty"`
	// Network: the folder is on another machine.
	Network bool `json:"network,omitempty"`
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
	// Login is the user name and password of the network folder, when the
	// user gave one (Windows).
	Login func() *Login
	// RingBytes bounds each channel's pre-event buffer (48 MiB).
	RingBytes int
	// MinFreeBytes overrides the absolute pause floor (default pauseBelowBytes, 10 GiB).
	MinFreeBytes uint64
}

const (
	configKey = "rec.config"
	// pauseBelowPercent and pauseBelowBytes stop recording on a nearly full
	// disk, whatever the user's threshold.
	pauseBelowPercent     = 10
	pauseBelowBytes       = 10 << 30
	resumeHysteresisBytes = 512 << 20
	resumeHysteresisPct   = 1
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
	dir    string // the folder in use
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
	offline  bool // the chosen folder could not be reached at the last look
	looks    map[string]*looking
	recheck  chan struct{} // look at the folder now
	awake    bool          // last value given to Options.Awake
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
	if o.MinFreeBytes == 0 {
		o.MinFreeBytes = pauseBelowBytes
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
		looks:    map[string]*looking{},
		recheck:  make(chan struct{}, 1),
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

// DefaultDir is the folder used until the user picks one, and while the
// picked one is not connected.
func (m *Manager) DefaultDir() string { return m.o.DefaultDir }

// ErrBadDir is returned by SetConfig for a folder that cannot be used.
var ErrBadDir = errors.New("the recording folder cannot be used")

// SetConfig validates and stores the folder and policy. Files already
// recorded stay where they are and remain playable. The folder is only looked
// at when it changes or was never tried: a NAS that is off must not
// keep the user from changing the rest.
func (m *Manager) SetConfig(ctx context.Context, c Config) error {
	return m.SetConfigLogin(ctx, c, nil)
}

// SetConfigLogin is SetConfig with the login of a network folder; nil uses
// the stored one.
func (m *Manager) SetConfigLogin(ctx context.Context, c Config, login *Login) error {
	if c.Dir == "" {
		c.Dir = m.o.DefaultDir
	}
	var err error
	if c.Dir, err = cleanDir(c.Dir); err != nil {
		return err
	}
	if c.RetentionDays < 0 || c.RetentionDays > 3650 || c.MinFreePercent < 0 || c.MinFreePercent > 90 {
		return errors.New("invalid retention")
	}
	if c.MinFreePercent == 0 {
		c.MinFreePercent = 15
	}
	old, err := m.GetConfig(ctx)
	if err != nil {
		return err
	}
	// A folder that has its id was tried when it was chosen. Trying it again
	// while it is away would take its empty mount point for it.
	untried := c.Enabled && !old.Enabled && m.folderIDs(ctx)[c.Dir] == ""
	if c.Dir != old.Dir || login != nil || untried {
		l := login
		if l == nil {
			l = m.login()
		}
		var id string
		if err := limited(ioWait, func() error {
			got, err := use(c.Dir, l)
			if err == nil {
				id = got
			}
			return err
		}); err != nil {
			return err
		}
		if err := m.saveID(ctx, c.Dir, id); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(c)
	if err := m.o.Store.SetSetting(ctx, configKey, string(b)); err != nil {
		return err
	}
	m.look()
	m.Changed()
	return nil
}

// look has the folder looked at now instead of at the next minute.
func (m *Manager) look() {
	select {
	case m.recheck <- struct{}{}:
	default:
	}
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
	l := m.lookAt(ctx, c.Dir)
	d.Offline = l.err != nil
	if d.Offline && c.Dir != m.o.DefaultDir {
		d.Fallback = m.o.DefaultDir
		l = m.lookAt(ctx, d.Fallback)
	}
	d.Free, d.Total, d.Network = l.free, l.total, l.network
	d.Used, _ = m.o.Store.RecordingsSize(ctx)
	m.mu.Lock()
	d.Paused = m.paused
	changed := d.Offline != m.offline
	m.mu.Unlock()
	if changed {
		m.look() // do not wait for the next minute
	}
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
	dir, err := m.dirInUse(ctx)
	if err != nil {
		return nil, nil, err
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
				wants[k] = want{dir: dir, stream: cs.Stream, window: w}
			case WindowEvents:
				wants[k] = want{dir: dir, stream: cs.Stream, window: w, pre: cs.pre(), post: cs.post()}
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
		if errors.Is(err, errWrite) {
			m.look() // the folder may be gone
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
	if err := m.lookAt(ctx, w.dir).err; err != nil {
		return fmt.Errorf("%w%w", errWrite, err)
	}
	name, release, err := m.o.Streams.Acquire(ctx, k.device, k.channel, w.stream)
	if err != nil {
		return err
	}
	defer release()
	rot := &rotator{m: m, k: k, kind: w.stream, dir: w.dir, folder: m.folderIDs(ctx)[w.dir], events: w.window == WindowEvents, pre: w.pre, post: w.post}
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
	// folder is the id dir must carry ("" for none).
	folder string
	init   []byte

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
	f := r.f
	if err := limited(ioWait, func() error { _, err := f.Write(frag); return err }); err != nil {
		if errors.Is(err, ErrOffline) {
			r.abandon()
		}
		return fmt.Errorf("%w%w", errWrite, err)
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
	var f *os.File
	err := limited(ioWait, func() error {
		got, path, err := create(r.dir, r.folder, p, now, r.init)
		if err == nil {
			f, p = got, path
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("%w%w", errWrite, err)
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

// create makes a recording file that starts with init. folder is the id root
// must carry: without it the network drive is gone and this is only its empty
// mount point.
func create(root, folder, p string, now time.Time, init []byte) (*os.File, string, error) {
	if folder != "" && !marked(root, folder) {
		return nil, "", ErrOffline
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return nil, "", err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if errors.Is(err, os.ErrExist) {
		p = p[:len(p)-4] + fmt.Sprintf("-%d.mp4", now.UnixMilli()%1000)
		f, err = os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	}
	if err != nil {
		return nil, "", err
	}
	if _, err := f.Write(init); err != nil {
		f.Close()
		os.Remove(p)
		return nil, "", err
	}
	return f, p, nil
}

// errWrite marks a failure of the recording folder, not of the camera.
var errWrite = errors.New("")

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
	f := r.f
	_ = limited(ioWait, func() error {
		err := f.Sync()
		dropPageCache(f)
		return errors.Join(err, f.Close())
	})
	r.update(r.m.o.Now())
	r.done()
}

// abandon leaves a file whose folder does not answer; the call that hangs
// still holds it.
func (r *rotator) abandon() {
	f := r.f
	go f.Close()
	r.update(r.m.o.Now())
	r.done()
}

func (r *rotator) done() {
	r.m.mu.Lock()
	delete(r.m.open, r.id)
	r.m.mu.Unlock()
	r.f = nil
}

// ---- janitor ----

func (m *Manager) janitorLoop(ctx context.Context) {
	m.adopt(ctx)
	m.cleanMissing(ctx)
	t := time.NewTicker(m.o.Janitor)
	defer t.Stop()
	for {
		m.janitor(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.recheck:
		}
	}
}

// cleanMissing drops index rows whose file is gone (deleted by hand). Files
// in a folder that is not connected are not gone.
func (m *Manager) cleanMissing(ctx context.Context) {
	recs, err := m.o.Store.ListRecordings(ctx, store.RecordingQuery{})
	if err != nil {
		return
	}
	ids := m.folderIDs(ctx)
	there := map[string]bool{}
	for _, r := range recs {
		if ctx.Err() != nil {
			return
		}
		root := rootOf(r.Path)
		if _, ok := there[root]; !ok {
			there[root] = m.reachable(ctx, root, ids)
		}
		if !there[root] {
			continue
		}
		err := limited(probeWait, func() error { _, err := os.Stat(r.Path); return err })
		if errors.Is(err, ErrOffline) {
			there[root] = false
		} else if errors.Is(err, os.ErrNotExist) {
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
	if err := limited(ioWait, func() error { return removeFile(r.Path, root) }); err != nil {
		m.log.Warn("recorder: cannot delete a file", "err", err)
		return false
	}
	return m.o.Store.DeleteRecording(ctx, r.ID) == nil
}

func removeFile(path, root string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	root = filepath.Clean(root)
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		rel, err := filepath.Rel(root, d)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			break
		}
		if os.Remove(d) != nil {
			break
		}
	}
	return nil
}

func (m *Manager) janitor(ctx context.Context) {
	cfg, err := m.GetConfig(ctx)
	if err != nil {
		return
	}
	offline := m.lookAt(ctx, cfg.Dir).err != nil
	if ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	moved := offline != m.offline
	m.offline = offline
	m.mu.Unlock()
	if moved {
		if offline {
			m.log.Warn("recorder: the folder is not connected, using the default one", "dir", cfg.Dir)
		} else {
			m.log.Info("recorder: the folder is connected again", "dir", cfg.Dir)
		}
		m.Changed()
	}
	now := m.o.Now()
	inUse, err := m.dirInUse(ctx)
	if err != nil {
		return
	}
	ids := m.folderIDs(ctx)
	there := map[string]bool{}
	if cfg.RetentionDays > 0 {
		past := store.RecordingQuery{To: now.AddDate(0, 0, -cfg.RetentionDays), Limit: 500}
		here := past
		here.Under = under(inUse).Under
		// This folder on its own first: files that cannot be deleted because
		// an earlier folder is not connected must not hold these up.
		for _, q := range []store.RecordingQuery{here, past} {
			old, err := m.o.Store.ListRecordings(ctx, q)
			if err != nil {
				break
			}
			for _, r := range old {
				if !r.End.Before(now.AddDate(0, 0, -cfg.RetentionDays)) {
					continue
				}
				// Files may still be in a folder used before.
				root := rootOf(r.Path)
				if _, ok := there[root]; !ok {
					there[root] = m.reachable(ctx, root, ids)
				}
				if there[root] {
					m.remove(ctx, r, root)
				}
			}
		}
	}
	// [VERIFIED-GOLDEN: vnvr-vm-disk-hysteresis | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
	m.mu.Lock()
	wasPaused := m.paused
	m.mu.Unlock()
	low := func() (bool, bool) {
		l := m.lookAt(ctx, inUse)
		free, total := l.free, l.total
		if l.err != nil || total == 0 {
			return false, wasPaused
		}
		pct := free * 100 / total
		pause := shouldPauseDisk(wasPaused, pct, free, m.o.MinFreeBytes)
		return pct < uint64(cfg.MinFreePercent), pause
	}
	// [/VERIFIED-GOLDEN]
	// Oldest first, one file at a time, until free space is back over the
	// threshold (at most 1000 files a pass). Only files of this folder: one
	// used before may be on another disk, where deleting frees nothing here.
	removed := 0
	for removed < 1000 {
		if needSpace, _ := low(); !needSpace {
			break
		}
		oldest, err := m.o.Store.ListRecordings(ctx, under(inUse))
		if err != nil || len(oldest) == 0 {
			break
		}
		progress := false
		for _, r := range oldest {
			if m.remove(ctx, r, inUse) {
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
			m.log.Warn("recorder: paused, the disk is almost full", "dir", inUse)
		} else {
			m.log.Info("recorder: resumed")
		}
		m.Changed()
	}
}

func shouldPauseDisk(wasPaused bool, pct, free, minFreeBytes uint64) bool {
	if minFreeBytes == 0 {
		minFreeBytes = pauseBelowBytes
	}
	if wasPaused {
		return pct < pauseBelowPercent+resumeHysteresisPct || free < minFreeBytes+resumeHysteresisBytes
	}
	return pct < pauseBelowPercent || free < minFreeBytes
}

// existingDiskFree measures the disk of dir, or of its nearest existing
// parent when dir is not created yet (the policy must hold before the first
// file is written).
func existingDiskFree(dir string) (uint64, uint64, error) { return diskFree(existing(dir)) }

// existing is dir, or its nearest parent that exists.
func existing(dir string) string {
	for d := filepath.Clean(dir); ; {
		if _, err := os.Stat(d); err == nil {
			return d
		}
		up := filepath.Dir(d)
		if up == d {
			return dir
		}
		d = up
	}
}

// SameDisk reports whether two folders are on one disk.
func SameDisk(a, b string) bool { return sameDisk(existing(a), existing(b)) }

// DiskFree reports the free and total bytes of the disk that holds dir, or
// will when dir is created.
func DiskFree(dir string) (free, total uint64, err error) { return existingDiskFree(dir) }
