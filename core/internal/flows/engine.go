package flows

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxBlocks  = 16               // blocks at work at once, all runs together
	maxRuns    = 80               // more than this and new events are dropped
	runTimeout = 15 * time.Minute // besides what its blocks are set to take
	retryAfter = 3 * time.Second
	keepSeen   = 20    // runs whose pictures stay in memory
	maxValue   = 300   // characters of a value kept in Step.Data
	maxBody    = 16000 // of an answer or a call, to look into
	keepFaces  = 10 * time.Minute
	// faceBefore: a face told apart this long before a run still counts (the
	// face may be known a moment before the event arrives).
	faceBefore = 5 * time.Second
	// A block that needs the plate waits this long for one: for a vehicle
	// that came into view, and for anything else.
	plateWait, plateWaitOther = 15 * time.Second, 5 * time.Second
	// plateSettle is how long a first reading may still get better.
	plateSettle = 1500 * time.Millisecond
	keepPlates  = 2 * time.Minute
	// lookWait is how long a run by hand waits for the camera to see it.
	lookWait = 30 * time.Second
	// KeepRuns is how many runs of a flow are remembered.
	KeepRuns = 50
)

// Event starts runs.
type Event struct {
	Type  string // See, Behave, Plate, Device, Clock or Call
	Cam   Cam
	At    time.Time
	Class string   // See
	Zones []string // See, Behave: zone ids it was in
	Rule  string   // Behave
	Kind  string   // Device
	Plate string   // Plate
	Key   string   // Key identifies the tracked object on Cam, when known.
	Data  string   // Call: what the caller sent
	Body  []byte   // Call: all of it
	// Picture is the moment, when there is one; Object what was seen, cut out.
	Picture []byte
	Object  func() []byte

	node string // Clock and held See: only this block of flow
	flow string
	look bool // run by hand: wait until it is really seen
}

// PlateSeen is what is read so far of the plate of vehicle Key on a camera.
type PlateSeen struct {
	Cam  Cam
	Key  uint64
	At   time.Time
	Text string
	// Final: the vehicle has left, nothing better comes.
	Final bool

	first time.Time
}

// FaceSeen is what is known of a face on a camera: Person is an enrolled id
// (Result Known), else Result says why not (Stranger or Unsure).
type FaceSeen struct {
	Cam    Cam
	Key    string // Key identifies the tracked person on Cam, when known.
	At     time.Time
	Person string
	Name   string
	Result string
}

// Message is what an action sends.
type Message struct {
	Run     int64 // Run.ID
	Flow    Flow
	Cam     Cam
	Camera  string
	At      time.Time
	Text    string
	Picture []byte
	// Limited: ctx ends when the user's time for the block is up.
	Limited bool
}

// Deps do the work of the blocks.
type Deps interface {
	CameraName(ctx context.Context, c Cam) string
	Picture(ctx context.Context, c Cam) ([]byte, error)
	// Ask returns Yes, No or Unsure and the AI's reason.
	Ask(ctx context.Context, service, question string, jpg []byte) (answer, reason string, err error)
	// ReadsPlates reports whether the camera reads licence plates.
	ReadsPlates(ctx context.Context, c Cam) bool
	// Word stands in a text for a value nobody knows: Plate or Face.
	Word(ctx context.Context, what string) string
	Listed(ctx context.Context, plate, group string) (bool, error)
	Chat(ctx context.Context, provider, identity string, chats []string, m Message) error
	Notice(ctx context.Context, m Message, loud bool) error
	Hook(ctx context.Context, url string, m Message) error
	Mark(ctx context.Context, label string, m Message) error
	// API makes one request; an answer of any status is no error.
	API(ctx context.Context, q Request) (Reply, error)
	// Python runs the code of c in the sandbox and gives what it returned, as
	// JSON, and what it printed.
	Python(ctx context.Context, c Cfg, data map[string]any, jpg []byte) (out []byte, log string, err error)
	// Speak reads m.Text aloud on this computer or by calling
	// the address in c.
	Speak(ctx context.Context, c Cfg, m Message) error
}

// Step is one block of a run: the output taken, or what went wrong.
type Step struct {
	Node  string `json:"node"`
	Port  string `json:"port,omitempty"`
	Note  string `json:"note,omitempty"` // the AI's reason, who, which plate
	Error string `json:"error,omitempty"`
	Skip  bool   `json:"skip,omitempty"` // the block is switched off
	// From is the block before it. Data is what is known after this one:
	// camera, time, class, rule, person, plate, answer, reply and status of
	// another system, data another system called with, text for what it sent, and log for what its code printed. Picture: there is one, given by Engine.Picture for a while.
	From    string            `json:"from,omitempty"`
	Data    map[string]string `json:"data,omitempty"`
	Picture bool              `json:"picture,omitempty"`
	Ms      int64             `json:"ms"` // since the run began
}

// Run is one time a flow ran.
type Run struct {
	ID    int64     `json:"id"`
	Flow  string    `json:"flow"`
	At    time.Time `json:"at"`
	Cam   Cam       `json:"cam"`
	Steps []Step    `json:"steps"`
	Done  bool      `json:"done"`
	// Test: the user ran it by hand.
	Test bool `json:"test,omitempty"`
}

// Progress is a run under way: Node begins, Node ended as Step says, or
// (End) the run is over.
type Progress struct {
	Run  int64  `json:"run"`
	Flow string `json:"flow"`
	Cam  Cam    `json:"cam"`
	Test bool   `json:"test,omitempty"`
	Node string `json:"node,omitempty"`
	Step *Step  `json:"step,omitempty"`
	End  bool   `json:"end,omitempty"`
	Done bool   `json:"done,omitempty"` // with End: it was not stopped
}

// Options of an Engine.
type Options struct {
	Deps Deps
	// Paused stops new runs (AI is paused, or the app is away).
	Paused func() bool
	// OnRun is called with every finished run.
	OnRun func(Run)
	// OnProgress is called as blocks begin and end, from several goroutines.
	OnProgress func(Progress)
	Logger     *slog.Logger
	Now        func() time.Time
}

type runKey struct {
	flow string
	cam  Cam
}

type onceKey struct {
	runKey
	node string
}

// underWay is a run that can be stopped.
type underWay struct {
	stop context.CancelFunc
	flow string
	test bool
}

type runPictures struct {
	run int64
	of  map[string][]byte // by block
}

type seenKey struct {
	cam Cam
	key string
}

type appearance struct {
	ev    Event
	fired map[string]bool // flow/block already started by it
}

// Engine runs flows. Safe for concurrent use.
type Engine struct {
	o     Options
	ctx   context.Context
	stop  context.CancelFunc
	wg    sync.WaitGroup
	slots chan struct{}

	mu      sync.Mutex
	flows   []Flow
	last    map[runKey]time.Time // start of the last run
	active  map[runKey]int
	queued  map[runKey]*Event
	running int
	once    map[onceKey]time.Time
	shots   []runPictures // oldest first
	seen    map[seenKey]*appearance
	faces   []FaceSeen
	faceNew chan struct{} // closed and replaced when a face arrives
	plates  []PlateSeen
	clocks  map[string]time.Time
	nextID  int64
	stops   map[int64]underWay
}

// New makes an engine; Close it.
func New(o Options) *Engine {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Paused == nil {
		o.Paused = func() bool { return false }
	}
	e := &Engine{o: o, slots: make(chan struct{}, maxBlocks), once: map[onceKey]time.Time{}, last: map[runKey]time.Time{}, active: map[runKey]int{},
		queued: map[runKey]*Event{}, seen: map[seenKey]*appearance{}, faceNew: make(chan struct{}), clocks: map[string]time.Time{}, stops: map[int64]underWay{}}
	e.ctx, e.stop = context.WithCancel(context.Background())
	return e
}

// Start checks clocks and held appearances every second.
func (e *Engine) Start() {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-e.ctx.Done():
				return
			case <-t.C:
				e.Tick()
			}
		}
	}()
}

// Close stops every run and waits for them.
func (e *Engine) Close() { e.stop(); e.wg.Wait() }

// Set replaces the flows; those that are off or not ready do not run. Runs
// under way finish with the flow they began with, unless it is now off: a
// block may wait for an hour, and off means that nothing more is done.
func (e *Engine) Set(l []Flow) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.flows = nil
	for _, f := range l {
		if f.On && f.Ready() {
			e.flows = append(e.flows, f)
		}
	}
	on := func(id string) bool { return slices.ContainsFunc(e.flows, func(f Flow) bool { return f.ID == id }) }
	for k := range e.queued {
		if !on(k.flow) {
			delete(e.queued, k)
		}
	}
	for _, r := range e.stops {
		if !r.test && !on(r.flow) {
			r.stop()
		}
	}
	for k := range e.once {
		if !on(k.flow) {
			delete(e.once, k)
		}
	}
	for k := range e.last {
		if !on(k.flow) {
			delete(e.last, k)
		}
	}
	for k := range e.clocks {
		if id, _, _ := strings.Cut(k, "/"); !on(id) {
			delete(e.clocks, k)
		}
	}
}

// Observe takes an event that is over as soon as it is told: a behaviour, a
// plate, something the camera reports.
func (e *Engine) Observe(ev Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.observe(ev)
}

// Appear says something came into view; key tells it from the others on that
// camera until Gone.
func (e *Engine) Appear(key string, ev Event) {
	ev.Type, ev.Key = See, key
	e.mu.Lock()
	defer e.mu.Unlock()
	k := seenKey{ev.Cam, key}
	if e.seen[k] != nil {
		return
	}
	a := &appearance{ev: ev, fired: map[string]bool{}}
	e.seen[k] = a
	e.appeared(a)
}

// Better gives a better picture of what is in view.
func (e *Engine) Better(key string, ev Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if a := e.seen[seenKey{ev.Cam, key}]; a != nil && len(ev.Picture) > 0 {
		a.ev.Picture, a.ev.Object = ev.Picture, ev.Object
	}
}

// Gone says it left; an empty key clears the camera (its session ended).
func (e *Engine) Gone(c Cam, key string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if key != "" {
		delete(e.seen, seenKey{c, key})
		return
	}
	for k := range e.seen {
		if k.cam == c {
			delete(e.seen, k)
		}
	}
}

// Face says who was seen, for the Face blocks waiting for it.
func (e *Engine) Face(s FaceSeen) {
	e.mu.Lock()
	defer e.mu.Unlock()
	old := e.o.Now().Add(-keepFaces)
	e.faces = append(slices.DeleteFunc(e.faces, func(x FaceSeen) bool { return x.At.Before(old) }), s)
	close(e.faceNew)
	e.faceNew = make(chan struct{})
}

// Plate says what is read of a vehicle's plate, again and again while it is
// in view.
func (e *Engine) Plate(p PlateSeen) {
	if p.Text == "" {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.flows) == 0 && len(e.stops) == 0 {
		return
	}
	p.first = p.At
	old := e.o.Now().Add(-keepPlates)
	e.plates = slices.DeleteFunc(e.plates, func(x PlateSeen) bool {
		same := x.Cam == p.Cam && x.Key == p.Key
		if same {
			p.first = x.first
		}
		return same || x.At.Before(old)
	})
	e.plates = append(e.plates, p)
}

// waitPlate is the plate of the vehicle of ev, or one in view beside
// something else; "" when none is read in time.
func (e *Engine) waitPlate(ctx context.Context, ev Event) string {
	vehicle := ev.Type == See && vehicleClass(ev.Class)
	wait := plateWaitOther
	if vehicle {
		wait = plateWait
	}
	end := e.o.Now().Add(wait)
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		now := e.o.Now()
		late := !now.Before(end) || ctx.Err() != nil
		text := ""
		e.mu.Lock()
		for _, p := range e.plates {
			if p.Cam != ev.Cam || p.At.Before(ev.At.Add(-faceBefore)) {
				continue
			}
			// Read long before: a parked vehicle, not the one that came.
			came := !p.first.Before(ev.At.Add(-faceBefore))
			if came && (p.Final || late || now.Sub(p.first) >= plateSettle) {
				text = p.Text
				break
			}
			if late && !vehicle {
				text = p.Text
			}
		}
		e.mu.Unlock()
		if text != "" || late {
			return text
		}
		select {
		case <-t.C:
		case <-ctx.Done():
		}
	}
}

func vehicleClass(c string) bool {
	return oneOf(c, "vehicle", "bicycle", "car", "motorbike", "motorcycle", "bus", "truck")
}

// spelled is a plate as it should be read aloud: sign by sign, the part
// before the number first.
func spelled(plate string) string {
	var l []string
	for _, r := range plate {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			l = append(l, string(r))
		}
	}
	for i := 1; i < len(l); i++ {
		if unicode.IsLetter([]rune(l[i])[0]) && i+1 < len(l)-2 {
			// "51A 12345", "59X1 23456"
			if len(l)-i-1 > 5 {
				i++
			}
			l[i] += ","
			break
		}
	}
	return strings.Join(l, " ")
}

// Tick does what depends on time passing. Start calls it every second.
func (e *Engine) Tick() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, a := range e.seen {
		e.appeared(a)
	}
	now := e.o.Now()
	for i := range e.flows {
		f := &e.flows[i]
		s := f.start()
		for _, n := range f.next(s.ID, Out) {
			if n.Type != Clock || n.Off {
				continue
			}
			k := f.ID + "/" + n.ID
			if n.Cfg.At != "" {
				last, ok := e.clocks[k]
				e.clocks[k] = now
				if !ok || !n.Cfg.due(last, now) {
					continue
				}
			} else if last, ok := e.clocks[k]; !ok {
				e.clocks[k] = now // first after one interval, not at once
				continue
			} else if now.Sub(last) < time.Duration(n.Cfg.Every)*time.Second {
				continue
			}
			e.clocks[k] = now
			for _, c := range s.Cfg.Cams {
				e.observe(Event{Type: Clock, Cam: c, At: now, flow: f.ID, node: n.ID})
			}
		}
	}
}

// due reports whether the time of a Clock block came after last. A computer
// that slept through it does not make up for it.
func (c *Cfg) due(last, now time.Time) bool {
	now = now.Local()
	m, _ := minutes(c.At)
	t := time.Date(now.Year(), now.Month(), now.Day(), m/60, m%60, 0, 0, now.Location())
	return last.Before(t) && !now.Before(t) && now.Sub(t) < time.Minute && (len(c.Days) == 0 || slices.Contains(c.Days, int(now.Weekday())))
}

// appeared starts the See blocks a has now been in view long enough for.
func (e *Engine) appeared(a *appearance) {
	now := e.o.Now()
	for i := range e.flows {
		f := &e.flows[i]
		for _, n := range f.next(f.start().ID, Out) {
			k := f.ID + "/" + n.ID
			if n.Type != See || n.Off || a.fired[k] || !n.sees(a.ev) || now.Sub(a.ev.At) < time.Duration(n.Cfg.Hold)*time.Second {
				continue
			}
			a.fired[k] = true
			ev := a.ev
			ev.flow, ev.node = f.ID, n.ID
			e.observe(ev)
		}
	}
}

func (n *Node) sees(ev Event) bool {
	return n.Cfg.Class == ev.Class && (n.Cfg.Zone == "" || slices.Contains(ev.Zones, n.Cfg.Zone))
}

// starts reports whether ev is what block n waits for.
func (n *Node) starts(ev Event) bool {
	if n.Off || n.Type != ev.Type || ev.node != "" && ev.node != n.ID {
		return false
	}
	switch n.Type {
	case See:
		return n.sees(ev)
	case Behave:
		return n.Cfg.Rule == ev.Rule && (n.Cfg.Zone == "" || slices.Contains(ev.Zones, n.Cfg.Zone))
	case Device:
		return n.Cfg.Kind == ev.Kind
	}
	return true
}

// observe starts at most one run per flow: the first block that fits. It
// returns how many began or wait their turn.
func (e *Engine) observe(ev Event) (started int) {
	if e.ctx.Err() != nil || e.o.Paused() {
		return 0
	}
	now := e.o.Now()
	for i := range e.flows {
		f := &e.flows[i]
		s := f.start()
		if ev.flow != "" && ev.flow != f.ID || !slices.Contains(s.Cfg.Cams, ev.Cam) || !within(s.Cfg.From, s.Cfg.To, now) {
			continue
		}
		for _, n := range f.next(s.ID, Out) {
			if !n.starts(ev) {
				continue
			}
			k := runKey{f.ID, ev.Cam}
			if last, ok := e.last[k]; ok && now.Sub(last) < time.Duration(s.Cfg.Rest)*time.Second {
				break
			}
			if e.active[k] > 0 && s.Cfg.Busy != BusyBoth {
				if s.Cfg.Busy == BusyQueue {
					x := ev
					x.flow, x.node = f.ID, n.ID
					e.queued[k] = &x // the latest one waits
					started++
				}
				break
			}
			if e.launch(*f, n.ID, ev) {
				started++
			}
			break
		}
	}
	return started
}

func (e *Engine) launch(f Flow, node string, ev Event) bool {
	if e.running >= maxRuns {
		e.o.Logger.Warn("flows: too many runs, event dropped", "flow", f.ID)
		return false
	}
	k := runKey{f.ID, ev.Cam}
	e.last[k] = e.o.Now()
	e.active[k]++
	e.begin(f, node, ev, false, func() {
		if e.active[k]--; e.active[k] <= 0 {
			delete(e.active, k)
			if q := e.queued[k]; q != nil {
				delete(e.queued, k)
				e.observe(*q)
			}
		}
	})
	return true
}

// begin runs f from node. It needs e.mu, and calls after with e.mu held.
func (e *Engine) begin(f Flow, node string, ev Event, test bool, after func()) int64 {
	now := e.o.Now()
	e.running++
	e.nextID++
	r := &runner{e: e, f: f, ev: ev, began: now, visited: map[string]bool{}, shots: map[string][]byte{},
		run: Run{ID: now.UnixMilli()*1000 + e.nextID%1000, Flow: f.ID, At: now, Cam: ev.Cam, Steps: []Step{}, Test: test}}
	ctx, cancel := context.WithCancel(e.ctx)
	e.stops[r.run.ID] = underWay{cancel, f.ID, test}
	limit := f.timeout()
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer cancel()
		ctx, end := context.WithTimeout(ctx, limit)
		r.do(ctx, node)
		end()
		e.mu.Lock()
		e.shots = append(e.shots, runPictures{r.run.ID, r.shots})
		e.shots = e.shots[max(0, len(e.shots)-keepSeen):]
		e.mu.Unlock()
		if e.ctx.Err() == nil {
			if e.o.OnRun != nil {
				e.o.OnRun(r.run)
			}
			r.tell(Progress{End: true, Done: r.run.Done})
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		e.running--
		delete(e.stops, r.run.ID)
		after()
	}()
	return r.run.ID
}

// timeout is how long a run may take, with all its blocks one after another.
func (f *Flow) timeout() time.Duration {
	secs := 0.0
	for i := range f.Nodes {
		switch n := &f.Nodes[i]; {
		case n.Off:
		case n.Type == Wait:
			secs += float64(n.Cfg.Secs)
		case n.Type == Face:
			secs += float64(n.Cfg.Wait)
		case n.Calls():
			secs += float64(n.Cfg.Limit) + float64(n.Cfg.Retry)*(max(float64(n.Cfg.Limit), 60)+retryAfter.Seconds())
		}
	}
	const most = 50 * 365 * 86400
	return runTimeout + time.Duration(min(secs, most))*time.Second
}

// ErrBusy: too many runs at once.
var ErrBusy = errors.New("too many scenarios are running")

// errNotSeen is translated in the UI (ai-message-keys.ts).
var errNotSeen = errors.New("The camera did not see this within 30 seconds, so the scenario stopped here.")

// Test runs f now from its block node on c, whether f is on or not. What its
// blocks do is real. With look, a See block is not taken for granted: the
// camera has to see it, however short, or the run ends there. Any other event
// counts as having just happened.
func (e *Engine) Test(f Flow, node string, c Cam, plate string, look bool, body []byte) (int64, error) {
	n := f.node(node)
	if n == nil || n.Off || !f.first(node) || !slices.Contains(f.start().Cfg.Cams, c) {
		return 0, bad("test")
	}
	data := ""
	if n.Type == Call {
		data = picked(body, n.Cfg.Pick)
	} else {
		body = nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running >= maxRuns || e.ctx.Err() != nil {
		return 0, ErrBusy
	}
	return e.begin(f, node, Event{Type: n.Type, Cam: c, At: e.o.Now(), Class: n.Cfg.Class, Rule: n.Cfg.Rule, Kind: n.Cfg.Kind, Plate: plate, Data: data, Body: body, look: look && n.Type == See}, true, func() {}), nil
}

// Stop ends a run under way; what it already did stays done.
func (e *Engine) Stop(id int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if r, ok := e.stops[id]; ok {
		r.stop()
	}
}

// Picture is the one block node of a run went on with, while it is kept.
func (e *Engine) Picture(run int64, node string) []byte {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.shots {
		if s.run == run {
			return s.of[node]
		}
	}
	return nil
}

// ---- one run ----

type runner struct {
	e     *Engine
	f     Flow
	ev    Event
	began time.Time

	mu      sync.Mutex
	visited map[string]bool
	run     Run
	shots   map[string][]byte
	wg      sync.WaitGroup
	camera  string

	plateOnce sync.Once
	plateText string
}

// plate of the event, waiting for the camera to read it when needed.
func (r *runner) plate(ctx context.Context) string {
	r.plateOnce.Do(func() {
		r.plateText = r.ev.Plate
		if r.plateText == "" && r.ev.Type != Clock && r.ev.Type != Call && r.e.o.Deps.ReadsPlates(ctx, r.ev.Cam) {
			r.plateText = r.e.waitPlate(ctx, r.ev)
		}
	})
	return r.plateText
}

// state is what the blocks before found out. Each branch has its own copy.
type state struct {
	picture        []byte
	answer, person string
	plate          string
	text           string // what the block sent
	reply, status  string // of the last system called
	body           string // all it answered
	data           string // of the system that called
	log            string // what the code of the block printed
}

func (r *runner) do(ctx context.Context, first string) {
	r.wg.Add(1)
	r.camera = r.e.o.Deps.CameraName(ctx, r.ev.Cam)
	r.walk(ctx, r.f.node(first), "", state{plate: r.ev.Plate, data: r.ev.Data}, true)
	r.wg.Wait()
	r.run.Done = ctx.Err() == nil
}

func (r *runner) tell(p Progress) {
	if r.e.o.OnProgress != nil {
		p.Run, p.Flow, p.Cam, p.Test = r.run.ID, r.run.Flow, r.run.Cam, r.run.Test
		r.e.o.OnProgress(p)
	}
}

// walk runs n and what follows. A block two branches lead to runs once, for
// the first to arrive.
func (r *runner) walk(ctx context.Context, n *Node, from string, st state, first bool) {
	defer r.wg.Done()
	r.mu.Lock()
	been := r.visited[n.ID]
	r.visited[n.ID] = true
	r.mu.Unlock()
	if been || ctx.Err() != nil {
		return
	}
	r.tell(Progress{Node: n.ID})
	st.text, st.log = "", ""
	step := Step{Node: n.ID, Port: Yes, From: from}
	if first {
		step.Note = r.ev.Plate
		if r.ev.look && !r.look(ctx, n) {
			step.Port = ""
			if ctx.Err() == nil {
				step.Error = errNotSeen.Error()
			}
		}
	} else if n.Off {
		step.Port, step.Skip = r.f.main(n), true
	} else {
		var err error
		step.Port, step.Note, err = r.try(ctx, n, &st)
		if err != nil {
			step.Error = err.Error()
			r.e.o.Logger.Warn("flows: a block failed", "flow", r.f.ID, "block", n.Type, "err", err)
		}
	}
	step.Ms = r.e.o.Now().Sub(r.began).Milliseconds()
	step.Data = r.data(&st)
	if body := map[string]string{API: st.body, Python: st.body, Call: string(r.ev.Body)}[n.Type]; body != "" && !step.Skip {
		step.Data["body"] = cut(body, maxBody)
	}
	shot := st.picture
	if len(shot) == 0 {
		shot = r.ev.Picture
	}
	step.Picture = len(shot) > 0
	r.mu.Lock()
	r.shots[n.ID] = shot
	r.run.Steps = append(r.run.Steps, step)
	r.mu.Unlock()
	r.tell(Progress{Node: n.ID, Step: &step})
	for _, m := range r.f.next(n.ID, step.Port) {
		r.wg.Add(1)
		go r.walk(ctx, m, n.ID, st, false)
	}
}

func cut(s string, n int) string {
	if u := []rune(strings.ToValidUTF8(s, "")); len(u) > n {
		return string(u[:n]) + "…"
	}
	return s
}

// data is what the run knows, for the user to look into.
func (r *runner) data(st *state) map[string]string {
	out := map[string]string{}
	for k, v := range map[string]string{"camera": r.camera, "time": r.ev.At.Local().Format("15:04:05"), "class": r.ev.Class, "rule": r.ev.Rule,
		"person": st.person, "plate": st.plate, "answer": st.answer, "reply": st.reply, "status": st.status, "data": st.data, "text": st.text, "log": st.log} {
		if v = cut(v, maxValue); v != "" {
			out[k] = v
		}
	}
	return out
}

// pause waits, or reports that the run was stopped.
func pause(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// ErrSlow is translated in the UI (ai-message-keys.ts).
var ErrSlow = errors.New("No answer within the time set on this block.")

// try does a block within its time limit, again when it failed and is set to.
func (r *runner) try(ctx context.Context, n *Node, st *state) (port, note string, err error) {
	if n.Type == Wait {
		pause(ctx, time.Duration(n.Cfg.Secs)*time.Second)
		return Out, "", nil
	}
	tries, limit := 1, time.Duration(0)
	if n.Calls() {
		tries, limit = 1+n.Cfg.Retry, time.Duration(n.Cfg.Limit)*time.Second
	}
	if n.UsesPlate() {
		// Waiting for the camera is not the called system being slow.
		st.plate = r.plate(ctx)
	}
	for i := range tries {
		if i > 0 && !pause(ctx, retryAfter) {
			break
		}
		if port, note, err = r.once(ctx, n, st, limit); err == nil {
			break
		}
	}
	return port, note, err
}

// once does a block one time, when fewer than maxBlocks are at work.
func (r *runner) once(ctx context.Context, n *Node, st *state, limit time.Duration) (port, note string, err error) {
	select {
	case r.e.slots <- struct{}{}:
		defer func() { <-r.e.slots }()
	case <-ctx.Done():
		return "", "", ctx.Err()
	}
	bctx := ctx
	if limit > 0 {
		var end context.CancelFunc
		bctx, end = context.WithTimeout(ctx, limit)
		defer end()
	}
	port, note, err = r.block(bctx, n, st)
	if err != nil && ctx.Err() == nil && bctx.Err() != nil {
		err = ErrSlow
	}
	return port, note, err
}

// again reports whether a Once block lets this run pass, and remembers it. A
// run by hand always passes and is not remembered.
func (r *runner) again(n *Node) bool {
	if r.run.Test {
		return true
	}
	e, k := r.e, onceKey{runKey{r.f.ID, r.ev.Cam}, n.ID}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.o.Now()
	if last, ok := e.once[k]; ok && now.Sub(last) < time.Duration(n.Cfg.Gap)*time.Second {
		return false
	}
	e.once[k] = now
	return true
}

// look waits for the camera to see what n is about, which is then the event
// of the run. Nothing else of the run is under way yet.
func (r *runner) look(ctx context.Context, n *Node) bool {
	end := r.e.o.Now().Add(lookWait)
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		if ev, ok := r.e.inView(r.ev.Cam, n, 0); ok {
			r.ev = ev
			return true
		}
		if !r.e.o.Now().Before(end) {
			return false
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return false
		}
	}
}

// block does one block and says which output to take. An action that fails
// does not stop what comes after it: an alert must not be lost because
// another one could not be sent.
func (r *runner) block(ctx context.Context, n *Node, st *state) (port, note string, err error) {
	d, c := r.e.o.Deps, n.Cfg
	yn := func(b bool) string {
		if b {
			return Yes
		}
		return No
	}
	switch n.Type {
	case See:
		_, ok := r.e.inView(r.ev.Cam, n, time.Duration(n.Cfg.Hold)*time.Second)
		return yn(ok), "", nil
	case Once:
		return yn(r.again(n)), "", nil
	case Cond:
		k := c.Left
		if c.Pick != "" && oneOf(k, "reply", "data") {
			k += "." + c.Pick
		}
		v := valueOf(r.values(st), k)
		return yn(n.Cfg.holds(v)), cut(v, maxValue), nil
	case API:
		return r.api(ctx, n, st)
	case Python:
		return r.python(ctx, n, st)
	case Hours:
		return yn(within(c.From, c.To, r.e.o.Now())), "", nil
	case List:
		p := r.plate(ctx)
		if p == "" {
			return No, "", nil
		}
		ok, err := d.Listed(ctx, p, c.Group)
		return yn(ok), p, err
	case Face:
		s := r.e.waitFace(ctx, r.ev, c)
		if s.Result == Known {
			st.person = s.Name
		}
		return s.Result, s.Name, nil
	case Ask:
		jpg, err := r.picture(ctx, st)
		if err != nil {
			return c.Fail, "", err
		}
		a, why, err := d.Ask(ctx, c.Service, c.Question, jpg)
		if err != nil {
			return c.Fail, "", err
		}
		if !oneOf(a, Yes, No) {
			a = Unsure
		}
		st.answer = why
		return a, why, nil
	case Snap:
		if c.Cam == nil && c.Object && r.ev.Object != nil {
			if b := r.ev.Object(); len(b) > 0 {
				st.picture = b
				return Out, "", nil
			}
		}
		cam := r.ev.Cam
		if c.Cam != nil {
			cam = *c.Cam
		}
		b, err := d.Picture(ctx, cam)
		if err == nil {
			st.picture = b
		}
		return Out, "", err
	case Zalo, Tele, ZaloChat, Notice, Hook, Mark, Speak:
		note := ""
		if n.UsesPlate() {
			note = r.plate(ctx)
		}
		return Out, note, r.act(ctx, n, st, note)
	}
	return "", "", nil // End
}

func (r *runner) act(ctx context.Context, n *Node, st *state, plate string) error {
	d, c := r.e.o.Deps, n.Cfg
	m := Message{Flow: r.f, Run: r.run.ID, Cam: r.ev.Cam, Camera: r.camera, At: r.ev.At}
	person := st.person
	if n.Type == Speak {
		plate = spelled(plate)
	}
	if plate == "" && n.UsesPlate() {
		plate = d.Word(ctx, Plate)
	}
	if person == "" && strings.Contains(c.Text, "{person}") {
		person = d.Word(ctx, Face)
	}
	vals := r.values(st)
	vals["person"], vals["plate"] = person, plate
	m.Text = strings.TrimSpace(fill(c.Text, vals, plain))
	st.text = m.Text
	if n.Type == Mark {
		st.text = c.Label
	}
	if c.Picture || oneOf(n.Type, Hook, Mark) {
		// Without a picture the message still goes.
		m.Picture, _ = r.picture(ctx, st)
	}
	switch n.Type {
	case Notice:
		return d.Notice(ctx, m, c.Loud)
	case Speak:
		return d.Speak(ctx, c, m)
	case Hook:
		return d.Hook(ctx, c.URL, m)
	case Mark:
		return d.Mark(ctx, c.Label, m)
	}
	return d.Chat(ctx, n.Type, c.Identity, c.Chats, m)
}

// picture is the last one taken, else the event's, else one taken now.
func (r *runner) picture(ctx context.Context, st *state) ([]byte, error) {
	if len(st.picture) == 0 {
		st.picture = r.ev.Picture
	}
	if len(st.picture) == 0 {
		b, err := r.e.o.Deps.Picture(ctx, r.ev.Cam)
		if err != nil {
			return nil, err
		}
		st.picture = b
	}
	return st.picture, nil
}

// inView is something n is about, in view on c for at least hold.
func (e *Engine) inView(c Cam, n *Node, hold time.Duration) (Event, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.o.Now()
	for k, a := range e.seen {
		if k.cam == c && n.sees(a.ev) && now.Sub(a.ev.At) >= hold {
			return a.ev, true
		}
	}
	return Event{}, false
}

// [VERIFIED-GOLDEN] Smart Family vs Stranger Centroid & Anti-Tailgating
// waitFace resolves the face for ev on its camera. It matches TrackID (Key)
// to prevent tailgating bypass from an earlier family member, and enforces
// Stranger-wins whenever a concurrent stranger is present on the same camera.
// If another person track remains unresolved after the co-presence grace window,
// it downgrades a Known verdict to Unsure so a masked companion is not hidden.
func (e *Engine) waitFace(ctx context.Context, ev Event, c Cfg) FaceSeen {
	wait := time.Duration(c.Wait) * time.Second
	t := time.NewTimer(wait)
	defer t.Stop()
	var graceTimer *time.Timer
	defer func() {
		if graceTimer != nil {
			graceTimer.Stop()
		}
	}()
	graceDone := false
	for {
		e.mu.Lock()
		more := e.faceNew
		var stranger, own *FaceSeen
		for _, s := range e.faces {
			if s.Cam != ev.Cam || s.At.Before(ev.At.Add(-faceBefore)) || s.Result == Unsure {
				continue
			}
			v := s
			if v.Result == Known && len(c.People) > 0 && !slices.Contains(c.People, v.Person) {
				v.Result = Stranger
			}
			sameTrack := ev.Key == "" || v.Key == "" || v.Key == ev.Key
			coStranger := v.Result == Stranger && (sameTrack || !v.At.Before(ev.At) || (v.Key != "" && e.seen[seenKey{ev.Cam, v.Key}] != nil))
			if coStranger {
				stranger = &v
				break
			}
			if sameTrack && own == nil {
				own = &v
			}
		}
		otherPending := false
		if stranger == nil && own != nil {
			for k, a := range e.seen {
				if k.cam != ev.Cam || k.key == ev.Key || a.ev.Class != "person" || a.ev.At.Before(ev.At.Add(-faceBefore)) {
					continue
				}
				resolved := slices.ContainsFunc(e.faces, func(s FaceSeen) bool {
					return s.Cam == ev.Cam && s.Key == k.key && s.Result != Unsure && !s.At.Before(ev.At.Add(-faceBefore))
				})
				if !resolved {
					otherPending = true
					break
				}
			}
		}
		e.mu.Unlock()
		if stranger != nil {
			return *stranger
		}
		if own != nil && !otherPending {
			return *own
		}
		if own != nil && otherPending && graceDone {
			return FaceSeen{Result: Unsure}
		}
		var graceCh <-chan time.Time
		if own != nil && otherPending && !graceDone {
			if graceTimer == nil {
				graceTimer = time.NewTimer(min(wait, 3*time.Second))
			}
			graceCh = graceTimer.C
		}
		select {
		case <-more:
		case <-graceCh:
			graceDone = true
		case <-t.C:
			return FaceSeen{Result: Unsure}
		case <-ctx.Done():
			return FaceSeen{Result: Unsure}
		}
	}
}

// Try gives the way a run would take, doing nothing: from the block event
// (empty: the first), taking at each branching block the output in answers
// (missing: its first).
func Try(f Flow, event string, answers map[string]string) []Step {
	level := slices.DeleteFunc(f.next(f.start().ID, Out), func(n *Node) bool { return n.Off })
	if i := slices.IndexFunc(level, func(n *Node) bool { return n.ID == event }); i >= 0 {
		level = level[i:]
	}
	level = level[:min(len(level), 1)]
	seen, out := map[string]bool{}, []Step{}
	for len(level) > 0 {
		var next []*Node
		for _, n := range level {
			if seen[n.ID] {
				continue
			}
			seen[n.ID] = true
			s := Step{Node: n.ID, Ms: int64(len(out))}
			if ports := f.ports(n); len(ports) > 0 {
				s.Port = ports[0]
				if n.Off {
					s.Port, s.Skip = f.main(n), true
				} else if a := answers[n.ID]; slices.Contains(ports, a) {
					s.Port = a
				}
			}
			out = append(out, s)
			next = append(next, f.next(n.ID, s.Port)...)
		}
		level = next
	}
	return out
}

func (c Cam) String() string { return c.Device + ":" + strconv.Itoa(c.Channel) }
