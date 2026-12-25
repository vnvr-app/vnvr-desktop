// Package scan finds people and vehicles in recordings instead of someone
// watching them: a search answers at once
// from what was already analysed, and the rest becomes a scan job. A job
// is cut into chunks (one channel, at most 10 minutes) that run a few at a
// time through the AI sidecar, recordings on this computer first, the
// recorder's own playback for the rest. Results arrive as they are found,
// what was analysed is remembered (coverage), and jobs go on after a
// restart.
package scan

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

// Kinds of appearance.
const (
	KindPerson  = "person"
	KindVehicle = "vehicle"
	KindOther   = "other"
)

// Sources of a chunk's video.
const (
	SourceLocal  = "local"  // a file recorded on this computer
	SourceDevice = "device" // the recorder's playback
)

// Job and chunk states.
const (
	StateRunning   = "running"
	StateDone      = "done"
	StateCancelled = "cancelled"
	StateFailed    = "failed" // every chunk failed
	statePending   = "pending"
)

// Limits.
const (
	ChunkLen      = 10 * time.Minute
	MaxSpan       = 7 * 24 * time.Hour // one search, per channel
	MaxChannels   = 16
	MaxResults    = 1000 // per channel
	Retention     = 30 * 24 * time.Hour
	keepJobs      = 7 * 24 * time.Hour
	defaultFPS    = 2
	defaultWorker = 2
	// plateFPS: a passing vehicle is in view a short time only.
	plateFPS = 5
)

var (
	ErrNotFound = errors.New("scan: not found")
	ErrInvalid  = errors.New("scan: invalid query")
)

// Channel is one camera of one device.
type Channel struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

func (c Channel) String() string { return fmt.Sprintf("%s:%d", c.DeviceID, c.Channel) }

// Appearance is someone or something found in a recording.
type Appearance struct {
	ID       int64     `json:"id"`
	DeviceID string    `json:"deviceId"`
	Channel  int       `json:"channel"`
	Kind     string    `json:"kind"`
	Class    string    `json:"class,omitempty"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	MaxCount int       `json:"maxCount"`
	Score    float32   `json:"score"`
	Picture  bool      `json:"picture"`
	Source   string    `json:"source"`
}

// Piece is a stretch of recording that can be analysed.
type Piece struct {
	Start, End time.Time // the wanted part
	// VideoStart is where the video handed to the analyser begins: Start
	// for the recorder's playback, the file's start for a local file.
	VideoStart time.Time
	Source     string
	// Ref finds the video again (a local recording's id).
	Ref string
	// Event: recorded for motion or an alarm, scanned first.
	Event bool
	// Whole: cannot be cut (a file is always read from its beginning).
	Whole bool
	// Plates: read for licence plates, so the main stream is wanted.
	Plates bool
}

// Footage finds and plays recordings.
type Footage interface {
	// Pieces lists what is recorded in [from, to), recordings on this
	// computer first and the recorder's for the rest, cut to [from, to).
	Pieces(ctx context.Context, ch Channel, from, to time.Time, plates bool) ([]Piece, error)
	// Open returns how to write the video of p (fragmented MP4) from
	// p.VideoStart, and its playback speed (1 = real time; retimed).
	Open(ctx context.Context, ch Channel, p Piece) (feed func(ctx context.Context, w io.Writer) error, speed int, err error)
}

// Analyser runs the AI on a stretch of video (ai.Manager).
type Analyser interface {
	Analyse(ctx context.Context, spec ai.ScanSpec, feed func(ctx context.Context, w io.Writer) error, emit func(proto.Message)) (time.Time, error)
}

// Options configure a Manager.
type Options struct {
	DB       *sql.DB
	Footage  Footage
	Analyser Analyser
	// Plate stores a plate a scan read and reports whether it was new.
	Plate func(ctx context.Context, ch Channel, msg proto.Message) bool
	// PictureDir keeps <appearance id>.jpg.
	PictureDir string
	// Notify sends ai.result and ai.scan.progress.
	Notify  func(method string, params any)
	Logger  *slog.Logger
	Now     func() time.Time
	Workers int // chunks analysed at once (2)
	FPS     int // frames per second of recording (2)
}

// Query is one search.
type Query struct {
	Channels []Channel `json:"channels"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	// Kinds filters the results (empty: all). Scans always find every
	// kind, so a later search for another kind needs no new scan.
	Kinds []string `json:"kinds,omitempty"`
	// Plates scans for licence plates instead of people and vehicles; its
	// results go to Options.Plate and it has its own coverage.
	Plates bool `json:"plates,omitempty"`
}

// ChannelCoverage tells what a search could look at on one channel.
type ChannelCoverage struct {
	Channel
	Analyzed []Range `json:"analyzed"`
	// Missing is not analysed yet; Unrecorded has no recording to analyse.
	Missing    []Range `json:"missing"`
	Unrecorded []Range `json:"unrecorded"`
}

// Result is what a search returns at once.
type Result struct {
	Results  []Appearance      `json:"results"`
	Coverage []ChannelCoverage `json:"coverage"`
	// JobID is set when a scan was started for the missing parts.
	JobID string `json:"jobId,omitempty"`
}

// Progress is a job's state (ai.scan.status, ai.scan.progress).
type Progress struct {
	JobID       string    `json:"jobId"`
	State       string    `json:"state"`
	ChunksDone  int       `json:"chunksDone"`
	ChunksTotal int       `json:"chunksTotal"`
	Failed      int       `json:"failed"`
	Found       int       `json:"found"`
	EtaSec      int       `json:"etaSec"`
	Query       Query     `json:"query"`
	Created     time.Time `json:"created"`
	Error       string    `json:"error,omitempty"`
}

// ResultNotice is ai.result.
type ResultNotice struct {
	JobID      string     `json:"jobId"`
	Appearance Appearance `json:"appearance"`
}

type chunk struct {
	Piece
	idx      int
	ch       Channel
	priority int
	state    string
	found    int
	err      string
}

type job struct {
	id      string
	query   Query
	state   string
	err     string
	created time.Time
	ended   time.Time
	chunks  []*chunk
	cancel  map[int]context.CancelFunc // running chunks
}

// Manager is safe for concurrent use.
type Manager struct {
	o   Options
	db  db
	log *slog.Logger

	mu      sync.Mutex
	jobs    map[string]*job
	order   []string                 // job ids, oldest first
	busy    map[string]bool          // slot -> in use (one playback per device)
	inWork  map[string]bool          // channel+start of running chunks
	avg     map[string]time.Duration // source -> mean chunk time
	wake    chan struct{}
	lastPub map[string]time.Time
	ctx     context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup
}

// New returns a manager; call Start.
func New(o Options) *Manager {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Workers <= 0 {
		o.Workers = defaultWorker
	}
	if o.FPS <= 0 {
		o.FPS = defaultFPS
	}
	if o.Notify == nil {
		o.Notify = func(string, any) {}
	}
	return &Manager{o: o, db: db{o.DB}, log: o.Logger, jobs: map[string]*job{}, busy: map[string]bool{},
		inWork: map[string]bool{}, avg: map[string]time.Duration{}, wake: make(chan struct{}, 1), lastPub: map[string]time.Time{}}
}

// Start loads unfinished jobs and starts the workers.
func (m *Manager) Start(ctx context.Context) error {
	m.ctx, m.stop = context.WithCancel(ctx)
	jobs, err := m.db.loadJobs(ctx, m.o.Now().Add(-keepJobs))
	if err != nil {
		return err
	}
	m.mu.Lock()
	for _, j := range jobs {
		j.cancel = map[int]context.CancelFunc{}
		m.jobs[j.id] = j
		m.order = append(m.order, j.id)
	}
	m.mu.Unlock()
	for range m.o.Workers {
		m.wg.Add(1)
		go m.worker()
	}
	m.wg.Add(1)
	go m.pruneLoop()
	m.kick()
	return nil
}

// Stop ends the workers; running chunks are resumed at the next Start.
func (m *Manager) Stop() {
	if m.stop != nil {
		m.stop()
	}
	m.wg.Wait()
}

func (m *Manager) kick() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Search answers from what was analysed and starts a job for the rest.
func (m *Manager) Search(ctx context.Context, q Query) (Result, error) {
	if len(q.Channels) == 0 || len(q.Channels) > MaxChannels || q.From.IsZero() || !q.To.After(q.From) || q.To.Sub(q.From) > MaxSpan {
		return Result{}, ErrInvalid
	}
	for _, k := range q.Kinds {
		if k != KindPerson && k != KindVehicle && k != KindOther {
			return Result{}, ErrInvalid
		}
	}
	now := m.o.Now()
	if q.To.After(now) {
		q.To = now // the future has no recordings
	}
	q.From, q.To = q.From.UTC(), q.To.UTC()
	res := Result{Results: []Appearance{}, Coverage: []ChannelCoverage{}}
	var chunks []*chunk
	seen := map[Channel]bool{}
	for _, ch := range q.Channels {
		if ch.DeviceID == "" || ch.Channel < 1 {
			return Result{}, ErrInvalid
		}
		if seen[ch] {
			continue
		}
		seen[ch] = true
		cov := ChannelCoverage{Channel: ch, Analyzed: []Range{}, Missing: []Range{}, Unrecorded: []Range{}}
		if q.To.After(q.From) {
			analysed, err := m.db.coverage(ctx, ch, q.From, q.To, q.Plates)
			if err != nil {
				return Result{}, err
			}
			cov.Analyzed = append(cov.Analyzed, analysed...)
			if !q.Plates {
				found, err := m.db.appearances(ctx, ch, q.From, q.To, q.Kinds, MaxResults)
				if err != nil {
					return Result{}, err
				}
				res.Results = append(res.Results, found...)
			}
			for _, miss := range Subtract(q.From, q.To, analysed) {
				pieces, err := m.o.Footage.Pieces(ctx, ch, miss.Start, miss.End, q.Plates)
				if err != nil {
					return Result{}, err
				}
				var have []Range
				for _, p := range pieces {
					have = append(have, Range{p.Start, p.End})
					p.Plates = q.Plates
					chunks = append(chunks, cut(ch, p)...)
				}
				cov.Missing = append(cov.Missing, Merge(have, 0)...)
				cov.Unrecorded = append(cov.Unrecorded, Subtract(miss.Start, miss.End, have)...)
			}
		}
		res.Coverage = append(res.Coverage, cov)
	}
	sort.SliceStable(res.Results, func(i, j int) bool { return res.Results[i].Start.Before(res.Results[j].Start) })
	if len(chunks) == 0 {
		return res, nil
	}
	// Motion/alarm recordings first, then oldest first.
	sort.SliceStable(chunks, func(i, j int) bool {
		if chunks[i].Event != chunks[j].Event {
			return chunks[i].Event
		}
		return chunks[i].Start.Before(chunks[j].Start)
	})
	for i, c := range chunks {
		c.idx, c.priority, c.state = i, i, statePending
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	j := &job{id: hex.EncodeToString(rnd[:]), query: q, state: StateRunning, created: now, chunks: chunks, cancel: map[int]context.CancelFunc{}}
	if err := m.db.addJob(ctx, j); err != nil {
		return Result{}, err
	}
	m.mu.Lock()
	m.jobs[j.id] = j
	m.order = append(m.order, j.id)
	m.mu.Unlock()
	res.JobID = j.id
	m.log.Info("ai scan: job started", "job", j.id, "chunks", len(chunks), "channels", len(q.Channels))
	m.publish(j, true)
	m.kick()
	return res, nil
}

// cut splits a piece into chunks of at most ChunkLen.
func cut(ch Channel, p Piece) []*chunk {
	if p.Whole {
		return []*chunk{{Piece: p, ch: ch}}
	}
	var out []*chunk
	for s := p.Start; s.Before(p.End); s = s.Add(ChunkLen) {
		c := p
		c.Start, c.VideoStart = s, s
		if e := s.Add(ChunkLen); e.Before(p.End) {
			c.End = e
		}
		out = append(out, &chunk{Piece: c, ch: ch})
	}
	return out
}

// Status returns a job's progress.
func (m *Manager) Status(id string) (Progress, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return Progress{}, ErrNotFound
	}
	return m.progressLocked(j), nil
}

// List returns the jobs that run or ended in the last 7 days, newest first.
func (m *Manager) List() []Progress {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Progress{}
	for i := len(m.order) - 1; i >= 0; i-- {
		out = append(out, m.progressLocked(m.jobs[m.order[i]]))
	}
	return out
}

// Cancel stops a job; what it found is kept.
func (m *Manager) Cancel(ctx context.Context, id string) error {
	m.mu.Lock()
	j, ok := m.jobs[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if j.state != StateRunning {
		m.mu.Unlock()
		return nil
	}
	j.state, j.ended = StateCancelled, m.o.Now()
	for _, cancel := range j.cancel {
		cancel()
	}
	m.mu.Unlock()
	m.publish(j, true)
	return m.db.setJob(ctx, j)
}

// Picture returns an appearance's picture.
func (m *Manager) Picture(ctx context.Context, id int64) ([]byte, error) {
	a, err := m.db.appearance(ctx, id)
	if err != nil {
		return nil, err
	}
	if !a.Picture || m.o.PictureDir == "" {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(m.picturePath(id))
	if err != nil {
		return nil, ErrNotFound
	}
	return b, nil
}

func (m *Manager) picturePath(id int64) string {
	return filepath.Join(m.o.PictureDir, fmt.Sprintf("%d.jpg", id))
}

func (m *Manager) progressLocked(j *job) Progress {
	p := Progress{JobID: j.id, State: j.state, ChunksTotal: len(j.chunks), Query: j.query, Created: j.created, Error: j.err}
	var left time.Duration
	for _, c := range j.chunks {
		switch c.state {
		case StateDone:
			p.ChunksDone++
		case StateFailed:
			p.ChunksDone++
			p.Failed++
		default:
			if avg := m.avg[c.Source]; avg > 0 {
				left += avg
			} else {
				left += c.End.Sub(c.VideoStart) / 4 // a guess until one chunk is timed
			}
		}
		p.Found += c.found
	}
	if j.state == StateRunning {
		p.EtaSec = int((left / time.Duration(m.o.Workers)).Seconds())
	}
	return p
}

// publish sends ai.scan.progress, at most once a second unless force.
func (m *Manager) publish(j *job, force bool) {
	m.mu.Lock()
	now := time.Now()
	if !force && now.Sub(m.lastPub[j.id]) < time.Second {
		m.mu.Unlock()
		return
	}
	m.lastPub[j.id] = now
	p := m.progressLocked(j)
	m.mu.Unlock()
	m.o.Notify("ai.scan.progress", p)
}

// ---- workers ----

func slotOf(c *chunk) string {
	if c.Source == SourceDevice {
		return "device:" + c.ch.DeviceID
	}
	return ""
}

func workKey(c *chunk) string {
	k := c.ch.String() + "@" + c.Start.String()
	if c.Plates {
		k += " plates"
	}
	return k
}

// next picks the first pending chunk of the oldest running job whose
// recorder is free, and marks it running.
func (m *Manager) next() (*job, *chunk, context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.order {
		j := m.jobs[id]
		if j.state != StateRunning {
			continue
		}
		for _, c := range j.chunks {
			if c.state != statePending {
				continue
			}
			slot := slotOf(c)
			if (slot != "" && m.busy[slot]) || m.inWork[workKey(c)] {
				continue
			}
			if slot != "" {
				m.busy[slot] = true
			}
			m.inWork[workKey(c)] = true
			c.state = StateRunning
			ctx, cancel := context.WithCancel(m.ctx)
			j.cancel[c.idx] = cancel
			return j, c, ctx
		}
	}
	return nil, nil, nil
}

func (m *Manager) worker() {
	defer m.wg.Done()
	for {
		j, c, ctx := m.next()
		if c == nil {
			select {
			case <-m.ctx.Done():
				return
			case <-m.wake:
				m.kick() // let the other workers look too
				select {
				case <-m.ctx.Done():
					return
				case <-time.After(200 * time.Millisecond):
				}
			case <-time.After(5 * time.Second):
			}
			continue
		}
		m.runChunk(ctx, j, c)
		m.mu.Lock()
		if cancel := j.cancel[c.idx]; cancel != nil {
			cancel()
		}
		delete(j.cancel, c.idx)
		if s := slotOf(c); s != "" {
			delete(m.busy, s)
		}
		delete(m.inWork, workKey(c))
		m.mu.Unlock()
		m.finishJob(j)
		m.kick()
	}
}

func (m *Manager) runChunk(ctx context.Context, j *job, c *chunk) {
	t0 := time.Now()
	err := m.analyse(ctx, j, c)
	if m.ctx.Err() != nil {
		return // shutting down: the chunk is resumed at the next start
	}
	m.mu.Lock()
	cancelled := j.state == StateCancelled
	switch {
	case err == nil:
		c.state = StateDone
		d := time.Since(t0)
		if old := m.avg[c.Source]; old > 0 {
			m.avg[c.Source] = (old*3 + d) / 4
		} else {
			m.avg[c.Source] = d
		}
	case cancelled:
		c.state = statePending // stays pending in a cancelled job
	default:
		c.state, c.err = StateFailed, err.Error()
	}
	m.mu.Unlock()
	if err != nil && !cancelled {
		m.log.Warn("ai scan: chunk failed", "job", j.id, "channel", c.ch.String(), "start", c.Start, "err", err)
	}
	if err := m.db.setChunk(context.WithoutCancel(ctx), j.id, c); err != nil {
		m.log.Warn("ai scan: save failed", "err", err)
	}
	m.publish(j, false)
}

// analyse runs one chunk, storing what it finds and what it covered.
func (m *Manager) analyse(ctx context.Context, j *job, c *chunk) error {
	// Another job may have analysed it meanwhile.
	if done, err := m.db.coverage(ctx, c.ch, c.Start, c.End, c.Plates); err == nil && Total(done) >= c.End.Sub(c.Start) {
		return nil
	}
	feed, speed, err := m.o.Footage.Open(ctx, c.ch, c.Piece)
	if err != nil {
		return err
	}
	type open struct {
		a   Appearance
		jpg []byte
	}
	opens := map[uint64]*open{}
	emit := func(msg proto.Message) {
		if c.Plates {
			// One message per vehicle, when it left the picture.
			if msg.Type == proto.TypeObject && plate.VehicleClass(msg.Class) && (msg.PlateConfidence != "" || len(msg.JPEG) > 0) && m.o.Plate != nil &&
				!msg.End.Before(c.Start) && msg.Start.Before(c.End) && m.o.Plate(context.WithoutCancel(ctx), c.ch, msg) {
				m.mu.Lock()
				c.found++
				m.mu.Unlock()
				m.publish(j, false)
			}
			return
		}
		switch msg.Type {
		case proto.TypeStart:
			kind := msg.Kind
			if kind == "object" || kind == "" {
				kind = KindOther
			}
			opens[msg.Key] = &open{a: Appearance{DeviceID: c.ch.DeviceID, Channel: c.ch.Channel, Kind: kind, Class: msg.Class,
				Start: msg.Start.UTC(), MaxCount: max(msg.MaxCount, 1), Score: msg.Score, Source: "scan"}, jpg: msg.JPEG}
		case proto.TypePicture:
			if o := opens[msg.Key]; o != nil && len(o.jpg) == 0 {
				o.jpg = msg.JPEG
			}
		case proto.TypeEnd:
			o := opens[msg.Key]
			if o == nil {
				return
			}
			delete(opens, msg.Key)
			o.a.End = msg.End.UTC()
			if o.a.End.Before(o.a.Start) {
				o.a.End = o.a.Start
			}
			o.a.MaxCount = max(o.a.MaxCount, msg.MaxCount)
			o.a.Score = max(o.a.Score, msg.Score)
			if len(o.jpg) == 0 {
				o.jpg = msg.JPEG
			}
			// A file read from its beginning: keep only the wanted part.
			if o.a.End.Before(c.Start) || !o.a.Start.Before(c.End) {
				return
			}
			m.store(ctx, j, c, o.a, o.jpg)
		}
	}
	fps := m.o.FPS
	if c.Plates {
		fps = plateFPS
	}
	reached, err := m.o.Analyser.Analyse(ctx, ai.ScanSpec{Label: "scan " + c.ch.String(), Start: c.VideoStart, End: c.End, Speed: speed, FPS: fps, Plates: c.Plates}, feed, emit)
	if err != nil {
		return err
	}
	if reached.IsZero() {
		return errors.New("no video in this recording")
	}
	// Analysed up to the last frame and one frame step past it.
	end := reached.Add(time.Second / time.Duration(fps))
	if end.After(c.End) || c.End.Sub(end) < 2*time.Second {
		end = c.End
	}
	return m.db.addCoverage(context.WithoutCancel(ctx), c.ch, Range{c.VideoStart, end}, c.Plates)
}

func (m *Manager) store(ctx context.Context, j *job, c *chunk, a Appearance, jpg []byte) {
	sctx := context.WithoutCancel(ctx)
	id, err := m.db.addAppearance(sctx, a)
	if err != nil {
		m.log.Warn("ai scan: store failed", "err", err)
		return
	}
	a.ID = id
	if len(jpg) > 2 && jpg[0] == 0xFF && jpg[1] == 0xD8 && m.o.PictureDir != "" {
		if err := os.MkdirAll(m.o.PictureDir, 0o700); err == nil {
			path := m.picturePath(id)
			if os.WriteFile(path+".tmp", jpg, 0o600) == nil && os.Rename(path+".tmp", path) == nil && m.db.setPicture(sctx, id) == nil {
				a.Picture = true
			}
		}
	}
	m.mu.Lock()
	c.found++
	m.mu.Unlock()
	if len(j.query.Kinds) == 0 || slices.Contains(j.query.Kinds, a.Kind) {
		m.o.Notify("ai.result", ResultNotice{JobID: j.id, Appearance: a})
	}
	m.publish(j, false)
}

// finishJob ends a job whose chunks are all done or failed.
func (m *Manager) finishJob(j *job) {
	m.mu.Lock()
	if j.state != StateRunning {
		m.mu.Unlock()
		return
	}
	failed := 0
	for _, c := range j.chunks {
		switch c.state {
		case StateDone:
		case StateFailed:
			failed++
		default:
			m.mu.Unlock()
			return
		}
	}
	j.state, j.ended = StateDone, m.o.Now()
	if failed == len(j.chunks) {
		j.state = StateFailed
		j.err = j.chunks[0].err
	}
	m.mu.Unlock()
	m.log.Info("ai scan: job ended", "job", j.id, "state", j.state, "failed", failed)
	if err := m.db.setJob(context.Background(), j); err != nil {
		m.log.Warn("ai scan: save failed", "err", err)
	}
	m.publish(j, true)
}

func (m *Manager) pruneLoop() {
	defer m.wg.Done()
	for {
		now := m.o.Now()
		ids, err := m.db.prune(m.ctx, now.Add(-Retention), now.Add(-keepJobs))
		if err != nil && m.ctx.Err() == nil {
			m.log.Warn("ai scan: prune failed", "err", err)
		}
		for _, id := range ids {
			_ = os.Remove(m.picturePath(id))
		}
		m.mu.Lock()
		for id, j := range m.jobs {
			if j.state != StateRunning && !j.ended.IsZero() && j.ended.Before(now.Add(-keepJobs)) {
				delete(m.jobs, id)
				m.order = slices.DeleteFunc(m.order, func(s string) bool { return s == id })
			}
		}
		m.mu.Unlock()
		select {
		case <-m.ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}
