package lab

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Analyser runs the sidecar on a video (ai.Manager).
type Analyser interface {
	Analyse(ctx context.Context, spec ai.ScanSpec, feed func(ctx context.Context, w io.Writer) error, emit func(proto.Message)) (time.Time, error)
}

// Options configure a Manager.
type Options struct {
	// Dir is the lab's temporary folder; it is emptied at Start and Stop.
	Dir      string
	Media    Media
	Analyser Analyser
	// Notify gets each job's progress (at most 4 times a second, and at
	// every change of state).
	Notify func(Status)
	Logger *slog.Logger
	// Engine, when set, names the detector running (provider, model),
	// asked while the sidecar runs.
	Engine func() (provider, model string)
	// TTL is how long a finished job is kept (24 h).
	TTL time.Duration
	// Now is the clock (tests).
	Now func() time.Time
}

// States of a job.
const (
	StateCapturing = "capturing" // recording a stream
	StatePreparing = "preparing" // copying the stretch of the file
	StateReady     = "ready"     // the video is here; settings can be drawn
	StateAnalysing = "analysing"
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// maxJobs bounds the jobs kept: starting one more closes the oldest
// finished one.
const maxJobs = 4

// epoch is time 0 of the video in the sidecar's media clock.
var epoch = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// Settings is a channel's AI settings (same shape as ai.settings) plus the
// analysis rate.
type Settings struct {
	Kinds       []string    `json:"kinds"`
	Sensitivity string      `json:"sensitivity"`
	Zones       []zone.Zone `json:"zones"`
	FPS         int         `json:"fps"`
}

// Normalize checks the settings and fills the defaults: medium
// sensitivity, every kind, 10 fps with a counting line, else 5.
func (s *Settings) Normalize() error {
	kinds, err := zone.NormalizeClasses(s.Kinds)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	zones, err := zone.NormalizeZones(s.Zones)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if s.Sensitivity == "" {
		s.Sensitivity = zone.Medium
	}
	if !zone.ValidSensitivity(s.Sensitivity) {
		return invalidf("sensitivity")
	}
	if s.FPS == 0 {
		s.FPS = 5
		if len(zone.Lines(zones)) > 0 {
			s.FPS = 10
		}
	}
	if s.FPS < 1 || s.FPS > 15 {
		return invalidf("fps 1 to 15")
	}
	s.Kinds, s.Zones = kinds, zones
	return nil
}

func (s Settings) filter() *zone.Filter {
	return &zone.Filter{Classes: s.Kinds, Sensitivity: s.Sensitivity, Zones: s.Zones}
}

// OpenParams open a video: a file or a URL, and the stretch.
type OpenParams struct {
	Path string `json:"path,omitempty"`
	URL  string `json:"url,omitempty"`
	// StartSec (files) skips the beginning; Seconds is the length kept
	// (files: to the end, at most MaxSeconds; URLs: the recording,
	// DefaultURLSeconds).
	StartSec float64 `json:"startSec,omitempty"`
	Seconds  float64 `json:"seconds,omitempty"`
}

// StartParams analyse an open video with a channel's settings.
type StartParams struct {
	ID string `json:"id"`
	Settings
}

// Status is a job's state.
type Status struct {
	ID       string  `json:"id"`
	State    string  `json:"state"`
	Progress float64 `json:"progress"` // 0..1 of the current state
	Source   string  `json:"source"`
	IsURL    bool    `json:"isUrl,omitempty"`
	// Ready: the video is here (from the end of capturing/preparing).
	Ready    bool      `json:"ready"`
	Info     *Info     `json:"info,omitempty"`
	Runs     int       `json:"runs"` // analyses started on this video
	Frames   int       `json:"frames"`
	Objects  int       `json:"objects"`
	DetectMs float64   `json:"detectMs,omitempty"`
	Error    string    `json:"error,omitempty"`
	Created  time.Time `json:"created"`
}

// Count is one class's objects by direction.
type Count struct {
	In   int `json:"in"`
	Out  int `json:"out"`
	Pass int `json:"pass"`
}

// LineTotal is the crossings of one counting line, by class.
type LineTotal struct {
	ID     string           `json:"id"`
	Name   string           `json:"name,omitempty"`
	Totals map[string]Count `json:"totals"`
}

// Crossing is one counting line an object crossed, At in seconds.
type Crossing struct {
	Line string  `json:"line"`
	Dir  string  `json:"dir"`
	At   float64 `json:"at"`
}

// Object is one finished track; times are seconds from the start of the
// video.
type Object struct {
	ID        uint64     `json:"id"`
	Kind      string     `json:"kind"`
	Class     string     `json:"class"`
	Start     float64    `json:"start"`
	End       float64    `json:"end"`
	Score     float32    `json:"score"`
	Dir       string     `json:"dir"`
	Crossings []Crossing `json:"crossings"`
	Pictures  int        `json:"pictures"`
}

// Track is one box in a Frame, in 0..1 (short keys: a run has thousands of
// frames).
type Track struct {
	ID    uint64     `json:"i"`
	Class string     `json:"c"`
	Score float32    `json:"s"`
	Box   [4]float32 `json:"b"`
	Lost  bool       `json:"l,omitempty"`
}

// Frame is one analysed frame, T in seconds.
type Frame struct {
	T      float64 `json:"t"`
	Tracks []Track `json:"k"`
	Moved  bool    `json:"m,omitempty"`
}

// Timing says how fast the run went.
type Timing struct {
	Frames     int     `json:"frames"`
	DetectMs   float64 `json:"detectMs"`   // mean detector time per frame
	PerFrameMs float64 `json:"perFrameMs"` // wall time of the analysis per frame
	WallMs     int64   `json:"wallMs"`     // first to last frame
	StartMs    int64   `json:"startMs"`    // until the first frame (the sidecar starting, the model loading)
	PrepareMs  int64   `json:"prepareMs"`  // copying or recording the video
	Provider   string  `json:"provider,omitempty"`
	Model      string  `json:"model,omitempty"`
}

// Result is a finished run.
type Result struct {
	ID       string           `json:"id"`
	Source   string           `json:"source"`
	IsURL    bool             `json:"isUrl,omitempty"`
	Info     Info             `json:"info"`
	StartSec float64          `json:"startSec"`
	Settings Settings         `json:"settings"`
	Totals   map[string]Count `json:"totals"`
	Lines    []LineTotal      `json:"lines"`
	Objects  []Object         `json:"objects"`
	Timing   Timing           `json:"timing"`
	Created  time.Time        `json:"created"`
}

type job struct {
	status   Status
	open     OpenParams
	settings Settings
	src      Source
	dir      string
	info     Info
	cancel   context.CancelFunc // the whole job
	runStop  context.CancelFunc // the phase running, nil when idle
	done     chan struct{}      // closed when the phase running ends
	ctx      context.Context
	prepMs   int64
	result   *Result
	frames   []Frame
	notified time.Time
}

// Manager runs lab jobs: one phase (opening or analysing) at a time.
// Safe for concurrent use.
type Manager struct {
	o    Options
	log  *slog.Logger
	mu   sync.Mutex
	jobs map[string]*job
	busy string // id of the job whose phase runs
	stop chan struct{}
	wg   sync.WaitGroup
	shut bool
}

// New returns a Manager; call Start.
func New(o Options) *Manager {
	if o.TTL <= 0 {
		o.TTL = 24 * time.Hour
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Manager{o: o, log: log, jobs: map[string]*job{}, stop: make(chan struct{})}
}

// Start empties the lab folder (what a previous session left) and starts
// the janitor that removes jobs older than TTL.
func (m *Manager) Start() error {
	if err := os.RemoveAll(m.o.Dir); err != nil {
		return err
	}
	if err := os.MkdirAll(m.o.Dir, 0o700); err != nil {
		return err
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-m.stop:
				return
			case <-t.C:
				m.Sweep()
			}
		}
	}()
	return nil
}

// Stop cancels every job and deletes the lab folder.
func (m *Manager) Stop() {
	m.mu.Lock()
	if m.shut {
		m.mu.Unlock()
		return
	}
	m.shut = true
	close(m.stop)
	var waits []chan struct{}
	for _, j := range m.jobs {
		j.cancel()
		waits = append(waits, j.done)
	}
	m.mu.Unlock()
	for _, w := range waits {
		<-w
	}
	m.wg.Wait()
	_ = os.RemoveAll(m.o.Dir)
}

// Sweep removes jobs created more than TTL ago (the janitor calls it).
func (m *Manager) Sweep() {
	now := m.o.Now()
	m.mu.Lock()
	var old []string
	for id, j := range m.jobs {
		if now.Sub(j.status.Created) > m.o.TTL {
			old = append(old, id)
		}
	}
	m.mu.Unlock()
	for _, id := range old {
		_ = m.Close(id)
	}
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Open checks p and starts copying the file or recording the stream into a
// new job. The job is "ready" when the video is here.
func (m *Manager) Open(p OpenParams) (Status, error) {
	src, err := CheckSource(p.Path, p.URL)
	if err != nil {
		return Status{}, err
	}
	if math.IsNaN(p.StartSec) || math.IsNaN(p.Seconds) || p.StartSec < 0 || p.Seconds < 0 || p.Seconds > MaxSeconds {
		return Status{}, invalidf("length 0 to %d seconds", MaxSeconds)
	}
	if src.IsURL() {
		p.StartSec = 0
		if p.Seconds == 0 {
			p.Seconds = DefaultURLSeconds
		}
		if p.Seconds < MinURLSeconds {
			return Status{}, invalidf("record at least %d seconds", MinURLSeconds)
		}
	} else if p.Seconds == 0 {
		p.Seconds = MaxSeconds
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shut {
		return Status{}, ErrNotFound
	}
	if m.busy != "" {
		return Status{}, ErrBusy
	}
	m.trimLocked()
	id := newID()
	dir := filepath.Join(m.o.Dir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Status{}, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	state := StatePreparing
	if src.IsURL() {
		state = StateCapturing
	}
	j := &job{open: p, src: src, dir: dir, ctx: ctx, cancel: cancel, done: make(chan struct{}),
		status: Status{ID: id, State: state, Source: src.Label(), IsURL: src.IsURL(), Created: m.o.Now()}}
	m.jobs[id] = j
	m.busy = id
	st := j.status
	go m.prepare(j)
	return st, nil
}

// Analyse analyses an open video with settings. A video can be analysed
// again with other settings; the previous result is dropped.
func (m *Manager) Analyse(p StartParams) (Status, error) {
	if err := p.Settings.Normalize(); err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[p.ID]
	if j == nil || m.shut {
		return Status{}, ErrNotFound
	}
	if !j.status.Ready {
		return Status{}, ErrNotReady
	}
	if m.busy != "" {
		return Status{}, ErrBusy
	}
	_ = os.RemoveAll(filepath.Join(j.dir, "pics"))
	if err := os.MkdirAll(filepath.Join(j.dir, "pics"), 0o700); err != nil {
		return Status{}, err
	}
	ctx, stop := context.WithCancel(j.ctx)
	j.runStop, j.done = stop, make(chan struct{})
	j.settings, j.result, j.frames = p.Settings, nil, nil
	j.status.State, j.status.Progress, j.status.Error = StateAnalysing, 0, ""
	j.status.Frames, j.status.Objects, j.status.DetectMs = 0, 0, 0
	j.status.Runs++
	m.busy = j.status.ID
	st := j.status
	go m.analyse(ctx, j)
	return st, nil
}

// trimLocked closes the oldest idle jobs so a new one fits.
func (m *Manager) trimLocked() {
	for len(m.jobs) >= maxJobs {
		var oldest *job
		for _, j := range m.jobs {
			if j.status.ID != m.busy && (oldest == nil || j.status.Created.Before(oldest.status.Created)) {
				oldest = j
			}
		}
		if oldest == nil {
			return
		}
		oldest.cancel()
		delete(m.jobs, oldest.status.ID)
		_ = os.RemoveAll(oldest.dir)
	}
}

// update changes a job's status under the lock and notifies (throttled
// unless force).
func (m *Manager) update(j *job, force bool, f func(s *Status)) {
	m.mu.Lock()
	f(&j.status)
	st := j.status
	now := time.Now()
	send := force || now.Sub(j.notified) >= 250*time.Millisecond
	if send {
		j.notified = now
	}
	m.mu.Unlock()
	if send && m.o.Notify != nil {
		m.o.Notify(st)
	}
}

// end finishes a phase: f sets the outcome under the lock, then everyone is
// told.
func (m *Manager) end(j *job, f func()) {
	m.mu.Lock()
	if m.busy == j.status.ID {
		m.busy = ""
	}
	f()
	j.runStop = nil
	st := j.status
	done := j.done
	m.mu.Unlock()
	close(done)
	if m.o.Notify != nil {
		m.o.Notify(st)
	}
}

func (m *Manager) prepare(j *job) {
	t0 := time.Now()
	video := filepath.Join(j.dir, "video.mp4")
	info, err := m.o.Media.Prepare(j.ctx, j.src, j.open.StartSec, j.open.Seconds, video, func(f float64) {
		m.update(j, false, func(s *Status) { s.Progress = f })
	})
	if err == nil {
		var pic []byte
		if pic, err = m.o.Media.Picture(j.ctx, video); err == nil {
			err = os.WriteFile(filepath.Join(j.dir, "first.jpg"), pic, 0o600)
		}
	}
	m.end(j, func() {
		switch {
		case j.ctx.Err() != nil:
			j.status.State = StateCancelled
			_ = os.RemoveAll(j.dir)
		case err != nil:
			j.status.State, j.status.Error = StateFailed, err.Error()
			_ = os.RemoveAll(j.dir)
			m.log.Info("lab: open failed", "id", j.status.ID, "err", err)
		default:
			j.info, j.prepMs = info, time.Since(t0).Milliseconds()
			in := info
			j.status.State, j.status.Progress, j.status.Ready, j.status.Info = StateReady, 1, true, &in
		}
	})
}

func secs(t time.Time) float64 { return math.Round(t.Sub(epoch).Seconds()*1000) / 1000 }

func (m *Manager) analyse(ctx context.Context, j *job) {
	res, frames, err := m.run(ctx, j)
	m.end(j, func() {
		switch {
		case j.ctx.Err() != nil:
			j.status.State, j.status.Ready = StateCancelled, false
			_ = os.RemoveAll(j.dir)
		case ctx.Err() != nil:
			j.status.State = StateReady // this analysis stopped; the video stays
		case err != nil:
			j.status.State, j.status.Error = StateFailed, err.Error()
			m.log.Info("lab: analysis failed", "id", j.status.ID, "err", err)
		default:
			j.status.State, j.status.Progress = StateDone, 1
			j.result, j.frames = res, frames
		}
	})
}

func (m *Manager) run(ctx context.Context, j *job) (*Result, []Frame, error) {
	m.mu.Lock()
	set, info, id := j.settings, j.info, j.status.ID
	m.mu.Unlock()
	var (
		frames   []Frame
		objects  []Object
		statN    int
		statMs   float64
		picErr   error
		duration = max(info.Duration, 0.001)
	)
	t1 := time.Now()
	var first, last time.Time
	var provider, model string
	emit := func(msg proto.Message) {
		switch msg.Type {
		case proto.TypeFrame:
			if msg.Frame == nil {
				return
			}
			last = time.Now()
			if first.IsZero() {
				first = last
				if m.o.Engine != nil {
					provider, model = m.o.Engine()
				}
			}
			f := Frame{T: secs(msg.Frame.T), Moved: msg.Frame.CameraMoved, Tracks: make([]Track, 0, len(msg.Frame.Tracks))}
			for _, t := range msg.Frame.Tracks {
				f.Tracks = append(f.Tracks, Track{ID: t.ID, Class: t.Class, Score: t.Score, Box: t.Box, Lost: t.Lost})
			}
			frames = append(frames, f)
			n := len(frames)
			m.update(j, false, func(s *Status) { s.Frames, s.Progress = n, min(f.T/duration, 1) })
		case proto.TypeObject:
			o := Object{ID: msg.Key, Kind: msg.Kind, Class: msg.Class, Start: secs(msg.Start), End: secs(msg.End),
				Score: msg.Score, Dir: msg.Dir, Crossings: []Crossing{}}
			for _, c := range msg.Crossings {
				o.Crossings = append(o.Crossings, Crossing{Line: c.Line, Dir: c.Dir, At: secs(c.At)})
			}
			for i, b := range msg.JPEGs {
				if err := os.WriteFile(filepath.Join(j.dir, "pics", fmt.Sprintf("%d-%d.jpg", o.ID, i)), b, 0o600); err != nil {
					picErr = err
					break
				}
				o.Pictures = i + 1
			}
			objects = append(objects, o)
			n := len(objects)
			m.update(j, false, func(s *Status) { s.Objects = n })
		case proto.TypeStats:
			if msg.Frames > 0 {
				statMs += msg.DetectMs * float64(msg.Frames)
				statN += msg.Frames
				mean := statMs / float64(statN)
				m.update(j, false, func(s *Status) { s.DetectMs = math.Round(mean*10) / 10 })
			}
		}
	}
	spec := ai.ScanSpec{Label: "lab " + id, Start: epoch, Speed: 1, FPS: set.FPS, Filter: set.filter(),
		Path: filepath.Join(j.dir, "video.mp4"), Lab: true}
	if _, err := m.o.Analyser.Analyse(ctx, spec, nil, emit); err != nil {
		return nil, nil, err
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if picErr != nil {
		return nil, nil, picErr
	}
	if first.IsZero() {
		first, last = t1, time.Now()
	}
	wall := last.Sub(first)
	sort.SliceStable(objects, func(a, b int) bool { return objects[a].Start < objects[b].Start })
	m.mu.Lock()
	res := &Result{ID: id, Source: j.status.Source, IsURL: j.status.IsURL, Info: info, StartSec: j.open.StartSec,
		Settings: set, Objects: objects, Created: j.status.Created}
	prep := j.prepMs
	m.mu.Unlock()
	res.Totals, res.Lines = totals(objects, zone.Lines(set.Zones))
	res.Timing = Timing{Frames: len(frames), WallMs: wall.Milliseconds(), StartMs: first.Sub(t1).Milliseconds(), PrepareMs: prep,
		Provider: provider, Model: model,
		PerFrameMs: math.Round(float64(wall.Microseconds())/1000/float64(max(len(frames)-1, 1))*10) / 10}
	if statN > 0 {
		res.Timing.DetectMs = math.Round(statMs/float64(statN)*10) / 10
	}
	// Kept beside the video for whoever opens the folder; the RPCs serve
	// them from memory.
	if b, err := json.Marshal(res); err == nil {
		_ = os.WriteFile(filepath.Join(j.dir, "result.json"), b, 0o600)
	}
	if b, err := json.Marshal(frames); err == nil {
		_ = os.WriteFile(filepath.Join(j.dir, "frames.json"), b, 0o600)
	}
	return res, frames, nil
}

// totals counts each object once by its direction (as ai_counts does) and
// each line's crossings.
func totals(objects []Object, lines []zone.Zone) (map[string]Count, []LineTotal) {
	all := map[string]Count{}
	per := map[string]map[string]Count{}
	for _, o := range objects {
		c := all[o.Class]
		switch o.Dir {
		case proto.DirIn:
			c.In++
		case proto.DirOut:
			c.Out++
		default:
			c.Pass++
		}
		all[o.Class] = c
		for _, x := range o.Crossings {
			if per[x.Line] == nil {
				per[x.Line] = map[string]Count{}
			}
			lc := per[x.Line][o.Class]
			if x.Dir == proto.DirIn {
				lc.In++
			} else {
				lc.Out++
			}
			per[x.Line][o.Class] = lc
		}
	}
	out := make([]LineTotal, 0, len(lines))
	for _, l := range lines {
		t := per[l.ID]
		if t == nil {
			t = map[string]Count{}
		}
		out = append(out, LineTotal{ID: l.ID, Name: l.Name, Totals: t})
	}
	return all, out
}

func (m *Manager) get(id string) (*job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil {
		return nil, ErrNotFound
	}
	return j, nil
}

// Status returns a job's state.
func (m *Manager) Status(id string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil {
		return Status{}, ErrNotFound
	}
	return j.status, nil
}

// List returns every job, newest first.
func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Status, 0, len(m.jobs))
	for _, j := range m.jobs {
		out = append(out, j.status)
	}
	slices.SortFunc(out, func(a, b Status) int { return b.Created.Compare(a.Created) })
	return out
}

// Cancel stops what a job is doing and deletes it with its files (the
// video too). It waits until the job has stopped; the job's last status
// ("cancelled") stays readable until Close or the janitor.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	j := m.jobs[id]
	if j == nil {
		m.mu.Unlock()
		return ErrNotFound
	}
	running := j.runStop != nil || (m.busy == id)
	done := j.done
	j.cancel()
	m.mu.Unlock()
	<-done
	if !running {
		m.mu.Lock()
		j.status.State, j.status.Ready, j.status.Info = StateCancelled, false, nil
		j.result, j.frames = nil, nil
		st := j.status
		m.mu.Unlock()
		_ = os.RemoveAll(j.dir)
		if m.o.Notify != nil {
			m.o.Notify(st)
		}
	}
	return nil
}

// StopRun ends the analysis running on a job but keeps its video, so it can
// be analysed again (the UI's "Stop").
func (m *Manager) StopRun(id string) error {
	m.mu.Lock()
	j := m.jobs[id]
	if j == nil {
		m.mu.Unlock()
		return ErrNotFound
	}
	stop, done := j.runStop, j.done
	m.mu.Unlock()
	if stop == nil {
		return nil
	}
	stop()
	<-done
	return nil
}

// Close cancels a job if it runs, deletes its files and forgets it.
func (m *Manager) Close(id string) error {
	j, err := m.get(id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	done := j.done
	m.mu.Unlock()
	j.cancel()
	<-done
	m.mu.Lock()
	delete(m.jobs, id)
	m.mu.Unlock()
	return os.RemoveAll(j.dir)
}

// First returns the first frame of an open video (JPEG).
func (m *Manager) First(id string) ([]byte, error) {
	m.mu.Lock()
	j := m.jobs[id]
	ready := j != nil && j.status.Ready
	m.mu.Unlock()
	if j == nil {
		return nil, ErrNotFound
	}
	if !ready {
		return nil, ErrNotReady
	}
	return os.ReadFile(filepath.Join(j.dir, "first.jpg"))
}

// Video returns the path of an open video.
func (m *Manager) Video(id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil {
		return "", ErrNotFound
	}
	if !j.status.Ready {
		return "", ErrNotReady
	}
	return filepath.Join(j.dir, "video.mp4"), nil
}

func (m *Manager) finished(id string) (*job, *Result, []Frame, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil {
		return nil, nil, nil, ErrNotFound
	}
	if j.result == nil {
		return nil, nil, nil, ErrNotReady
	}
	return j, j.result, j.frames, nil
}

// Result returns a finished analysis and the path of its video.
func (m *Manager) Result(id string) (*Result, string, error) {
	j, res, _, err := m.finished(id)
	if err != nil {
		return nil, "", err
	}
	return res, filepath.Join(j.dir, "video.mp4"), nil
}

// Frames returns a finished analysis's frames between from and to seconds
// (to <= 0: to the end).
func (m *Manager) Frames(id string, from, to float64) ([]Frame, error) {
	_, _, frames, err := m.finished(id)
	if err != nil {
		return nil, err
	}
	lo := sort.Search(len(frames), func(i int) bool { return frames[i].T >= from })
	hi := len(frames)
	if to > 0 {
		hi = sort.Search(len(frames), func(i int) bool { return frames[i].T > to })
	}
	if lo >= hi {
		return []Frame{}, nil
	}
	return frames[lo:hi], nil
}

// Picture returns picture n of an object.
func (m *Manager) Picture(id string, object uint64, n int) ([]byte, error) {
	j, res, _, err := m.finished(id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(res.Objects, func(o Object) bool { return o.ID == object })
	if i < 0 || n < 0 || n >= res.Objects[i].Pictures {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(filepath.Join(j.dir, "pics", fmt.Sprintf("%d-%d.jpg", object, n)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return b, err
}
