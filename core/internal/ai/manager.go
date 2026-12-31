// Package ai runs VNVR's own detection
// on the core side: it keeps the vnvr-ai sidecar running, streams the sub
// stream of every channel with AI turned on to it, and stores the person and
// vehicle appearances it reports as events (source "ai") with a picture each
// (the camera's frame, unaltered).
//
// Video reaches the sidecar from go2rtc's stream of the channel, so analysing
// a channel someone is also watching opens no second connection to the
// recorder.
package ai

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/procattr"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/rules"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Streams gives the manager a channel's video. The app implements it on top
// of go2rtc.
type Streams interface {
	// Acquire keeps the channel's sub stream in go2rtc until release is
	// called, and returns its name.
	Acquire(ctx context.Context, deviceID string, channel int) (name string, release func(), err error)
	// Record copies the stream into w (fragmented MP4) until ctx is done or
	// the stream ends.
	Record(ctx context.Context, name string, w io.Writer) (int64, error)
}

// Options configure a Manager.
type Options struct {
	// Away reports that the app is closed and monitoring in the background
	// was not asked for: then no channel is analysed.
	Away func() bool
	// Binary is vnvr-ai's path; Args are extra arguments (-models, -ort...).
	Binary string
	Args   []string
	// Assets, when set, says whether the models and ONNX Runtime are on this
	// machine and gives the arguments that point vnvr-ai at them; the
	// sidecar is not started while ok is false.
	Assets func() (args []string, ok bool)
	Store  store.Store
	// Models, when set, turns the detectors a channel chose (none: the
	// computer's default) into what the sidecar loads
	// (docs/reference/ai-detectors.md) and says whether any runs on ONNX
	// Runtime, so needs the downloaded AI files. nil: the built-in model.
	Models func(ctx context.Context, chosen []ModelUse) (uses []proto.ModelUse, needsRuntime bool)
	// OnChange is called when Status or a channel's state changes.
	OnChange func()
	// Streams provides video. Required.
	Streams Streams
	// EventDir is where <event id>.jpg pictures go (empty: no pictures).
	EventDir string
	// Notify is called with every stored or updated event (events.new).
	Notify func(model.Event)
	// Violation, when set, stores a rule's finding once
	// its event exists (e: kind "violation", picture saved); the event is
	// announced (Notify) after it returns.
	Violation func(deviceID string, channel int, msg proto.Message, e model.Event)
	// Objects, when set, is called with every finished track the sidecar
	// reports ("object" lines) of a live
	// channel; the app stores and counts them (package ai/stats).
	Objects func(deviceID string, channel int, msg proto.Message)
	// People gives the enrolled people to recognise and a number that
	// changes with them (nil: the feature is off). Person is called when
	// one was seen on a channel that has it on ("person" lines), or
	// somebody was not recognised ("passer").
	People         func(ctx context.Context) ([]proto.Person, uint64)
	DiscoverPeople func(ctx context.Context) bool
	Person         func(deviceID string, channel int, msg proto.Message)
	// Appear, when set, is told what comes into view, its better pictures
	// and when it leaves (start, picture and end lines), before the
	// channel's cooldown; a message with no Type means everything left.
	Appear func(deviceID string, channel int, msg proto.Message)
	// Tracks, when set, gets what is in view on a watched channel (Watch),
	// every analysed frame.
	Tracks func(deviceID string, channel int, msg proto.Message)
	// Plates, when set, gets the same of every channel, when a plate is read
	// in it.
	Plates func(deviceID string, channel int, msg proto.Message)
	Logger *slog.Logger
	// FPS is how many frames per second are analysed (5). Channels with a
	// counting line get at least CountFPS; channels recognising enrolled
	// people get at least PeopleFPS.
	FPS int
	// CountFPS is the least rate of a channel with a counting line (10):
	// at 5 fps a motorbike close to the camera moves too far between frames
	// for the tracker, and most go uncounted (street videos, 2026-12-20).
	CountFPS int
	// PeopleFPS is the least rate of a channel recognising enrolled people (5),
	// so VM deployments using a low default --ai-fps do not starve face capture.
	PeopleFPS int
	// Format is the video format sent to the sidecar ("" = fMP4; tests use
	// "ppm"), and Clock how it stamps frames ("" = wall clock; tests use
	// "media" with the frames' count).
	Format string
	Clock  string
	// Reconcile is how often the set of analysed channels is checked against
	// the settings and device list (30 s).
	Reconcile time.Duration
	// Backoff is the first wait before restarting the sidecar or a channel
	// (1 s); it doubles up to a minute.
	Backoff time.Duration
}

// Manager is safe for concurrent use.
type Manager struct {
	idle  atomic.Int32
	gate  deviceGate
	o     Options
	log   *slog.Logger
	token string

	mu       sync.Mutex
	addr     string        // sidecar address, "" while it is down
	addrCh   chan struct{} // closed when addr changes
	status   Status
	feeders  map[chanKey]*feeder
	kick     chan struct{}
	restart  chan struct{}
	chans    map[chanKey]*ChannelState
	scans    int                  // recording scans in progress (Analyse)
	holds    map[uint64][]chanKey // live searches (Hold)
	nextHold uint64
	watches  map[chanKey]time.Time // until when boxes are wanted (Watch)
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	started  bool
	gpu      gpuGuard // used by supervise only
}

// Status describes the sidecar for the UI.
type Status struct {
	Running  bool   `json:"running"`
	Provider string `json:"provider,omitempty"` // "coreml", "directml", "cpu"
	Model    string `json:"model,omitempty"`
	Error    string `json:"error,omitempty"`
}

type chanKey struct {
	device  string
	channel int
}

func (k chanKey) String() string { return fmt.Sprintf("%s:%d", k.device, k.channel) }

type feeder struct {
	cancel   context.CancelFunc
	done     chan struct{}
	cs       ChannelSettings // what the session was opened with
	people   []proto.Person  // recognised on it (nil: off, or nobody enrolled)
	discover bool            // Home Auto-Learn active on this channel
	rev      uint64          // of people
	res      resolved        // its models
}

// New returns a manager. Call Start to run it.
func New(o Options) *Manager {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.CountFPS <= 0 {
		o.CountFPS = 10
	}
	if o.FPS <= 0 {
		o.FPS = 5
	}
	if o.PeopleFPS <= 0 {
		o.PeopleFPS = 5
	}
	if o.Reconcile <= 0 {
		o.Reconcile = 30 * time.Second
	}
	if o.Backoff <= 0 {
		o.Backoff = time.Second
	}
	var b [16]byte
	_, _ = rand.Read(b[:])
	return &Manager{
		o:       o,
		log:     o.Logger.With("component", "ai"),
		token:   hex.EncodeToString(b[:]),
		addrCh:  make(chan struct{}),
		feeders: map[chanKey]*feeder{},
		kick:    make(chan struct{}, 1),
		restart: make(chan struct{}, 1),
		chans:   map[chanKey]*ChannelState{},
	}
}

// crashError is a sidecar that ended, or never came up, on its own.
type crashError struct {
	err      error
	provider string // what it last reported, "" when it did not get that far
	started  bool   // it was listening
	ran      time.Duration
}

func (e crashError) Error() string { return e.err.Error() }
func (e crashError) Unwrap() error { return e.err }

// gpuGuard keeps a broken graphics driver, which can take the whole sidecar
// down, from stopping AI: after one crash within gpuTrial of the start, or
// gpuCrashes in gpuCrashSpan, the sidecar is started without the GPU for
// gpuRest.
type gpuGuard struct {
	until time.Time // no GPU before this
	times []time.Time
}

const (
	gpuTrial     = time.Minute
	gpuCrashes   = 2
	gpuCrashSpan = 30 * time.Minute
	gpuRest      = 24 * time.Hour
)

// mayUseDirectML says whether any crash here may be DirectML's, whatever the
// sidecar last reported: it may have ended before saying "directml", or after
// moving to the CPU, taken down by what the GPU left behind.
var mayUseDirectML = runtime.GOOS == "windows"

func (g *gpuGuard) off(now time.Time) bool { return now.Before(g.until) }

// crashed counts a crash that may be the GPU's and reports whether it turned
// the GPU off.
func (g *gpuGuard) crashed(e crashError, now time.Time) bool {
	if g.off(now) || !(e.provider == "directml" || mayUseDirectML) {
		return false
	}
	g.times = append(slices.DeleteFunc(g.times, func(t time.Time) bool { return now.Sub(t) > gpuCrashSpan }), now)
	// One that hangs or dies at the start would do it again.
	if e.started && e.ran >= gpuTrial && len(g.times) < gpuCrashes {
		return false
	}
	g.until, g.times = now.Add(gpuRest), nil
	return true
}

// errRestart ends a sidecar run on purpose (new detector): no backoff.
var errRestart = errors.New("restart")

// ErrNoAssets is Status.Error while the models are not downloaded yet.
const ErrNoAssets = "AI files not downloaded"

// DefaultBinary is vnvr-ai next to the running executable, else in PATH, else "".
func DefaultBinary() string {
	name := "vnvr-ai"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// Start launches the sidecar (if any channel needs it) and the channel
// feeders. Stop ends them.
func (m *Manager) Start(ctx context.Context) error {
	if m.o.Streams == nil || m.o.Store == nil {
		return errors.New("ai: Streams and Store are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return errors.New("ai: already started")
	}
	m.started = true
	rctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.wg.Add(2)
	go func() { defer m.wg.Done(); m.supervise(rctx) }()
	go func() { defer m.wg.Done(); m.reconcileLoop(rctx) }()
	return nil
}

// Stop ends every channel (their open events are ended) and the sidecar.
func (m *Manager) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	m.cancel = nil
	m.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	m.wg.Wait()
}

// Status reports the sidecar state.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// ChannelState is how analysis of one channel is going.
type ChannelState struct {
	DeviceID string  `json:"deviceId"`
	Channel  int     `json:"channel"`
	Running  bool    `json:"running"`
	FPS      float64 `json:"fps,omitempty"`      // frames analysed per second
	DetectMs float64 `json:"detectMs,omitempty"` // mean detector time
	// Plates is "on" while plates are read, "unavailable" when they were
	// asked for but the sidecar has no plate models; PlateMs is the mean
	// time of one plate look (detector + OCR).
	Plates  string  `json:"plates,omitempty"`
	PlateMs float64 `json:"plateMs,omitempty"`
	// People is "on" while enrolled people are looked for, "empty" when
	// nobody has a picture yet, "unavailable" without the face models.
	// FaceLooks, FaceFound, FaceEyes and FaceTurn sum up how well this
	// camera sees faces since it started (proto.Message).
	People    string    `json:"people,omitempty"`
	FaceLooks int       `json:"faceLooks,omitempty"`
	FaceFound int       `json:"faceFound,omitempty"`
	FaceEyes  float64   `json:"faceEyes,omitempty"`
	FaceTurn  float64   `json:"faceTurn,omitempty"`
	LastAt    time.Time `json:"lastAt,omitzero"` // last appearance
	Error     string    `json:"error,omitempty"`
	// Models is how each of the channel's detectors does.
	Models []proto.ModelState `json:"models,omitempty"`

	statsAt time.Time
}

// Channels returns the state of every channel being analysed.
func (m *Manager) Channels() []ChannelState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ChannelState, 0, len(m.chans))
	for _, c := range m.chans {
		out = append(out, *c)
	}
	return out
}

// Restart stops the sidecar so it starts again with the current detector
// (after ai.detectors.select). Channels reconnect on their own.
func (m *Manager) Restart() {
	m.mu.Lock()
	m.status.Provider, m.status.Model = "", ""
	m.mu.Unlock()
	select {
	case m.restart <- struct{}{}:
	default:
	}
	m.changed()
}

func (m *Manager) changed() {
	if m.o.OnChange != nil {
		m.o.OnChange()
	}
}

// chanUpdate changes a channel's state under the lock and reports it.
func (m *Manager) chanUpdate(k chanKey, f func(c *ChannelState)) {
	m.mu.Lock()
	c := m.chans[k]
	if c == nil {
		m.mu.Unlock()
		return
	}
	f(c)
	m.mu.Unlock()
	m.changed()
}

// Idle is how many channels with AI on are not analysed because nothing that
// is switched on needs them.
func (m *Manager) Idle() int { return int(m.idle.Load()) }

// Changed asks the manager to re-read settings and devices now (after
// ai.settings.set, devices.add/remove).
func (m *Manager) Changed() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// ---- per-channel settings ----

// ChannelSettings is the AI configuration of one channel. Fields added later are empty in older settings, which keeps the earlier
// behaviour: every class, medium sensitivity, the whole frame.
type ChannelSettings struct {
	Enabled     bool        `json:"enabled"`
	Kinds       []string    `json:"kinds,omitempty"`
	Sensitivity string      `json:"sensitivity,omitempty"`
	Zones       []zone.Zone `json:"zones,omitempty"`
	CooldownSec int         `json:"cooldownSec,omitempty"`
	// Rules find violations; they point at
	// Zones.
	Rules []rules.Spec `json:"rules,omitempty"`
	// Plates reads vehicles' plates: the channel is
	// analysed on its main stream, decoded up to 1920 px, which costs far
	// more CPU than the sub stream (the UI warns before turning it on).
	Plates bool `json:"plates,omitempty"`
	// People recognises the enrolled people,
	// also on the main stream.
	People bool `json:"people,omitempty"`
	// Models are the detectors of this channel, run side by side; empty: the
	// computer's default one, in all of Zones.
	Models []ModelUse `json:"models,omitempty"`
	// Detail analyses the main stream, for small things.
	Detail bool `json:"detail,omitempty"`
}

// Normalize checks cs against the limits and cleans it; the error wraps
// zone.ErrInvalid.
func (cs *ChannelSettings) Normalize() error {
	kinds, err := zone.NormalizeClasses(cs.Kinds)
	if err != nil {
		return err
	}
	zones, err := zone.NormalizeZones(cs.Zones)
	if err != nil {
		return err
	}
	if cs.Sensitivity == "" {
		cs.Sensitivity = zone.Medium
	}
	if !zone.ValidSensitivity(cs.Sensitivity) {
		return fmt.Errorf("%w: sensitivity", zone.ErrInvalid)
	}
	if cs.CooldownSec < 0 || cs.CooldownSec > zone.MaxCooldown {
		return fmt.Errorf("%w: cooldown", zone.ErrInvalid)
	}
	rs, err := rules.Normalize(cs.Rules, zones)
	if err != nil {
		return err
	}
	ms, err := normalizeModels(cs.Models, zones)
	if err != nil {
		return err
	}
	cs.Kinds, cs.Zones, cs.Rules, cs.Models = kinds, zones, rs, ms
	return nil
}

// Filter is what the sidecar applies to the channel.
func (cs ChannelSettings) Filter() *zone.Filter {
	if len(cs.Kinds) == 0 && len(cs.Zones) == 0 && (cs.Sensitivity == "" || cs.Sensitivity == zone.Medium) {
		return nil
	}
	return &zone.Filter{Classes: cs.Kinds, Sensitivity: cs.Sensitivity, Zones: cs.Zones}
}

// same reports whether a running session can keep its filter.
func (cs ChannelSettings) same(o ChannelSettings) bool {
	a, _ := json.Marshal(cs)
	b, _ := json.Marshal(o)
	return string(a) == string(b)
}

// settingKey is where a channel's settings live in the settings table.
func settingKey(deviceID string, channel int) string {
	return fmt.Sprintf("ai.channel.%s.%d", deviceID, channel)
}

// GetSettings returns a channel's settings; AI is off by default.
func GetSettings(ctx context.Context, st store.Store, deviceID string, channel int) (ChannelSettings, error) {
	var cs ChannelSettings
	v, err := st.GetSetting(ctx, settingKey(deviceID, channel))
	if errors.Is(err, store.ErrNotFound) || (err == nil && v == "") {
		return cs, nil
	}
	if err != nil {
		return cs, err
	}
	if err := json.Unmarshal([]byte(v), &cs); err != nil {
		return ChannelSettings{}, nil // unreadable: treat as off
	}
	if cs.Normalize() != nil {
		// Rules a newer core stored (a type this one lacks) must not cost
		// the channel its zones: drop them first.
		cs.Rules, cs.Models = nil, nil
		if cs.Normalize() != nil {
			return ChannelSettings{Enabled: cs.Enabled, Sensitivity: zone.Medium}, nil
		}
	}
	return cs, nil
}

// PutSettings checks and stores a channel's settings.
func PutSettings(ctx context.Context, st store.Store, deviceID string, channel int, cs ChannelSettings) error {
	if err := cs.Normalize(); err != nil {
		return err
	}
	b, _ := json.Marshal(cs)
	return st.SetSetting(ctx, settingKey(deviceID, channel), string(b))
}

// ---- sidecar ----

func (m *Manager) wanted(ctx context.Context) (map[chanKey]ChannelSettings, error) {
	devs, err := m.o.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	off := Off(ctx, m.o.Store)
	want := map[chanKey]ChannelSettings{}
	idle := 0
	known := map[chanKey]bool{}
	for _, d := range devs {
		var chans []int
		for _, ch := range d.Channels {
			chans = append(chans, ch.Index)
		}
		if len(chans) == 0 { // channel list not known yet
			for i := 1; i <= max(d.Info.ChannelCount, 1); i++ {
				chans = append(chans, i)
			}
		}
		for _, ch := range chans {
			known[chanKey{d.ID, ch}] = true
			cs, err := GetSettings(ctx, m.o.Store, d.ID, ch)
			if err == nil && cs.Enabled {
				if s, ok := cs.needed(off); ok {
					want[chanKey{d.ID, ch}] = s
				} else {
					idle++
				}
			}
		}
	}
	// Paused: nothing runs, the settings stay.
	// A live search the user started still holds its channels.
	away := m.o.Away != nil && m.o.Away()
	if away || Paused(ctx, m.o.Store) {
		want = map[chanKey]ChannelSettings{}
	}
	m.idle.Store(int32(idle))
	m.withHolds(want, known)
	return want, nil
}

// PausedKey is the setting that pauses every channel ("1"); written only by
// ai.pause, which asks first and is audited.
const PausedKey = "ai.paused"

// Paused reports whether AI is paused on this computer.
func Paused(ctx context.Context, st store.Store) bool {
	v, err := st.GetSetting(ctx, PausedKey)
	return err == nil && v == "1"
}

func (m *Manager) reconcileLoop(ctx context.Context) {
	t := time.NewTicker(m.o.Reconcile)
	defer t.Stop()
	for {
		m.reconcile(ctx)
		select {
		case <-ctx.Done():
			m.mu.Lock()
			fs := m.feeders
			m.feeders = map[chanKey]*feeder{}
			m.mu.Unlock()
			for _, f := range fs {
				f.cancel()
			}
			for _, f := range fs {
				<-f.done
			}
			return
		case <-t.C:
		case <-m.kick:
		}
	}
}

func (m *Manager) reconcile(ctx context.Context) {
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	want, err := m.wanted(qctx)
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			m.log.Warn("ai: cannot read settings", "err", err)
		}
		return
	}
	var people []proto.Person
	var rev uint64
	if m.o.People != nil {
		people, rev = m.o.People(ctx)
	}
	discover := m.o.DiscoverPeople != nil && m.o.DiscoverPeople(ctx)
	res := map[chanKey]resolved{}
	for k, cs := range want {
		res[k] = m.resolve(ctx, cs)
	}
	m.mu.Lock()
	var stop []*feeder
	for k, f := range m.feeders {
		cs, on := want[k]
		if !on || !cs.same(f.cs) || !res[k].same(f.res) || cs.People && (f.rev != rev || f.discover != discover) {
			stop = append(stop, f)
			delete(m.feeders, k)
			delete(m.chans, k)
			if on {
				m.log.Info("ai: channel settings changed", "channel", k.String())
			} else {
				m.log.Info("ai: channel off", "channel", k.String())
			}
		}
	}
	m.mu.Unlock()
	// A changed channel's old session ends (and ends its open events)
	// before the new one starts, so the two never overlap.
	for _, f := range stop {
		f.cancel()
		<-f.done
	}
	m.mu.Lock()
	for k, cs := range want {
		if m.feeders[k] != nil {
			continue
		}
		fctx, fcancel := context.WithCancel(ctx)
		f := &feeder{cancel: fcancel, done: make(chan struct{}), cs: cs, rev: rev, res: res[k]}
		if cs.People {
			f.people = people
			f.discover = discover
		}
		m.feeders[k] = f
		m.chans[k] = &ChannelState{DeviceID: k.device, Channel: k.channel}
		m.log.Info("ai: channel on", "channel", k.String())
		go func(k chanKey, cs ChannelSettings) {
			defer close(f.done)
			m.feed(fctx, k, f)
		}(k, cs)
	}
	m.mu.Unlock()
	if len(stop) > 0 || len(want) > 0 {
		m.changed()
	}
}

func (m *Manager) active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.feeders) + m.scans
}

// supervise runs the sidecar while any channel is on, restarting it with
// backoff when it exits.
func (m *Manager) supervise(ctx context.Context) {
	backoff := m.o.Backoff
	for ctx.Err() == nil {
		if m.active() == 0 {
			// Nothing to analyse: no process (it holds models in memory).
			select {
			case <-ctx.Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			continue
		}
		if m.o.Binary == "" {
			m.setStatus(Status{Error: "vnvr-ai not installed"}, "")
			select {
			case <-ctx.Done():
				return
			case <-time.After(m.o.Reconcile):
			}
			continue
		}
		args := m.o.Args
		needsRuntime := m.needsRuntime()
		if !needsRuntime {
			args = append(append([]string{}, args...), "-no-models")
		}
		if m.o.Assets != nil && needsRuntime {
			extra, ok := m.o.Assets()
			if !ok {
				m.setStatus(Status{Error: ErrNoAssets}, "")
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
				continue
			}
			args = append(append([]string{}, args...), extra...)
		}
		if m.gpu.off(time.Now()) {
			args = append(append([]string{}, args...), "-accel=false")
		}
		t0 := time.Now()
		err := m.runSidecar(ctx, args, !needsRuntime)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errRestart) {
			// The GPU stays off if it was: "Try again" comes this way too.
			backoff = m.o.Backoff
			continue
		}
		m.log.Warn("ai: sidecar exited", "err", errText(err))
		var ce crashError
		if errors.As(err, &ce) && m.gpu.crashed(ce, time.Now()) {
			m.log.Warn("ai: the sidecar keeps failing with the GPU, using the CPU", "for", gpuRest)
		}
		if time.Since(t0) > time.Minute {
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

func (m *Manager) setStatus(s Status, addr string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.Running && s.Provider == "" {
		s.Provider, s.Model = m.status.Provider, m.status.Model
	}
	changed := m.status != s
	m.status = s
	if addr != m.addr {
		m.addr = addr
		close(m.addrCh)
		m.addrCh = make(chan struct{})
	}
	if changed && m.o.OnChange != nil {
		go m.o.OnChange()
	}
}

// runSidecar starts vnvr-ai and waits for it to exit, or stops it (and the
// channels using it) when the last channel goes off. bare: it was started
// without ONNX Runtime.
func (m *Manager) runSidecar(ctx context.Context, args []string, bare bool) error {
	cmd := exec.Command(m.o.Binary, append([]string{"-listen", "127.0.0.1:0"}, args...)...)
	cmd.Env = append(os.Environ(), proto.TokenEnv+"="+m.token)
	stdin, err := cmd.StdinPipe() // vnvr-ai exits when this closes
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	// Not a pipe of ours: Wait then returns only after the last line of a
	// crash is in (WaitDelay: also when a child keeps stderr open).
	stderr := &sidecarLog{log: m.log}
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	procattr.Hide(cmd)
	if err := cmd.Start(); err != nil {
		m.setStatus(Status{Error: "vnvr-ai cannot start"}, "")
		return err
	}
	t0 := time.Now()
	exited := make(chan error, 1)
	addrCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			if a, ok := strings.CutPrefix(sc.Text(), "listening "); ok {
				select {
				case addrCh <- strings.TrimSpace(a):
				default:
				}
			}
		}
	}()
	go func() { exited <- cmd.Wait() }()

	stop := func() error {
		_ = stdin.Close()
		select {
		case err := <-exited:
			return err
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			return <-exited
		}
	}
	select {
	case a := <-addrCh:
		m.setStatus(Status{Running: true}, a)
		m.log.Info("ai: sidecar running", "pid", cmd.Process.Pid)
	case err := <-exited:
		why := stderr.end()
		m.setStatus(Status{Error: why}, "")
		return crashError{err: fmt.Errorf("%v: %s", err, why)}
	case <-time.After(30 * time.Second):
		m.setStatus(Status{Error: "vnvr-ai did not start"}, "")
		_ = cmd.Process.Kill()
		<-exited
		return crashError{err: errors.New("no listening line within 30 s")}
	case <-ctx.Done():
		return stop()
	}
	idle := time.NewTicker(time.Second)
	defer idle.Stop()
	for {
		select {
		case err := <-exited:
			provider := m.Status().Provider
			why := stderr.end()
			m.setStatus(Status{Error: why}, "")
			return crashError{err: fmt.Errorf("%v: %s", err, why), provider: provider, started: true, ran: time.Since(t0)}
		case <-ctx.Done():
			m.setStatus(Status{}, "")
			return stop()
		case <-m.restart:
			m.setStatus(Status{}, "")
			m.log.Info("ai: detector changed, restarting the sidecar")
			err := stop()
			if err == nil {
				err = errRestart
			}
			return err
		case <-idle.C:
			if bare && m.active() > 0 && m.needsRuntime() {
				m.setStatus(Status{}, "")
				m.log.Info("ai: a channel needs the AI files, restarting the sidecar")
				_ = stop()
				return errRestart
			}
			if m.active() == 0 {
				m.setStatus(Status{}, "")
				m.log.Info("ai: no channel on, sidecar stopped")
				return stop()
			}
		}
	}
}

// sidecarAddr waits for the sidecar to be up.
func (m *Manager) sidecarAddr(ctx context.Context) (string, error) {
	for {
		m.mu.Lock()
		a, ch := m.addr, m.addrCh
		m.mu.Unlock()
		if a != "" {
			return a, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ch:
		}
	}
}

// ---- one channel ----

// feedMaxBackoff between two tries of a channel that keeps failing.
const feedMaxBackoff = 5 * time.Minute

// feed analyses one channel until ctx is done, reconnecting with backoff.
func (m *Manager) feed(ctx context.Context, k chanKey, f *feeder) {
	backoff := m.o.Backoff
	for ctx.Err() == nil {
		if d := m.gate.wait(k.device, time.Now()); d > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(d):
			}
		}
		t0 := time.Now()
		err := m.session(ctx, k, f)
		if ctx.Err() != nil {
			return
		}
		m.log.Warn("ai: channel stopped", "channel", k.String(), "err", errText(err))
		m.chanUpdate(k, func(c *ChannelState) { c.Running, c.FPS, c.Error = false, 0, errText(err) })
		if time.Since(t0) > time.Minute {
			backoff = m.o.Backoff
			m.gate.worked(k.device)
		} else if hold := m.gate.failed(k.device, k.channel, time.Now(), m.o.Backoff); hold > 0 {
			m.log.Warn("ai: several channels of a device fail, leaving it alone", "device", k.device, "for", hold)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, feedMaxBackoff)
	}
}

// session is one connection to the sidecar for one channel.
func (m *Manager) session(ctx context.Context, k chanKey, f *feeder) error {
	cs, people := f.cs, f.people
	addr, err := m.sidecarAddr(ctx)
	if err != nil {
		return err
	}
	wantPeople := len(people) > 0 || f.discover
	name, release, err := m.acquire(ctx, k, cs.Plates || cs.Detail || wantPeople)
	if err != nil {
		return fmt.Errorf("stream: %w", err)
	}
	defer release()
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	clock := m.o.Clock
	if clock == "" {
		clock = "wall"
	}
	fps := m.o.FPS
	if wantPeople {
		fps = max(fps, m.o.PeopleFPS)
	}
	if len(zone.Lines(cs.Zones)) > 0 {
		fps = max(fps, m.o.CountFPS)
	}
	hello := proto.Hello{V: proto.Version, Token: m.token, Channel: name, FPS: fps, Clock: clock, Format: m.o.Format, Filter: cs.Filter(), Rules: cs.activeRules(), Plates: cs.Plates, People: people, DiscoverPeople: f.discover, Tracks: m.o.Tracks != nil || m.o.Plates != nil, Scenes: m.o.Objects != nil,
		Models: f.res.uses, Scoped: len(cs.Models) > 0, Large: cs.Detail}
	if err := json.NewEncoder(conn).Encode(hello); err != nil {
		return err
	}
	m.chanUpdate(k, func(c *ChannelState) { c.Running, c.Error, c.statsAt = true, "", time.Now() })

	// Video: go2rtc -> sidecar until ctx ends or the stream fails. Then the
	// write side is closed so the sidecar ends open appearances and we
	// still read them.
	rctx, rcancel := context.WithCancel(ctx)
	defer rcancel()
	recDone := make(chan error, 1)
	go func() {
		_, err := m.o.Streams.Record(rctx, name, conn)
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		recDone <- err
	}()
	// After ctx ends, give the sidecar a few seconds to flush.
	stopRead := context.AfterFunc(ctx, func() {
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	})
	defer stopRead()

	if cs.People && !wantPeople {
		m.chanUpdate(k, func(c *ChannelState) { c.People = "empty" })
	}
	ev := &channelEvents{m: m, k: k, open: map[uint64]model.Event{}, plates: cs.Plates, people: wantPeople,
		cooldown: time.Duration(cs.CooldownSec) * time.Second, lastStart: map[model.EventKind]time.Time{}}
	defer ev.endAll()
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), proto.MaxLine)
	var serr error
	for sc.Scan() {
		var msg proto.Message
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			serr = fmt.Errorf("bad message: %w", err)
			break
		}
		if msg.Type == proto.TypeError {
			serr = errors.New(msg.Message)
			continue
		}
		ev.handle(msg)
	}
	if serr == nil {
		serr = sc.Err()
	}
	rcancel()
	recErr := <-recDone
	if noVideo(serr) {
		// The media server's failure is the cause; the decoder only saw nothing.
		m.log.Warn("ai: no video", "channel", k.String(), "stream", errText(recErr), "decoder", serr)
		return errNoVideo
	}
	if serr == nil && recErr != nil && !errors.Is(recErr, context.Canceled) {
		serr = recErr
	}
	if serr == nil {
		serr = errors.New("sidecar closed the channel")
	}
	return serr
}

// channelEvents turns sidecar messages into stored events for one channel.
type channelEvents struct {
	plates bool // the hello asked for plates
	people bool // the hello had enrolled people
	m      *Manager
	k      chanKey
	open   map[uint64]model.Event // appearance key -> stored event
	// cooldown drops a start of a kind sooner than this after the last
	// one of that kind (the channel's cooldownSec); every custom class is a
	// kind of its own.
	cooldown  time.Duration
	lastStart map[model.EventKind]time.Time
}

// cooled reports whether a start of kind at t may become an event, and
// remembers it when it may.
func (c *channelEvents) cooled(kind model.EventKind, t time.Time) bool {
	if c.cooldown > 0 {
		if last, ok := c.lastStart[kind]; ok && t.Sub(last) < c.cooldown {
			return false
		}
	}
	c.lastStart[kind] = t
	return true
}

func (c *channelEvents) handle(msg proto.Message) {
	m := c.m
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch msg.Type {
	case proto.TypeReady:
		m.mu.Lock()
		m.status.runsOn(msg)
		m.mu.Unlock()
		if c.plates {
			st := "unavailable"
			if msg.PlateModel != "" {
				st = "on"
			}
			m.chanUpdate(c.k, func(s *ChannelState) { s.Plates = st })
		}
		if c.people {
			st := "unavailable"
			if msg.FaceModel != "" {
				st = "on"
			}
			m.chanUpdate(c.k, func(s *ChannelState) { s.People = st })
		}
	case proto.TypeStats:
		m.log.Debug("ai: stats", "channel", c.k.String(), "frames", msg.Frames, "dropped", msg.Dropped, "detectMs", msg.DetectMs)
		m.mu.Lock()
		if m.addr != "" { // the CPU may have taken over from the GPU
			m.status.runsOn(msg)
		}
		m.mu.Unlock()
		now := time.Now()
		m.chanUpdate(c.k, func(s *ChannelState) {
			if d := now.Sub(s.statsAt).Seconds(); d > 0.5 {
				s.FPS = float64(msg.Frames) / d
			}
			s.statsAt, s.DetectMs = now, msg.DetectMs
			s.Models = msg.Models
			if msg.PlateMs > 0 {
				s.PlateMs = msg.PlateMs
			}
			s.FaceLooks += msg.FaceLooks
			if n := s.FaceFound + msg.FaceFound; msg.FaceFound > 0 {
				w := float64(msg.FaceFound) / float64(n)
				s.FaceEyes += (msg.FaceEyes - s.FaceEyes) * w
				s.FaceTurn += (msg.FaceTurn - s.FaceTurn) * w
				s.FaceFound = n
			}
		})
	case proto.TypeTracks:
		if m.o.Plates != nil && slices.ContainsFunc(msg.Boxes, func(b proto.TrackBox) bool { return b.Plate != "" }) {
			m.o.Plates(c.k.device, c.k.channel, msg)
		}
		if m.o.Tracks != nil && m.watched(c.k) {
			m.o.Tracks(c.k.device, c.k.channel, msg)
		}
	case proto.TypeObject:
		if m.o.Objects != nil {
			m.o.Objects(c.k.device, c.k.channel, msg)
		}
	case proto.TypePerson, proto.TypePasser, proto.TypeStranger:
		if m.o.Person != nil {
			m.o.Person(c.k.device, c.k.channel, msg)
		}
	case proto.TypeViolation:
		c.violation(ctx, msg)
	case proto.TypeStart:
		kind := model.EventPerson
		switch msg.Kind {
		case "vehicle":
			kind = model.EventVehicle
		case "object": // a class of a custom detector (docs/reference/ai-detectors.md)
			kind = model.EventOther
		}
		if eventOff(Off(ctx, m.o.Store), kind) {
			return
		}
		c.appear(msg)
		cool := kind
		if kind == model.EventOther {
			cool += model.EventKind(" " + msg.Class)
		}
		if !c.cooled(cool, msg.Start) {
			return
		}
		m.chanUpdate(c.k, func(s *ChannelState) { s.LastAt = msg.Start })
		e := model.Event{DeviceID: c.k.device, Channel: c.k.channel, Kind: kind, Start: msg.Start, Raw: msg.Class, Source: model.SourceAI}
		stored, err := m.o.Store.PutEvent(ctx, e)
		if err != nil {
			m.log.Warn("ai: store failed", "err", err)
			return
		}
		stored.Zones = msg.Zones
		if len(msg.JPEG) > 0 && c.savePicture(ctx, &stored, msg.JPEG) {
			stored.Snapshot = true
		}
		c.open[msg.Key] = stored
		c.notify(stored)
	case proto.TypePicture:
		c.appear(msg)
		e, ok := c.open[msg.Key]
		if !ok || len(msg.JPEG) == 0 {
			return
		}
		had := e.Snapshot
		if c.savePicture(ctx, &e, msg.JPEG) {
			e.Snapshot = true
			c.open[msg.Key] = e
			if !had {
				c.notify(e)
			}
		}
	case proto.TypeEnd:
		c.appear(msg)
		e, ok := c.open[msg.Key]
		if !ok {
			return
		}
		delete(c.open, msg.Key)
		if len(msg.JPEG) > 0 && c.savePicture(ctx, &e, msg.JPEG) {
			e.Snapshot = true
		}
		e.End = msg.End
		if e.End.Before(e.Start) {
			e.End = e.Start
		}
		stored, err := m.o.Store.PutEvent(ctx, e)
		if err != nil {
			m.log.Warn("ai: store failed", "err", err)
			return
		}
		stored.Snapshot = stored.Snapshot || e.Snapshot
		c.notify(stored)
	}
}

// endAll ends events whose appearance never got its end (sidecar crash).
func (c *channelEvents) endAll() {
	c.appear(proto.Message{})
	if len(c.open) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	now := time.Now()
	for k, e := range c.open {
		e.End = now
		if stored, err := c.m.o.Store.PutEvent(ctx, e); err == nil {
			stored.Snapshot = stored.Snapshot || e.Snapshot
			c.notify(stored)
		}
		delete(c.open, k)
	}
}

func (c *channelEvents) appear(msg proto.Message) {
	if c.m.o.Appear != nil {
		c.m.o.Appear(c.k.device, c.k.channel, msg)
	}
}

func (c *channelEvents) notify(e model.Event) {
	if c.m.o.Notify != nil {
		c.m.o.Notify(e)
	}
}

// savePicture writes the JPEG as the event's picture
// and records it in the store.
func (c *channelEvents) savePicture(ctx context.Context, e *model.Event, jpg []byte) bool {
	dir := c.m.o.EventDir
	if dir == "" || e.ID <= 0 || len(jpg) < 3 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		return false
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	path := filepath.Join(dir, fmt.Sprintf("%d.jpg", e.ID))
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, jpg, 0o600); err != nil {
		return false
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false
	}
	// Also when it had one: that may have been cleared meanwhile.
	return c.m.o.Store.SetEventSnapshot(ctx, e.ID) == nil
}

// ---- small helpers ----

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
