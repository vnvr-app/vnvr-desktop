package recorder

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func TestTriggerStartStopExtend(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	post := 10 * time.Second
	tr := newTrigger()
	if tr.on(t0, post) {
		t.Fatal("on with no event")
	}
	a := model.Event{ID: 1, Start: t0}
	tr.observe(a)
	if !tr.on(t0.Add(time.Hour/4), post) {
		t.Fatal("off while an event goes on")
	}
	// A second event overlaps; the first ends: still on.
	b := model.Event{ID: 2, Start: t0.Add(5 * time.Second)}
	tr.observe(b)
	a.End = t0.Add(8 * time.Second)
	tr.observe(a)
	if !tr.on(t0.Add(30*time.Second), post) {
		t.Fatal("off while the second event goes on")
	}
	b.End = t0.Add(40 * time.Second)
	tr.observe(b)
	if !tr.on(t0.Add(49*time.Second), post) || tr.on(t0.Add(50*time.Second), post) {
		t.Fatal("post time after the last end")
	}
	// A late repeat of the start (a picture added) does not reopen it.
	b.End = time.Time{}
	tr.observe(b)
	if tr.on(t0.Add(51*time.Second), post) {
		t.Fatal("an ended event came back")
	}
	// An event whose end never comes stops counting after maxEventActive.
	tr.observe(model.Event{ID: 3, Start: t0})
	if !tr.on(t0.Add(maxEventActive-time.Second), post) || tr.on(t0.Add(maxEventActive+post+time.Second), post) {
		t.Fatal("a stuck event")
	}
}

func TestRingStartsAtAKeyframeAndIsBounded(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	var r ring
	// Keyframe every 10 frames, 100 ms apart, 1000 bytes each.
	push := func(i int, pre time.Duration, max int) {
		r.push(frame{data: make([]byte, 1000), key: i%10 == 0, at: t0.Add(time.Duration(i) * 100 * time.Millisecond)}, pre, max)
	}
	for i := 5; i < 10; i++ {
		push(i, time.Second, 1<<20)
	}
	if len(r.frames) != 0 {
		t.Fatal("kept frames before any keyframe")
	}
	for i := 10; i < 45; i++ {
		push(i, time.Second, 1<<20)
	}
	// At frame 44 (4.4 s), pre 1 s → from the keyframe at or before 3.4 s:
	// frame 30.
	if !r.frames[0].key || !r.frames[0].at.Equal(t0.Add(3*time.Second)) || len(r.frames) != 15 || r.size != 15000 {
		t.Fatalf("ring starts at %v, %d frames, %d bytes", r.frames[0].at.Sub(t0), len(r.frames), r.size)
	}
	// Over the byte budget: whole groups go, the next keyframe leads.
	push(45, time.Second, 12000)
	if !r.frames[0].key || !r.frames[0].at.Equal(t0.Add(4*time.Second)) || r.size != 6000 {
		t.Fatalf("bounded ring starts at %v, %d bytes", r.frames[0].at.Sub(t0), r.size)
	}
	// One group larger than the budget: emptied, waits for a keyframe.
	push(46, time.Second, 3000)
	if len(r.frames) != 0 || r.size != 0 {
		t.Fatal("ring not emptied")
	}
}

// fragments splits the fixture into its init segment and fragments.
func fragments(t *testing.T) ([]byte, [][]byte, []bool) {
	var init []byte
	var frags [][]byte
	var keys []bool
	f := &fragmenter{
		onInit:     func(b []byte) error { init = append([]byte(nil), b...); return nil },
		onFragment: func(b []byte, k bool) error { frags = append(frags, b); keys = append(keys, k); return nil },
	}
	if _, err := f.Write(fixture(t)); err != nil {
		t.Fatal(err)
	}
	return init, frags, keys
}

func TestEventRecordingWithPreBuffer(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.m.o.SegmentLength = time.Hour
	pre, post := 1, 1
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Mode: ModeEvents, PreSeconds: &pre, PostSeconds: &post,
		EventKinds: []model.EventKind{model.EventPerson, model.EventMotion}})
	if _, _, err := e.m.wanted(ctx); err != nil { // loads the settings Observe reads
		t.Fatal(err)
	}
	init, frags, keys := fragments(t)
	rot := &rotator{m: e.m, k: chanKey{"d1", 1}, kind: model.StreamMain, dir: e.dir, init: init,
		events: true, pre: time.Second, post: time.Second}
	t0 := e.clock.now()
	at := func(i int) time.Time { return t0.Add(time.Duration(i+1) * 200 * time.Millisecond) }
	ev := func(id int64, kind model.EventKind, start, end int) model.Event {
		x := model.Event{ID: id, DeviceID: "d1", Channel: 1, Kind: kind, Start: at(start)}
		if end >= 0 {
			x.End = at(end)
		}
		return x
	}
	// Fragments 200 ms apart, a keyframe every 10 (2 s).
	// A: motion 12–14; post 1 s keeps the file to fragment 18.
	// Tamper at 16 is not a chosen kind.
	// B: person from 25, C: motion 26–27 overlapping, B ends at 28: one file.
	for i := range frags {
		e.clock.add(200 * time.Millisecond)
		switch i {
		case 12:
			e.m.Observe(ev(1, model.EventMotion, 12, -1))
		case 14:
			e.m.Observe(ev(1, model.EventMotion, 12, 14))
		case 21:
			e.m.Observe(ev(9, model.EventTamper, 21, -1))
		case 25:
			e.m.Observe(ev(2, model.EventPerson, 25, -1))
		case 26:
			e.m.Observe(ev(3, model.EventMotion, 26, -1))
		case 27:
			e.m.Observe(ev(3, model.EventMotion, 26, 27))
		case 28:
			e.m.Observe(ev(2, model.EventPerson, 25, 28))
		}
		if i == 5 {
			if st := e.m.Status("d1", 1); st.State != "waiting" {
				t.Fatalf("status before an event: %+v", st)
			}
		}
		if err := rot.fragment(frags[i], keys[i]); err != nil {
			t.Fatal(err)
		}
	}
	rot.close()
	recs, _ := e.st.ListRecordings(ctx, store.RecordingQuery{DeviceID: "d1", Channel: 1})
	if len(recs) != 2 {
		t.Fatalf("%d files", len(recs))
	}
	// File 1: the event at 12 with 1 s before → from the keyframe at or
	// before fragment 7: fragment 0; open until 14 + 1 s = fragment 19.
	// File 2: the buffer after file 1 starts at the next keyframe, 20.
	want := []struct{ first, n int }{{0, 19}, {20, 10}}
	for i, r := range recs {
		if r.Trigger != TriggerEvent {
			t.Fatalf("file %d trigger %q", i, r.Trigger)
		}
		if !r.Start.Equal(at(want[i].first)) {
			t.Fatalf("file %d starts at %v, want fragment %d", i, r.Start.Sub(t0), want[i].first)
		}
		b, err := os.ReadFile(r.Path)
		if err != nil {
			t.Fatal(err)
		}
		var fk []bool
		fr := &fragmenter{onFragment: func(_ []byte, k bool) error { fk = append(fk, k); return nil }}
		_, _ = fr.Write(b)
		if len(fk) != want[i].n || !fk[0] || !bytes.HasPrefix(b[4:], []byte("ftyp")) {
			t.Fatalf("file %d: %d fragments (want %d), first keyframe %v", i, len(fk), want[i].n, len(fk) > 0 && fk[0])
		}
		if !strings.Contains(r.Path, "d1") || r.Size != int64(len(b)) {
			t.Fatalf("file %d index %+v", i, r)
		}
	}
}

func TestEventWindowKeepsAwakeAndScheduleOffDoesNot(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	now := e.clock.now()
	slot := ScheduleSlot(now, time.Local)
	only := func(w Window) string {
		b := []byte(strings.Repeat(string(WindowOff), ScheduleHours))
		b[slot] = byte(w)
		return string(b)
	}
	// Off this hour: no stream, not kept awake, status idle.
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Mode: ModeSchedule, Schedule: only(WindowOff)})
	e.m.reconcile(ctx)
	if e.awake.Load() || e.m.Status("d1", 1).State != "idle" {
		t.Fatalf("schedule off: awake %v, %+v", e.awake.Load(), e.m.Status("d1", 1))
	}
	e.fs.mu.Lock()
	n := e.fs.acquired
	e.fs.mu.Unlock()
	if n != 0 {
		t.Fatal("stream opened while the schedule is off")
	}
	// Events only this hour: the stream is open in memory, kept awake, no
	// file without an event.
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Mode: ModeSchedule, Schedule: only(WindowEvents)})
	e.m.reconcile(ctx)
	waitFor(t, "waiting", func() bool { return e.m.Status("d1", 1).State == "waiting" })
	if !e.awake.Load() {
		t.Fatal("not kept awake in an events-only window")
	}
	if recs, _ := e.st.ListRecordings(ctx, store.RecordingQuery{}); len(recs) != 0 {
		t.Fatalf("%d files without an event", len(recs))
	}
	// Continuous this hour.
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Mode: ModeSchedule, Schedule: only(WindowContinuous)})
	e.m.reconcile(ctx)
	waitFor(t, "a file", func() bool {
		recs, _ := e.st.ListRecordings(ctx, store.RecordingQuery{})
		return len(recs) > 0
	})
	if recs, _ := e.st.ListRecordings(ctx, store.RecordingQuery{}); recs[0].Trigger != TriggerContinuous {
		t.Fatalf("trigger %q", recs[0].Trigger)
	}
	// The hour passes into an off hour: stopped, sleep allowed.
	e.clock.add(time.Hour)
	e.m.reconcile(ctx)
	if e.awake.Load() || e.m.Status("d1", 1).State != "idle" {
		t.Fatalf("next hour: awake %v, %+v", e.awake.Load(), e.m.Status("d1", 1))
	}
	// The master switch still gates events-only.
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true, Mode: ModeEvents})
	_ = e.m.SetConfig(ctx, Config{Enabled: false})
	e.m.reconcile(ctx)
	if e.awake.Load() || e.m.Status("d1", 1).State != "off" {
		t.Fatal("events-only with the master switch off")
	}
	e.m.Stop()
}

// An event that goes on after a pause records again; a late repeat does not.
func TestTriggerResumed(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	tr := newTrigger()
	e := model.Event{ID: 1, Start: t0}
	tr.observe(e)
	e.End = t0.Add(5 * time.Second)
	tr.observe(e)
	now := t0.Add(40 * time.Minute)
	if tr.on(now, time.Second) {
		t.Fatal("on after the end")
	}
	tr.observe(model.Event{ID: 1, Start: t0, Resumed: now})
	if !tr.on(now.Add(time.Minute), time.Second) {
		t.Fatal("not recording when it goes on")
	}
	e.End = now.Add(2 * time.Minute)
	tr.observe(e)
	tr.observe(model.Event{ID: 1, Start: t0})
	if tr.on(now.Add(3*time.Minute), time.Second) {
		t.Fatal("still on")
	}
}
