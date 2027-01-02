// Package offsite sends clips of events, and if wanted everything recorded
// on this computer, to the user's own storage (package backup/remote). What
// to send is decided here (plan.go) and waits in the database, so it
// survives restarts; send.go uploads it. Nothing here ever holds up
// recording: clips are cut from files already written.
package offsite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Settings keys. offsite.* settings are written only here.
const (
	keyConfig = "offsite.config"
	keyPlan   = "offsite.plan"
	// VaultKeys opens encrypted files. It goes into the configuration
	// backup, so a restored computer can read them.
	VaultKeys = "offsite/keys"
	// vaultResume holds upload sessions: their addresses let anyone write.
	vaultResume = "offsite/resume"
)

// Groups of events the user chooses from.
const (
	GroupAlerts    = "alerts"    // AI rules, intrusion, line crossing
	GroupIncidents = "incidents" // camera covered or moved, picture lost
	GroupEvents    = "events"    // people, vehicles, others
	GroupMotion    = "motion"    // plain motion: many
)

var groups = map[model.EventKind]string{
	model.EventViolation: GroupAlerts, model.EventIntrusion: GroupAlerts, model.EventLine: GroupAlerts,
	model.EventTamper: GroupIncidents, model.EventVideoLoss: GroupIncidents,
	model.EventPerson: GroupEvents, model.EventVehicle: GroupEvents, model.EventOther: GroupEvents,
	model.EventMotion: GroupMotion,
}

// MinPassword is the shortest password for encrypted files.
const MinPassword = 8

// Camera is one channel of a device.
type Camera struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

// Config is the user's setup.
type Config struct {
	Enabled bool        `json:"enabled"`
	Drive   remote.Kind `json:"drive"`
	// Groups are the events whose clips are sent.
	Groups []string `json:"groups"`
	// Everyday sends every recording file too.
	Everyday bool `json:"everyday"`
	// Cameras to send; empty is every camera.
	Cameras []Camera `json:"cameras"`
	// Schedule is a week of hours ('c' send, '-' do not); empty is always.
	Schedule string `json:"schedule"`
	// KeepDays and MaxGB remove the oldest files from the storage; 0 is no
	// limit.
	KeepDays int `json:"keepDays"`
	MaxGB    int `json:"maxGB"`
	// LimitMbps is the most upload speed used; 0 is no limit.
	LimitMbps int  `json:"limitMbps"`
	Encrypt   bool `json:"encrypt"`
}

// DefaultConfig is off; files are plain, so the storage's own app plays them.
func DefaultConfig() Config {
	return Config{Groups: []string{GroupAlerts, GroupIncidents, GroupEvents}, Cameras: []Camera{}, KeepDays: 30, LimitMbps: 10}
}

// Errors.
var (
	ErrConfig   = errors.New("offsite: invalid setup")
	ErrPassword = errors.New("offsite: wrong password")
	// ErrNoPassword: encryption needs a password the first time.
	ErrNoPassword = errors.New("offsite: password needed")
	ErrNothing    = errors.New("offsite: nothing chosen to send")
	// ErrLocked: the file is encrypted by a computer whose password has not
	// been given here.
	ErrLocked  = errors.New("offsite: locked")
	ErrNotOurs = errors.New("offsite: not made by this installation")
)

// Check validates c.
func (c *Config) Check() error {
	if c.Groups == nil {
		c.Groups = []string{}
	}
	if c.Cameras == nil {
		c.Cameras = []Camera{}
	}
	for _, g := range c.Groups {
		if !slices.Contains([]string{GroupAlerts, GroupIncidents, GroupEvents, GroupMotion}, g) {
			return ErrConfig
		}
	}
	for _, x := range c.Cameras {
		if x.DeviceID == "" || x.Channel < 1 {
			return ErrConfig
		}
	}
	if c.Drive != "" && !slices.Contains(remote.Kinds, c.Drive) ||
		c.Schedule != "" && (len(c.Schedule) != 168 || strings.Trim(c.Schedule, "c-") != "") ||
		c.KeepDays < 0 || c.KeepDays > 3650 || c.MaxGB < 0 || c.MaxGB > 1<<20 || c.LimitMbps < 0 || c.LimitMbps > 10000 {
		return ErrConfig
	}
	if c.Enabled {
		if c.Drive == "" {
			return remote.ErrReconnect
		}
		if len(c.Groups) == 0 && !c.Everyday || c.Schedule != "" && !strings.Contains(c.Schedule, "c") {
			return ErrNothing
		}
	}
	return nil
}

func (c Config) wants(deviceID string, channel int) bool {
	return len(c.Cameras) == 0 || slices.Contains(c.Cameras, Camera{deviceID, channel})
}

// Clips reports whether clips of the channel's events are sent.
func (c Config) Clips(deviceID string, channel int) bool {
	return c.Enabled && len(c.Groups) > 0 && c.wants(deviceID, channel)
}

func (c Config) open(t time.Time) bool {
	if c.Schedule == "" {
		return true
	}
	t = t.Local()
	return c.Schedule[(int(t.Weekday())+6)%7*24+t.Hour()] == 'c'
}

// Store is the part of the database the service reads; the files it keeps
// are in DB.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	ListEvents(ctx context.Context, q store.EventQuery) ([]model.Event, error)
	ListRecordings(ctx context.Context, q store.RecordingQuery) ([]store.Recording, error)
}

// Options of New.
type Options struct {
	Store Store
	DB    *sql.DB
	Vault vault.Vault
	// Open returns a connection and its account.
	Open func(remote.Kind) (remote.Objects, string, error)
	// Install is this installation's mark.
	Install func() (string, error)
	Machine string
	DataDir string
	// Cameras names every channel.
	Cameras func(ctx context.Context) (map[Camera]string, error)
	// Watched reports whether somebody is viewing from outside: uploads then
	// leave them most of the line.
	Watched func() bool
	// DiskFree is the free space of a folder's disk (nil: not checked).
	DiskFree func(dir string) (free, total uint64, err error)
	Logger   *slog.Logger
	OnChange func(Status)
	Now      func() time.Time
	// WorkFactor of the password (scrypt log2 N); 0 is age's default.
	WorkFactor int
}

// Service is the uploader.
type Service struct {
	o    Options
	log  *slog.Logger
	wake chan struct{}
	// work is closed and replaced when something new may be sent.
	mu      sync.Mutex
	work    chan struct{}
	gen     int // grows with every change of setup or connection
	cancel  context.CancelFunc
	wctx    context.Context
	block   blocked
	sending map[string]*Progress
	unsaved map[string]sentFile // by kind: sent, and not yet written down
	space   *remote.Space
	spaceAt time.Time
	told    time.Time

	setMu    sync.Mutex // one change of setup at a time
	keyMu    sync.Mutex
	resumeMu sync.Mutex
	planMu   sync.Mutex
	cleanMu  sync.Mutex
	viewMu   sync.Mutex
	shareMu  sync.Mutex
	keySeen  time.Time // the key was on the storage; guarded by shareMu
	rate     limiter
}

// States of the whole uploader.
const (
	StateOff       = "off"
	StateIdle      = "idle"
	StateSending   = "sending"
	StateRetry     = "retry"     // the line or the service failed: tries again
	StateReconnect = "reconnect" // the person must sign in again
	StateFull      = "full"
	StatePassword  = "password" // encryption is on and its key is missing
)

// blocked is why nothing is being sent, and until when.
type blocked struct {
	state string
	err   string
	until time.Time
	times int
}

// Progress is a file on its way.
type Progress struct {
	ID     int64     `json:"id"`
	Camera string    `json:"camera"`
	Kind   string    `json:"kind"`
	Start  time.Time `json:"start"`
	Done   int64     `json:"done"`
	Size   int64     `json:"size"`
}

// Status for the app.
type Status struct {
	State   string    `json:"state"`
	Error   string    `json:"error,omitempty"`
	RetryAt time.Time `json:"retryAt,omitzero"`
	Account string    `json:"account,omitempty"`
	// Waiting, Failed and Missing count files: still to send, given up, and
	// not recorded on this computer when their turn came.
	Waiting   int           `json:"waiting"`
	Failed    int           `json:"failed"`
	FailedMsg string        `json:"failedError,omitempty"`
	Missing   int           `json:"missing"`
	Sent      int           `json:"sent"`
	SentBytes int64         `json:"sentBytes"`
	LastAt    time.Time     `json:"lastAt,omitzero"`
	Sending   []Progress    `json:"sending"`
	Slowed    bool          `json:"slowed,omitempty"` // somebody is viewing from outside
	Space     *remote.Space `json:"space,omitempty"`
}

// New returns a stopped service.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Watched == nil {
		o.Watched = func() bool { return false }
	}
	s := &Service{o: o, log: o.Logger, wake: make(chan struct{}, 1), work: make(chan struct{}), sending: map[string]*Progress{}, unsaved: map[string]sentFile{}}
	s.wctx, s.cancel = context.WithCancel(context.Background())
	s.rate.slow = o.Watched
	return s
}

// Config returns the setup.
func (s *Service) Config(ctx context.Context) Config {
	c := DefaultConfig()
	if v, err := s.o.Store.GetSetting(ctx, keyConfig); err == nil {
		_ = json.Unmarshal([]byte(v), &c)
	}
	if c.Check() != nil {
		c.Enabled = false
	}
	return c
}

// Set saves the setup. password is needed the first time encryption is
// turned on, and later only to change it.
func (s *Service) Set(ctx context.Context, c Config, password *string) (Config, error) {
	s.setMu.Lock()
	defer s.setMu.Unlock()
	if err := c.Check(); err != nil {
		return c, err
	}
	old := s.Config(ctx)
	if c.Enabled {
		// Turning it off must work without the storage.
		if _, _, err := s.o.Open(c.Drive); err != nil {
			return c, err
		}
	}
	if password != nil {
		if len([]rune(*password)) < MinPassword {
			return c, ErrNoPassword
		}
		if err := s.newKey(ctx, *password); err != nil {
			return c, err
		}
	} else if c.Enabled && c.Encrypt && !s.HasPassword() {
		return c, ErrNoPassword
	}
	b, _ := json.Marshal(c)
	if c.Enabled && !old.Enabled {
		// From now on: nothing from before is sent unasked.
		if err := s.savePlan(ctx, plan{Since: s.o.Now().UnixMilli()}); err != nil {
			return c, err
		}
	}
	if err := s.o.Store.SetSetting(ctx, keyConfig, string(b)); err != nil {
		return c, err
	}
	s.restart()
	if c.Enabled {
		go func() {
			if err := s.cleanup(context.WithoutCancel(ctx)); err != nil {
				s.log.Warn("offsite: remove old files", "err", err)
			}
		}()
	}
	return c, nil
}

// restart stops what is being sent and looks at the setup anew.
func (s *Service) restart() {
	s.mu.Lock()
	s.gen++
	s.cancel()
	s.wctx, s.cancel = context.WithCancel(context.Background())
	s.block = blocked{}
	s.space = nil
	close(s.work)
	s.work = make(chan struct{})
	s.mu.Unlock()
	s.poke()
	s.changed(true)
}

// Reconnected is called when a connection was made, replaced or removed.
func (s *Service) Reconnected() { s.restart() }

// Observe is told of every stored event.
func (s *Service) Observe(model.Event) { s.poke() }

func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run plans and sends until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.sweep(ctx)
	var wg sync.WaitGroup
	for _, lane := range []string{KindClip, KindRecording} {
		wg.Go(func() { s.lane(ctx, lane) })
	}
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		if err := s.Plan(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn("offsite: plan", "err", err)
		}
		select {
		case <-ctx.Done():
			s.mu.Lock()
			s.cancel()
			s.mu.Unlock()
			wg.Wait()
			return
		case <-t.C:
		case <-s.wake:
			// Events come in bursts.
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

func (s *Service) newWork() {
	s.mu.Lock()
	close(s.work)
	s.work = make(chan struct{})
	s.mu.Unlock()
}

// target names a storage: the same kind with another account is another one.
func target(c Config, account string) string { return string(c.Drive) + "|" + account }

// dest opens the chosen storage.
func (s *Service) dest(c Config) (remote.Objects, string, error) {
	if c.Drive == "" {
		return nil, "", remote.ErrReconnect
	}
	o, account, err := s.o.Open(c.Drive)
	return o, target(c, account), err
}

// Status returns the state of the uploader.
func (s *Service) Status(ctx context.Context) Status {
	c := s.Config(ctx)
	st := Status{State: StateOff, Sending: []Progress{}}
	_, t, err := s.dest(c)
	if err == nil {
		_, st.Account, _ = strings.Cut(t, "|")
	}
	me, ierr := s.o.Install()
	if ierr == nil {
		s.counts(ctx, me, t, &st)
	}
	if !c.Enabled {
		return st
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range []string{KindClip, KindRecording} {
		if p := s.sending[k]; p != nil {
			st.Sending = append(st.Sending, *p)
		}
	}
	st.Space = s.space
	st.Slowed = len(st.Sending) > 0 && s.o.Watched()
	switch {
	case err != nil:
		st.State = StateReconnect
	case c.Encrypt && !s.HasPassword():
		st.State = StatePassword
	case s.block.state != "":
		st.State, st.Error, st.RetryAt = s.block.state, s.block.err, s.block.until
	case len(st.Sending) > 0:
		st.State = StateSending
	default:
		st.State = StateIdle
	}
	return st
}

// changed tells the app, at most once a second unless now.
func (s *Service) changed(now bool) {
	if s.o.OnChange == nil {
		return
	}
	s.mu.Lock()
	if !now && time.Since(s.told) < time.Second {
		s.mu.Unlock()
		return
	}
	s.told = time.Now()
	s.mu.Unlock()
	s.o.OnChange(s.Status(context.Background()))
}

// Trouble is for the notification center: what needs the person, if
// anything.
func (s *Service) Trouble(ctx context.Context) (state, msg string) {
	if !s.Config(ctx).Enabled {
		return "", ""
	}
	st := s.Status(ctx)
	switch st.State {
	case StateReconnect, StateFull, StatePassword:
		return st.State, st.Error
	case StateRetry:
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.block.times >= 6 {
			return StateRetry, st.Error
		}
	}
	return "", ""
}

func (s *Service) dir(name string) string { return filepath.Join(s.o.DataDir, "offsite", name) }
