package scan

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

var t0 = time.Date(2026, 12, 17, 20, 0, 0, 0, time.UTC)

// footage: the device recorded 20:00–21:00 (motion 20:40–20:50) and this
// computer has a file 20:00–20:25 for channel 1.
type footage struct {
	mu     sync.Mutex
	opened []Piece
	speeds map[string]int
	fail   bool
}

func (f *footage) Pieces(ctx context.Context, ch Channel, from, to time.Time, _ bool) ([]Piece, error) {
	var out []Piece
	local := Range{t0, t0.Add(25 * time.Minute)}
	for _, r := range Clip([]Range{local}, from, to) {
		out = append(out, Piece{Start: r.Start, End: r.End, VideoStart: local.Start, Source: SourceLocal, Ref: "7", Whole: true})
	}
	rest := Subtract(from, to, []Range{local})
	for _, r := range Clip(rest, t0, t0.Add(time.Hour)) {
		for _, part := range []struct {
			r     Range
			event bool
		}{{Range{r.Start, r.End}, false}} {
			ev := Clip([]Range{{t0.Add(40 * time.Minute), t0.Add(50 * time.Minute)}}, part.r.Start, part.r.End)
			for _, x := range Subtract(part.r.Start, part.r.End, ev) {
				out = append(out, Piece{Start: x.Start, End: x.End, VideoStart: x.Start, Source: SourceDevice})
			}
			for _, x := range ev {
				out = append(out, Piece{Start: x.Start, End: x.End, VideoStart: x.Start, Source: SourceDevice, Event: true})
			}
		}
	}
	return out, nil
}

func (f *footage) Open(ctx context.Context, ch Channel, p Piece) (func(context.Context, io.Writer) error, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return nil, 0, errors.New("recorder busy")
	}
	f.opened = append(f.opened, p)
	speed := 1
	if p.Source == SourceDevice {
		speed = 4
	}
	return func(context.Context, io.Writer) error { return nil }, speed, nil
}

// analyser finds a person at 20:05–20:06 and a car at 20:44–20:45 when
// they are in the video it is given.
type analyser struct {
	mu    sync.Mutex
	specs []ai.ScanSpec
	block chan struct{}
}

func (a *analyser) Analyse(ctx context.Context, spec ai.ScanSpec, feed func(context.Context, io.Writer) error, emit func(proto.Message)) (time.Time, error) {
	a.mu.Lock()
	a.specs = append(a.specs, spec)
	block := a.block
	a.mu.Unlock()
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return time.Time{}, ctx.Err()
		}
	}
	key := uint64(0)
	for _, f := range []struct {
		kind, class string
		start       time.Time
	}{{"person", "person", t0.Add(5 * time.Minute)}, {"vehicle", "car", t0.Add(44 * time.Minute)}} {
		if f.start.Before(spec.Start) || !f.start.Before(spec.End) {
			continue
		}
		key++
		emit(proto.Message{Type: proto.TypeStart, Key: key, Kind: f.kind, Class: f.class, Start: f.start, Score: 0.9, MaxCount: 1, JPEG: []byte{0xFF, 0xD8, 0xFF, 0xD9}})
		emit(proto.Message{Type: proto.TypeEnd, Key: key, Kind: f.kind, Class: f.class, Start: f.start, End: f.start.Add(time.Minute)})
	}
	return spec.End.Add(-500 * time.Millisecond), nil
}

type env struct {
	m       *Manager
	st      *store.SQLite
	foot    *footage
	ana     *analyser
	mu      sync.Mutex
	notices []any
}

func newEnv(t *testing.T, block bool) *env {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.OpenSQLite(ctx, filepath.Join(dir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.PutDevice(ctx, model.Device{ID: "dev1", Host: "10.0.0.2", Info: model.DeviceInfo{Vendor: model.VendorDahua}, Channels: []model.Channel{{Index: 1}}}); err != nil {
		t.Fatal(err)
	}
	e := &env{st: st, foot: &footage{}, ana: &analyser{}}
	if block {
		e.ana.block = make(chan struct{})
	}
	e.m = New(Options{DB: st.DB(), Footage: e.foot, Analyser: e.ana, PictureDir: filepath.Join(dir, "pics"),
		Now: func() time.Time { return t0.Add(2 * time.Hour) },
		Notify: func(method string, p any) {
			e.mu.Lock()
			e.notices = append(e.notices, p)
			e.mu.Unlock()
		}})
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.m.Stop)
	return e
}

func (e *env) wait(t *testing.T, id, state string) Progress {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		p, err := e.m.Status(id)
		if err == nil && p.State == state {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s: %+v %v, want %s", id, p, err, state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

var ch1 = Channel{DeviceID: "dev1", Channel: 1}

func TestSearchScansThenAnswersFromTheIndex(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	q := Query{Channels: []Channel{ch1}, From: t0.Add(-30 * time.Minute), To: t0.Add(90 * time.Minute)}
	res, err := e.m.Search(ctx, q)
	if err != nil || res.JobID == "" || len(res.Results) != 0 {
		t.Fatalf("first search %+v %v", res, err)
	}
	cov := res.Coverage[0]
	if len(cov.Analyzed) != 0 || Total(cov.Missing) != time.Hour || Total(cov.Unrecorded) != time.Hour {
		t.Fatalf("coverage %+v", cov)
	}
	p := e.wait(t, res.JobID, StateDone)
	// Local file 20:00–20:25 (one chunk), device 20:25–20:40 (2), 20:50–21:00 (1), motion 20:40–20:50 (1).
	if p.ChunksTotal != 5 || p.ChunksDone != 5 || p.Found != 2 || p.Failed != 0 {
		t.Fatalf("progress %+v", p)
	}
	e.ana.mu.Lock()
	first := e.ana.specs[0]
	specs := len(e.ana.specs)
	e.ana.mu.Unlock()
	if !first.Start.Equal(t0.Add(40*time.Minute)) || first.Speed != 4 || first.FPS != 2 || specs != 5 {
		t.Fatalf("motion recording first at speed 4: %+v (%d)", first, specs)
	}

	// Found once, kept: the same search answers at once, no new job.
	res, err = e.m.Search(ctx, q)
	if err != nil || res.JobID != "" || len(res.Results) != 2 {
		t.Fatalf("second search %+v %v", res, err)
	}
	if Total(res.Coverage[0].Analyzed) != time.Hour || len(res.Coverage[0].Missing) != 0 {
		t.Fatalf("coverage %+v", res.Coverage[0])
	}
	a := res.Results[0]
	if a.Kind != KindPerson || !a.Start.Equal(t0.Add(5*time.Minute)) || !a.Picture {
		t.Fatalf("result %+v", a)
	}
	if pic, err := e.m.Picture(ctx, a.ID); err != nil || len(pic) != 4 {
		t.Fatalf("picture %v %v", pic, err)
	}
	// Kinds filter the index without scanning again.
	res, _ = e.m.Search(ctx, Query{Channels: []Channel{ch1}, From: t0, To: t0.Add(time.Hour), Kinds: []string{KindVehicle}})
	if len(res.Results) != 1 || res.Results[0].Class != "car" || res.JobID != "" {
		t.Fatalf("vehicles %+v", res)
	}
	// Results and progress were pushed.
	e.mu.Lock()
	var results, done int
	for _, n := range e.notices {
		switch v := n.(type) {
		case ResultNotice:
			results++
		case Progress:
			if v.State == StateDone {
				done++
			}
		}
	}
	e.mu.Unlock()
	if results != 2 || done != 1 {
		t.Fatalf("notices: %d results, %d done", results, done)
	}
}

func TestLocalFileKeepsOnlyTheWantedPart(t *testing.T) {
	e := newEnv(t, false)
	// 20:10–20:20 is inside the local file (20:00–20:25), read from 20:00:
	// the person at 20:05 is outside and not a result, but 20:00–20:20 was
	// analysed (reading stops at the wanted end).
	res, err := e.m.Search(context.Background(), Query{Channels: []Channel{ch1}, From: t0.Add(10 * time.Minute), To: t0.Add(20 * time.Minute)})
	if err != nil || res.JobID == "" {
		t.Fatal(res, err)
	}
	if p := e.wait(t, res.JobID, StateDone); p.Found != 0 || p.ChunksTotal != 1 {
		t.Fatalf("progress %+v", p)
	}
	res, _ = e.m.Search(context.Background(), Query{Channels: []Channel{ch1}, From: t0, To: t0.Add(20 * time.Minute)})
	if res.JobID != "" || Total(res.Coverage[0].Analyzed) != 20*time.Minute {
		t.Fatalf("file not covered %+v", res)
	}
}

func TestCancelAndResume(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	res, err := e.m.Search(ctx, Query{Channels: []Channel{ch1}, From: t0, To: t0.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.m.Cancel(ctx, res.JobID); err != nil {
		t.Fatal(err)
	}
	if p, _ := e.m.Status(res.JobID); p.State != StateCancelled || p.ChunksDone != 0 {
		t.Fatalf("cancelled %+v", p)
	}
	if err := e.m.Cancel(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}

	// A running job goes on after a restart.
	res, _ = e.m.Search(ctx, Query{Channels: []Channel{ch1}, From: t0, To: t0.Add(time.Hour)})
	e.m.Stop()
	m2 := New(Options{DB: e.st.DB(), Footage: e.foot, Analyser: &analyser{}, Now: func() time.Time { return t0.Add(2 * time.Hour) }})
	if err := m2.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m2.Stop()
	e.m = m2
	if p := e.wait(t, res.JobID, StateDone); p.Found != 2 {
		t.Fatalf("resumed %+v", p)
	}
	if len(m2.List()) != 2 {
		t.Fatalf("list %+v", m2.List())
	}
}

func TestFailuresAndValidation(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	e.foot.fail = true
	res, err := e.m.Search(ctx, Query{Channels: []Channel{ch1}, From: t0.Add(30 * time.Minute), To: t0.Add(40 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	if p := e.wait(t, res.JobID, StateFailed); p.Failed != 1 || p.Error != "recorder busy" {
		t.Fatalf("failed %+v", p)
	}
	for _, q := range []Query{
		{From: t0, To: t0.Add(time.Hour)},
		{Channels: []Channel{ch1}, From: t0, To: t0},
		{Channels: []Channel{ch1}, From: t0, To: t0.Add(8 * 24 * time.Hour)},
		{Channels: []Channel{{DeviceID: "dev1"}}, From: t0, To: t0.Add(time.Hour)},
		{Channels: []Channel{ch1}, From: t0, To: t0.Add(time.Hour), Kinds: []string{"plate"}},
	} {
		if _, err := e.m.Search(ctx, q); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%+v: %v", q, err)
		}
	}
	// Nothing recorded: no job.
	res, _ = e.m.Search(ctx, Query{Channels: []Channel{ch1}, From: t0.Add(-2 * time.Hour), To: t0.Add(-time.Hour)})
	if res.JobID != "" || Total(res.Coverage[0].Unrecorded) != time.Hour {
		t.Fatalf("unrecorded %+v", res)
	}
}

func TestRanges(t *testing.T) {
	r := func(a, b int) Range {
		return Range{t0.Add(time.Duration(a) * time.Minute), t0.Add(time.Duration(b) * time.Minute)}
	}
	got := Subtract(t0, t0.Add(60*time.Minute), []Range{r(50, 70), r(10, 20), r(15, 30)})
	if len(got) != 2 || got[0] != r(0, 10) || got[1] != r(30, 50) {
		t.Fatalf("subtract %+v", got)
	}
	if m := Merge([]Range{r(0, 10), r(10, 20), r(25, 30)}, 0); len(m) != 2 || m[0] != r(0, 20) {
		t.Fatalf("merge %+v", m)
	}
	if Total([]Range{r(0, 10), r(5, 15)}) != 15*time.Minute {
		t.Fatal("total")
	}
	if c := cut(ch1, Piece{Start: t0, End: t0.Add(25 * time.Minute), Source: SourceDevice}); len(c) != 3 || !c[2].VideoStart.Equal(t0.Add(20*time.Minute)) || !c[2].End.Equal(t0.Add(25*time.Minute)) {
		t.Fatalf("cut %+v", c)
	}
}
