package drivers_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestEventTracker(t *testing.T) {
	var got []model.Event
	tr := drivers.NewEventTracker(func(e model.Event) { got = append(got, e) }, 0)
	clock := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	tr.Now = func() time.Time { return clock }
	step := func() { clock = clock.Add(time.Second) }

	tr.Active(1, model.EventMotion, "VMD")
	step()
	tr.Active(1, model.EventMotion, "VMD")   // refresh only
	tr.Inactive(2, model.EventMotion, "VMD") // not open: nothing
	step()
	tr.Inactive(1, model.EventMotion, "VMD")
	tr.Pulse(0, model.EventOther, "Alarm")
	tr.Active(3, model.EventLine, "line")
	step()
	tr.Close()
	tr.Active(4, model.EventMotion, "VMD") // after Close: ignored

	if len(got) != 5 {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	t0 := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	check := func(i, ch int, start, end time.Time) {
		t.Helper()
		if got[i].Channel != ch || !got[i].Start.Equal(start) || !got[i].End.Equal(end) {
			t.Errorf("event %d: %+v", i, got[i])
		}
	}
	check(0, 1, t0, time.Time{})
	check(1, 1, t0, t0.Add(2*time.Second))
	check(2, 0, t0.Add(2*time.Second), t0.Add(2*time.Second))
	check(3, 3, t0.Add(2*time.Second), time.Time{})
	check(4, 3, t0.Add(2*time.Second), t0.Add(3*time.Second)) // ended by Close
}

func TestEventTrackerIdle(t *testing.T) {
	ch := make(chan model.Event, 4)
	tr := drivers.NewEventTracker(func(e model.Event) { ch <- e }, 80*time.Millisecond)
	defer tr.Close()
	tr.Active(1, model.EventMotion, "VMD")
	<-ch
	for range 5 { // kept alive while repeated
		time.Sleep(30 * time.Millisecond)
		tr.Active(1, model.EventMotion, "VMD")
	}
	select {
	case e := <-ch:
		t.Fatalf("ended while repeated: %+v", e)
	default:
	}
	select {
	case e := <-ch:
		if e.End.IsZero() {
			t.Fatalf("got %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("not ended after idle")
	}
}

type flakySource struct {
	mu    sync.Mutex
	calls []time.Time
	errs  []error
}

func (f *flakySource) Events(ctx context.Context, _ drivers.Target, emit func(model.Event)) error {
	f.mu.Lock()
	f.calls = append(f.calls, time.Now())
	n := len(f.calls)
	f.mu.Unlock()
	if n <= len(f.errs) {
		return f.errs[n-1]
	}
	<-ctx.Done()
	return ctx.Err()
}

func TestWatchEventsBackoff(t *testing.T) {
	src := &flakySource{errs: []error{drivers.ErrUnreachable, drivers.ErrUnreachable, drivers.ErrAuth, drivers.ErrUnreachable}}
	ctx, cancel := context.WithCancel(context.Background())
	var waits []time.Duration
	done := make(chan struct{})
	go func() {
		drivers.WatchEvents(ctx, src, drivers.Target{}, func(model.Event) {}, drivers.WatchOptions{
			MinBackoff: 10 * time.Millisecond, MaxBackoff: 30 * time.Millisecond, AuthBackoff: 50 * time.Millisecond,
			OnError: func(err error, d time.Duration) { waits = append(waits, d) },
		})
		close(done)
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		src.mu.Lock()
		n := len(src.calls)
		src.mu.Unlock()
		if n == 5 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("only %d calls", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	want := []time.Duration{10, 20, 50, 30}
	if len(waits) != len(want) {
		t.Fatalf("waits %v", waits)
	}
	for i := range want {
		if waits[i] != want[i]*time.Millisecond {
			t.Fatalf("waits %v, want %v ms", waits, want)
		}
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal(ctx.Err())
	}
}
