package flows

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type fake struct {
	mu     sync.Mutex
	did    []string
	answer string
	askErr error
	status int
	reply  string
	hold   time.Duration // an action takes this long
}

func (f *fake) log(s string) { f.mu.Lock(); f.did = append(f.did, s); f.mu.Unlock() }
func (f *fake) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.did)
}
func (f *fake) CameraName(context.Context, Cam) string { return "Gate" }
func (f *fake) Picture(context.Context, Cam) ([]byte, error) {
	f.log("picture")
	return []byte("now"), nil
}
func (f *fake) Ask(_ context.Context, _, _ string, jpg []byte) (string, string, error) {
	return f.answer, "because", f.askErr
}
func (f *fake) ReadsPlates(context.Context, Cam) bool   { return true }
func (f *fake) Word(_ context.Context, w string) string { return "no " + w }
func (f *fake) Listed(_ context.Context, plate, _ string) (bool, error) {
	return plate == "51A12345", nil
}
func (f *fake) Chat(_ context.Context, p, _ string, _ []string, m Message) error {
	time.Sleep(f.hold)
	f.log(p + ":" + m.Text + ":" + string(m.Picture))
	return errors.New("offline")
}
func (f *fake) Notice(_ context.Context, m Message, _ bool) error {
	f.log("notice:" + m.Text)
	return nil
}
func (f *fake) Hook(context.Context, string, Message) error { f.log("hook"); return nil }
func (f *fake) API(_ context.Context, q Request) (Reply, error) {
	f.log(q.Method + " " + q.URL + " " + q.Header.Get("X-Key") + " " + string(q.Body))
	return Reply{Status: f.status, Body: []byte(f.reply)}, nil
}
func (f *fake) Python(_ context.Context, c Cfg, data map[string]any, jpg []byte) ([]byte, string, error) {
	in, _ := json.Marshal(data)
	f.log("python " + string(in) + " " + string(jpg))
	if f.reply == "" {
		return nil, "log", errors.New("Python, line 2: KeyError")
	}
	return []byte(f.reply), "log", nil
}
func (f *fake) Mark(_ context.Context, l string, _ Message) error { f.log("mark:" + l); return nil }
func (f *fake) Speak(_ context.Context, c Cfg, m Message) error {
	f.log("speak:" + c.Where + ":" + m.Text)
	return nil
}

var cam = Cam{"d1", 1}

func n(id, typ string, c Cfg) Node { return Node{ID: id, Type: typ, Cfg: c} }

// wires reads "from.port>to" words.
func wires(s string) (out []Edge) {
	for i, w := range strings.Fields(s) {
		a, to, _ := strings.Cut(w, ">")
		from, port, _ := strings.Cut(a, ".")
		out = append(out, Edge{ID: "e" + string(rune('a'+i)), From: from, Port: port, To: to})
	}
	return
}

func flow(t *testing.T, start Cfg, w string, nodes ...Node) Flow {
	t.Helper()
	if start.Cams == nil {
		start.Cams = []Cam{cam}
	}
	f := Flow{ID: "f1", Name: "Test", On: true, Nodes: append([]Node{n("s", Start, start)}, nodes...), Edges: wires(w)}
	if err := f.Normalize(); err != nil {
		t.Fatal(err)
	}
	return f
}

func person(at time.Time) Event {
	return Event{Cam: cam, At: at, Class: "person", Zones: []string{"z1"}, Picture: []byte("seen")}
}

func run(t *testing.T, f Flow, d *fake, body func(e *Engine, runs func() []Run)) {
	t.Helper()
	if p := f.Problems(); !f.Ready() {
		t.Fatalf("not ready: %+v", p)
	}
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var got []Run
		e := New(Options{Deps: d, OnRun: func(r Run) { mu.Lock(); got = append(got, r); mu.Unlock() }})
		e.Set([]Flow{f})
		e.Start()
		body(e, func() []Run { synctest.Wait(); mu.Lock(); defer mu.Unlock(); return slices.Clone(got) })
		e.Close()
	})
}

func TestBranchesAndText(t *testing.T) {
	f := flow(t, Cfg{}, "s.out>p p.yes>a a.yes>z z.out>k a.no>e a.unsure>m",
		n("p", See, Cfg{Class: "person"}), n("a", Ask, Cfg{Service: "x", Question: "?"}),
		n("z", Zalo, Cfg{Text: "{camera}: {answer}", Picture: true}), n("k", Speak, Cfg{Text: "Hi"}),
		n("e", End, Cfg{}), n("m", Mark, Cfg{Label: "look"}))
	for _, c := range []struct {
		answer string
		err    error
		want   string
	}{
		// The chat fails, and what follows it still happens.
		{Yes, nil, "zalo:Gate: because:seen speak:computer:Hi"},
		{No, nil, ""},
		{"", errors.New("down"), "mark:look"},
		{"what", nil, "mark:look"},
	} {
		d := &fake{answer: c.answer, askErr: c.err}
		run(t, f, d, func(e *Engine, runs func() []Run) {
			e.Appear("1", person(time.Now()))
			e.Appear("1", person(time.Now())) // the same one again
			r := runs()
			if got := strings.Join(d.list(), " "); got != c.want || len(r) != 1 || !r[0].Done {
				t.Errorf("%q: did %q, runs %+v", c.answer, got, r)
			}
			if c.answer == Yes && r[0].Steps[2].Error != "offline" {
				t.Errorf("steps %+v", r[0].Steps)
			}
		})
	}
}

func TestParallelBranchesJoinOnce(t *testing.T) {
	d := &fake{}
	run(t, flow(t, Cfg{}, "s.out>p p.yes>a p.yes>b a.out>c b.out>c", n("p", See, Cfg{Class: "person"}),
		n("a", Mark, Cfg{Label: "a"}), n("b", Mark, Cfg{Label: "b"}), n("c", Mark, Cfg{Label: "c"})), d,
		func(e *Engine, runs func() []Run) {
			e.Appear("1", person(time.Now()))
			runs()
			got := d.list()
			slices.Sort(got)
			if strings.Join(got, " ") != "mark:a mark:b mark:c" {
				t.Error(got)
			}
		})
}

func TestHoldRestAndZone(t *testing.T) {
	d := &fake{}
	run(t, flow(t, Cfg{Rest: 60}, "s.out>p p.yes>m", n("p", See, Cfg{Class: "person", Hold: 10, Zone: "z1"}), n("m", Mark, Cfg{Label: "x"})), d,
		func(e *Engine, runs func() []Run) {
			e.Appear("1", person(time.Now()))
			time.Sleep(5 * time.Second)
			e.Gone(cam, "1") // left too soon
			time.Sleep(20 * time.Second)
			other := person(time.Now())
			other.Zones = nil
			e.Appear("2", other)
			time.Sleep(20 * time.Second)
			if l := len(runs()); l != 0 {
				t.Fatalf("%d runs", l)
			}
			e.Appear("3", person(time.Now()))
			time.Sleep(30 * time.Second)
			e.Appear("4", person(time.Now())) // while resting
			time.Sleep(15 * time.Second)
			if l := len(runs()); l != 1 {
				t.Fatalf("%d runs", l)
			}
			time.Sleep(time.Minute)
			e.Appear("5", person(time.Now()))
			time.Sleep(15 * time.Second)
			if l := len(runs()); l != 2 {
				t.Fatalf("%d runs", l)
			}
		})
}

func TestBusy(t *testing.T) {
	for busy, want := range map[string]int{BusySkip: 1, BusyQueue: 2, BusyBoth: 4} {
		d := &fake{hold: 10 * time.Second}
		run(t, flow(t, Cfg{Busy: busy}, "s.out>p p.yes>m", n("p", Plate, Cfg{}), n("m", Zalo, Cfg{Text: "{plate}"})), d,
			func(e *Engine, runs func() []Run) {
				for _, p := range []string{"A", "B", "C", "D"} {
					e.Observe(Event{Type: Plate, Cam: cam, At: time.Now(), Plate: p})
				}
				time.Sleep(time.Minute)
				if l := len(runs()); l != want {
					t.Errorf("%s: %d runs, want %d", busy, l, want)
				}
				if busy == BusyQueue && !strings.HasPrefix(d.list()[1], "zalo:D") {
					t.Errorf("queued %v", d.list())
				}
			})
	}
}

func TestFace(t *testing.T) {
	for _, c := range []struct {
		seen *FaceSeen
		who  []string
		want string
	}{
		{&FaceSeen{Person: "p1", Name: "An", Result: Known}, nil, "mark:known"},
		{&FaceSeen{Person: "p1", Name: "An", Result: Known}, []string{"p2"}, "mark:stranger"},
		{&FaceSeen{Result: Stranger}, nil, "mark:stranger"},
		{&FaceSeen{Result: Unsure}, nil, "mark:unsure"},
		{nil, nil, "mark:unsure"},
	} {
		d := &fake{}
		run(t, flow(t, Cfg{}, "s.out>p p.yes>f f.known>a f.stranger>b f.unsure>c", n("p", See, Cfg{Class: "person"}), n("f", Face, Cfg{People: c.who}),
			n("a", Mark, Cfg{Label: "known"}), n("b", Mark, Cfg{Label: "stranger"}), n("c", Mark, Cfg{Label: "unsure"})), d,
			func(e *Engine, runs func() []Run) {
				e.Appear("1", person(time.Now()))
				time.Sleep(3 * time.Second)
				if c.seen != nil {
					c.seen.Cam, c.seen.At = cam, time.Now()
					e.Face(*c.seen)
				}
				time.Sleep(20 * time.Second)
				if runs(); strings.Join(d.list(), " ") != c.want {
					t.Errorf("%+v: %v", c, d.list())
				}
			})
	}
}

func TestFaceTailgatingAndCoPresence(t *testing.T) {
	// 1. Tailgating: family track "1" leaves, stranger track "2" enters 2s later
	// (within faceBefore = 5s). Track "2" must not inherit track "1"'s Known verdict.
	d := &fake{}
	run(t, flow(t, Cfg{Rest: 0, Busy: BusyBoth}, "s.out>p p.yes>f f.known>a f.stranger>b f.unsure>c",
		n("p", See, Cfg{Class: "person"}), n("f", Face, Cfg{Wait: 5}),
		n("a", Mark, Cfg{Label: "known"}), n("b", Mark, Cfg{Label: "stranger"}), n("c", Mark, Cfg{Label: "unsure"})), d,
		func(e *Engine, runs func() []Run) {
			e.Appear("1", person(time.Now()))
			time.Sleep(time.Second)
			e.Face(FaceSeen{Cam: cam, Key: "1", At: time.Now(), Person: "p1", Name: "An", Result: Known})
			e.Gone(cam, "1")
			time.Sleep(2 * time.Second)
			e.Appear("2", person(time.Now()))
			time.Sleep(10 * time.Second)
			runs()
			got := d.list()
			if len(got) != 2 || got[0] != "mark:known" || got[1] != "mark:unsure" {
				t.Fatalf("tailgating bypass: want [mark:known mark:unsure], got %v", got)
			}
		})

	// 2. Co-presence (Stranger-wins): track "1" (family) and track "2" (stranger)
	// are in view together; Rest/BusySkip starts only one run on track "1".
	// Even though track "1" resolves Known first, waitFace waits during the grace
	// window and switches to Stranger when track "2" resolves Stranger.
	d = &fake{}
	run(t, flow(t, Cfg{Rest: 60, Busy: BusySkip}, "s.out>p p.yes>f f.known>a f.stranger>b f.unsure>c",
		n("p", See, Cfg{Class: "person"}), n("f", Face, Cfg{Wait: 6}),
		n("a", Mark, Cfg{Label: "known"}), n("b", Mark, Cfg{Label: "stranger"}), n("c", Mark, Cfg{Label: "unsure"})), d,
		func(e *Engine, runs func() []Run) {
			now := time.Now()
			e.Appear("1", person(now))
			e.Appear("2", person(now))
			time.Sleep(500 * time.Millisecond)
			e.Face(FaceSeen{Cam: cam, Key: "1", At: time.Now(), Person: "p1", Name: "An", Result: Known})
			time.Sleep(time.Second)
			e.Face(FaceSeen{Cam: cam, Key: "2", At: time.Now(), Result: Stranger})
			time.Sleep(5 * time.Second)
			runs()
			if got := strings.Join(d.list(), " "); got != "mark:stranger" {
				t.Fatalf("co-presence stranger-wins failed: got %q", got)
			}
		})

	// 3. Co-presence with masked companion: track "1" (family Known) and track "2"
	// (no face ever resolved). After grace expires, must downgrade to Unsure.
	d = &fake{}
	run(t, flow(t, Cfg{Rest: 60, Busy: BusySkip}, "s.out>p p.yes>f f.known>a f.stranger>b f.unsure>c",
		n("p", See, Cfg{Class: "person"}), n("f", Face, Cfg{Wait: 6}),
		n("a", Mark, Cfg{Label: "known"}), n("b", Mark, Cfg{Label: "stranger"}), n("c", Mark, Cfg{Label: "unsure"})), d,
		func(e *Engine, runs func() []Run) {
			now := time.Now()
			e.Appear("1", person(now))
			e.Appear("2", person(now))
			time.Sleep(time.Second)
			e.Face(FaceSeen{Cam: cam, Key: "1", At: time.Now(), Person: "p1", Name: "An", Result: Known})
			time.Sleep(6 * time.Second)
			runs()
			if got := strings.Join(d.list(), " "); got != "mark:unsure" {
				t.Fatalf("masked companion must downgrade Known to Unsure: got %q", got)
			}
		})
}

func TestClockHoursAndInView(t *testing.T) {
	d := &fake{}
	run(t, flow(t, Cfg{}, "s.out>c c.yes>p p.yes>m p.no>q", n("c", Clock, Cfg{Every: 60}), n("p", See, Cfg{Class: "person"}),
		n("m", Mark, Cfg{Label: "there"}), n("q", Mark, Cfg{Label: "empty"})), d,
		func(e *Engine, runs func() []Run) {
			time.Sleep(62 * time.Second)
			e.Appear("1", person(time.Now()))
			time.Sleep(60 * time.Second)
			e.Gone(cam, "")
			time.Sleep(60 * time.Second)
			if runs(); strings.Join(d.list(), " ") != "picture mark:empty picture mark:there picture mark:empty" {
				t.Error(d.list())
			}
		})
	at := func(s string) time.Time { x, _ := time.Parse("15:04", s); return x }
	for _, c := range []struct {
		from, to, t string
		want        bool
	}{{"22:00", "06:00", "23:30", true}, {"22:00", "06:00", "05:59", true}, {"22:00", "06:00", "06:00", false},
		{"08:00", "17:00", "12:00", true}, {"08:00", "17:00", "07:59", false}, {"", "", "03:00", true}} {
		if got := within(c.from, c.to, at(c.t)); got != c.want {
			t.Errorf("%+v = %v", c, got)
		}
	}
}

func TestSetStopsAndPaused(t *testing.T) {
	d := &fake{}
	f := flow(t, Cfg{}, "s.out>p p.yes>m", n("p", Plate, Cfg{}), n("m", Mark, Cfg{Label: "x"}))
	run(t, f, d, func(e *Engine, runs func() []Run) {
		e.Observe(Event{Type: Plate, Cam: Cam{"d2", 1}, At: time.Now()})
		f.On = false
		e.Set([]Flow{f})
		e.Observe(Event{Type: Plate, Cam: cam, At: time.Now()})
		if len(runs()) != 0 {
			t.Error("ran")
		}
	})
}

func TestProblemsAndInvalid(t *testing.T) {
	codes := func(f Flow) (out []string) {
		for _, p := range f.Problems() {
			out = append(out, p.Node+":"+p.Code)
		}
		return
	}
	f := Flow{ID: "f", Name: "x", Nodes: []Node{n("s", Start, Cfg{}), n("m", Mark, Cfg{}), n("p", Plate, Cfg{}), n("l", List, Cfg{})}, Edges: wires("s.out>m m.out>p")}
	if err := f.Normalize(); err != nil {
		t.Fatal(err)
	}
	want := "s:no_camera m:not_an_event m:empty p:event_inside p:open_branch l:unreachable"
	if got := strings.Join(codes(f), " "); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	two := flow(t, Cfg{Cams: []Cam{cam, {"d1", 2}}}, "s.out>p p.yes>m", n("p", See, Cfg{Class: "person", Zone: "z1"}), n("m", Speak, Cfg{Text: "x", Where: OnRemote}))
	if got := strings.Join(codes(two), " "); got != "p:zone_many_cameras m:empty m:open_branch" {
		t.Error(got)
	}
	for name, f := range map[string]Flow{
		"loop":      {Nodes: []Node{n("s", Start, Cfg{}), n("a", Mark, Cfg{}), n("b", Mark, Cfg{})}, Edges: wires("s.out>a a.out>b b.out>a")},
		"port":      {Nodes: []Node{n("s", Start, Cfg{}), n("a", Mark, Cfg{})}, Edges: wires("s.yes>a")},
		"missing":   {Nodes: []Node{n("s", Start, Cfg{})}, Edges: wires("s.out>a")},
		"two start": {Nodes: []Node{n("s", Start, Cfg{}), n("t", Start, Cfg{})}},
		"type":      {Nodes: []Node{n("s", Start, Cfg{}), n("a", "rm", Cfg{})}},
	} {
		f.ID, f.Name = "f", "x"
		if err := f.Normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTry(t *testing.T) {
	f := flow(t, Cfg{}, "s.out>p p.yes>h h.yes>m h.no>e", n("p", See, Cfg{Class: "person"}), n("h", Hours, Cfg{From: "08:00", To: "09:00"}),
		n("m", Mark, Cfg{Label: "x"}), n("e", End, Cfg{}))
	path := func(a map[string]string) (s string) {
		for _, x := range Try(f, "", a) {
			s += x.Node + "." + x.Port + " "
		}
		return
	}
	if got := path(nil); got != "p.yes h.yes m.out " {
		t.Error(got)
	}
	if got := path(map[string]string{"h": No}); got != "p.yes h.no e. " {
		t.Error(got)
	}
}

// A test runs a flow that is off, for real, tells each block as it goes, and
// can be stopped.
func TestTest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &fake{hold: time.Hour}
		var mu sync.Mutex
		var said []string
		var runs []Run
		e := New(Options{Deps: d, Paused: func() bool { return true }, OnRun: func(r Run) { runs = append(runs, r) }, OnProgress: func(p Progress) {
			mu.Lock()
			defer mu.Unlock()
			switch {
			case p.End:
				said = append(said, "end")
			case p.Step != nil:
				said = append(said, p.Node+"!")
			default:
				said = append(said, p.Node)
			}
		}})
		defer e.Close()
		f := Flow{ID: "f", Name: "F", Nodes: []Node{n("s", Start, Cfg{Cams: []Cam{cam}}), n("p", See, Cfg{Class: "person"}), n("k", Speak, Cfg{Text: "Hi"})}, Edges: wires("s.out>p p.yes>k")}
		if err := f.Normalize(); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Test(f, "k", cam, "", false, nil); err == nil {
			t.Error("began at a block that is no event")
		}
		if _, err := e.Test(f, "p", Cam{"other", 1}, "", false, nil); err == nil {
			t.Error("ran on a camera it does not have")
		}
		if _, err := e.Test(f, "p", cam, "", false, nil); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := strings.Join(said, " "); got != "p p! k k! end" {
			t.Error(got)
		}
		if got := d.list(); len(got) != 1 || got[0] != "speak:computer:Hi" || !runs[0].Test || !runs[0].Done {
			t.Errorf("%v %+v", got, runs)
		}
		f.Nodes[2] = n("k", Face, Cfg{Wait: 100})
		f.Edges = wires("s.out>p p.yes>k")
		id, _ := e.Test(f, "p", cam, "", false, nil)
		synctest.Wait()
		e.Stop(id)
		synctest.Wait()
		if len(runs) != 2 || runs[1].Done {
			t.Errorf("not stopped: %+v", runs)
		}
	})
}

// By hand, a detection has to be real: the camera sees it, or the run ends.
func TestTestLooks(t *testing.T) {
	f := flow(t, Cfg{}, "s.out>p p.yes>m", n("p", See, Cfg{Class: "phone", Hold: 30}), n("m", Mark, Cfg{Label: "x"}))
	phone := func() Event { return Event{Cam: cam, At: time.Now(), Class: "phone", Picture: []byte("seen")} }
	f.On = false
	for name, c := range map[string]struct {
		see  func(e *Engine)
		did  string
		err  bool
		done bool
	}{
		"nothing":  {func(*Engine) {}, "", true, true},
		"another":  {func(e *Engine) { e.Appear("1", person(time.Now())) }, "", true, true},
		"later":    {func(e *Engine) { time.Sleep(20 * time.Second); e.Appear("1", phone()) }, "mark:x", false, true},
		"too late": {func(e *Engine) { time.Sleep(40 * time.Second); e.Appear("1", phone()) }, "", true, true},
		"stopped": {func(e *Engine) {
			e.mu.Lock()
			for _, r := range e.stops {
				r.stop()
			}
			e.mu.Unlock()
		}, "", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := &fake{}
			run(t, f, d, func(e *Engine, runs func() []Run) {
				if _, err := e.Test(f, "p", cam, "", true, nil); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				c.see(e)
				time.Sleep(35 * time.Second)
				r := runs()
				if len(r) != 1 || r[0].Done != c.done || (r[0].Steps[0].Error != "") != c.err || strings.Join(d.list(), " ") != c.did {
					t.Errorf("did %v, %+v", d.list(), r)
				}
			})
		})
	}
}

func TestWaitAndOnce(t *testing.T) {
	f := flow(t, Cfg{Busy: BusyBoth}, "s.out>p p.yes>w w.out>o o.yes>m o.no>x", n("p", Plate, Cfg{}), n("w", Wait, Cfg{Secs: 1200}),
		n("o", Once, Cfg{Gap: 60}), n("m", Mark, Cfg{Label: "first"}), n("x", Mark, Cfg{Label: "again"}))
	d := &fake{}
	run(t, f, d, func(e *Engine, runs func() []Run) {
		at := func() {
			e.Observe(Event{Type: Plate, Cam: cam, At: time.Now(), Plate: "51A12345", Picture: []byte("seen")})
		}
		at()
		time.Sleep(30 * time.Second)
		at()
		time.Sleep(60 * time.Second)
		at()
		if len(runs()) != 0 {
			t.Fatal("did not wait")
		}
		time.Sleep(25 * time.Minute)
		if got := strings.Join(d.list(), " "); got != "mark:first mark:again mark:first" {
			t.Error(got)
		}
		r := runs()[0]
		last := r.Steps[3]
		if last.From != "o" || last.Data["plate"] != "51A12345" || last.Data["text"] != "first" || last.Data["camera"] != "Gate" || !last.Picture {
			t.Errorf("%+v", last)
		}
		if r.Steps[0].From != "" || r.Steps[0].Data["text"] != "" || string(e.Picture(r.ID, "m")) != "seen" || e.Picture(r.ID, "x") != nil || e.Picture(1, "m") != nil {
			t.Errorf("%+v", r.Steps)
		}
		// Off means nothing more is done, also by a run that waits.
		at()
		synctest.Wait()
		f.On = false
		e.Set([]Flow{f})
		if l := runs(); len(l) != 4 || l[3].Done || len(d.list()) != 3 {
			t.Errorf("%+v", l)
		}
	})
}

// slow answers only at the nth try.
type slow struct {
	*fake
	n, tries int
}

func (s *slow) Ask(ctx context.Context, _, _ string, _ []byte) (string, string, error) {
	if s.tries++; s.tries < s.n {
		<-ctx.Done()
		return "", "", ctx.Err()
	}
	return Yes, "because", nil
}

func TestLimitAndRetry(t *testing.T) {
	for _, c := range []struct {
		n    int
		want string
		err  bool
	}{{3, "mark:yes", false}, {4, "mark:no", true}} {
		f := flow(t, Cfg{}, "s.out>p p.yes>a a.yes>y a.no>x", n("p", Plate, Cfg{}), n("a", Ask, Cfg{Service: "x", Question: "?", Fail: No, Limit: 10, Retry: 2}),
			n("y", Mark, Cfg{Label: "yes"}), n("x", Mark, Cfg{Label: "no"}))
		synctest.Test(t, func(t *testing.T) {
			d := &slow{fake: &fake{}, n: c.n}
			var r Run
			e := New(Options{Deps: d, OnRun: func(x Run) { r = x }})
			defer e.Close()
			e.Set([]Flow{f})
			e.Observe(Event{Type: Plate, Cam: cam, At: time.Now(), Picture: []byte("p")})
			time.Sleep(time.Minute)
			synctest.Wait()
			if got := strings.Join(d.list(), " "); got != c.want || d.tries != 3 || (r.Steps[1].Error == ErrSlow.Error()) != c.err {
				t.Errorf("%d: %q after %d tries, %+v", c.n, got, d.tries, r.Steps)
			}
		})
	}
}

// Blocks switched off: an event starts nothing, the rest is passed over.
func TestOff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &fake{}
		var last Run
		e := New(Options{Deps: d, OnRun: func(r Run) { last = r }})
		defer e.Close()
		f := Flow{ID: "f", Name: "F", On: true, Nodes: []Node{n("s", Start, Cfg{Cams: []Cam{cam}}), n("p", See, Cfg{Class: "person"}), n("c", See, Cfg{Class: "car"}),
			n("a", Face, Cfg{}), n("k", Speak, Cfg{}), n("m", Mark, Cfg{Label: "M"}), n("x", Mark, Cfg{Label: "known"})},
			Edges: wires("s.out>p s.out>c p.yes>a c.yes>a a.stranger>k a.known>x k.out>m")}
		f.Nodes[1].Off, f.Nodes[3].Off, f.Nodes[4].Off = true, true, true
		if err := f.Normalize(); err != nil {
			t.Fatal(err)
		}
		if !f.Ready() { // the speaker has no words, but is off
			t.Fatal(f.Problems())
		}
		e.Set([]Flow{f})
		e.Appear("1", Event{Cam: cam, At: time.Now(), Class: "person"})
		synctest.Wait()
		if len(d.list()) != 0 {
			t.Error("started by a block that is off")
		}
		e.Appear("2", Event{Cam: cam, At: time.Now(), Class: "car"})
		synctest.Wait()
		if got := d.list(); got[len(got)-1] != "mark:M" || slices.Contains(got, "mark:known") {
			t.Error(got)
		}
		if len(last.Steps) != 4 || !last.Steps[1].Skip || !last.Steps[2].Skip || last.Steps[3].Skip {
			t.Errorf("%+v", last.Steps)
		}
		if s := Try(f, "p", nil); len(s) != 4 || s[0].Node != "c" || s[1].Port != Stranger || !s[1].Skip {
			t.Errorf("%+v", s)
		}
		f.Nodes[2].Off = true
		if f.Ready() {
			t.Error("ready with nothing to start it")
		}
	})
}

// {plate} is filled in whatever began the run: read while the vehicle is in
// view, given up on in time, and never that of a parked one.
func TestPlateWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &fake{}
		e := New(Options{Deps: d})
		defer e.Close()
		f := Flow{ID: "f", Name: "F", On: true, Nodes: []Node{n("s", Start, Cfg{Cams: []Cam{cam}}), n("v", See, Cfg{Class: "vehicle"}), n("p", See, Cfg{Class: "person"}),
			n("k", Speak, Cfg{Text: "Xe {plate}"})}, Edges: wires("s.out>v s.out>p v.yes>k p.yes>k")}
		if err := f.Normalize(); err != nil {
			t.Fatal(err)
		}
		e.Set([]Flow{f})
		last := func() string {
			synctest.Wait()
			l := d.list()
			if len(l) == 0 {
				return ""
			}
			return l[len(l)-1]
		}
		e.Plate(PlateSeen{Cam: cam, Key: 1, At: time.Now(), Text: "30A11111"}) // parked
		time.Sleep(time.Minute)
		began := time.Now()
		e.Plate(PlateSeen{Cam: cam, Key: 1, At: began, Text: "30A11111"})
		e.Appear("1", Event{Cam: cam, At: began, Class: "vehicle"})
		time.Sleep(2 * time.Second)
		e.Plate(PlateSeen{Cam: cam, Key: 2, At: time.Now(), Text: "51A12346"})
		time.Sleep(time.Second)
		e.Plate(PlateSeen{Cam: cam, Key: 2, At: time.Now(), Text: "51A12345"})
		if last() != "" {
			t.Error("did not let it settle")
		}
		time.Sleep(time.Second)
		if got := last(); got != "speak:computer:Xe 5 1 A, 1 2 3 4 5" {
			t.Error(got)
		}
		time.Sleep(10 * time.Minute)
		e.Appear("2", Event{Cam: cam, At: time.Now(), Class: "vehicle"})
		time.Sleep(16 * time.Second)
		if got := last(); got != "speak:computer:Xe no plate" {
			t.Error(got)
		}
		time.Sleep(time.Minute)
		e.Appear("3", Event{Cam: cam, At: time.Now(), Class: "person"})
		e.Plate(PlateSeen{Cam: cam, Key: 9, At: time.Now(), Text: "59X123456", Final: true})
		time.Sleep(time.Second)
		if got := last(); got != "speak:computer:Xe 5 9 X 1, 2 3 4 5 6" {
			t.Error(got)
		}
	})
}
