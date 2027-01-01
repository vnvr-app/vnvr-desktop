package recorder

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// replayable writes a file of length with a video fragment every step and a
// keyframe every gop, made from the fixture's own fragments, and indexes it.
func (e *env) replayable(t *testing.T, start time.Time, length, step, gop time.Duration, pad int) store.Recording {
	t.Helper()
	var init, key, delta []byte
	fr := &fragmenter{onInit: func(b []byte) error { init = append([]byte(nil), b...); return nil }}
	fr.onFragment = func(b []byte, k bool) error {
		if track, _, _ := fragTime(b); track != fr.video {
			return nil
		}
		if k && key == nil {
			key = b
		} else if !k && delta == nil {
			delta = b
		}
		return nil
	}
	if _, err := fr.Write(fixture(t)); err != nil || key == nil || delta == nil {
		t.Fatal("fixture", err, len(key), len(delta))
	}
	scale := trackScales(init[bytesBox(init, "moov"):])[fr.video]
	out := append([]byte(nil), init...)
	for at := time.Duration(0); at < length; at += step {
		src := delta
		if at%gop == 0 {
			src = key
		}
		b := append([]byte(nil), src...)
		setFragTime(b, timeTicks(at, scale))
		if pad > 0 { // a bigger picture
			moof := int(binary.BigEndian.Uint32(b))
			binary.BigEndian.PutUint32(b[moof:], binary.BigEndian.Uint32(b[moof:])+uint32(pad))
			b = append(b, make([]byte, pad)...)
		}
		out = append(out, b...)
	}
	p := filepath.Join(e.dir, "d1", "01", "2026-12-17", start.Format("150405.000")+".mp4")
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, out, 0o640); err != nil {
		t.Fatal(err)
	}
	r := store.Recording{DeviceID: "d1", Channel: 1, Stream: "main", Path: p, Start: start, End: start.Add(length), Size: int64(len(out))}
	var err error
	if r.ID, err = e.st.AddRecording(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func bytesBox(b []byte, typ string) (at int) {
	children(b, 0, len(b), func(t string, s, _ int) bool {
		if t == typ {
			at = s
			return false
		}
		return true
	})
	return at
}

// play reads a replay to its end: the video times and whether each is a key.
func play(t *testing.T, r *Replay) (times []time.Duration, keys []bool, err error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	init, err := r.Next(ctx)
	if err != nil {
		t.Fatal(err)
	}
	video := VideoTrackID(init)
	scale := trackScales(init[bytesBox(init, "moov"):])[video]
	for {
		b, err := r.Next(ctx)
		if err != nil {
			return times, keys, err
		}
		id, ticks, _ := fragTime(b)
		if id != video {
			t.Fatalf("track %d", id)
		}
		times = append(times, ticksTime(ticks, scale))
		keys = append(keys, FragmentKeyframe(b, video))
	}
}

func TestReplaySeeksToTheKeyframeBefore(t *testing.T) {
	e := newEnv(t)
	start := e.clock.now().Add(-time.Hour)
	// Ten minutes, 24 MB: the binary search is used.
	e.replayable(t, start, 10*time.Minute, 500*time.Millisecond, 4*time.Second, 20_000)
	r, err := e.m.Replay(context.Background(), "d1", 1, start.Add(9*time.Minute+58*time.Second), 8, "avc1.640029")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if !strings.HasPrefix(r.Mime(), `video/mp4; codecs="avc1.`) || strings.Contains(r.Mime(), "mp4a") {
		t.Fatal(r.Mime())
	}
	got, keys, err := play(t, r)
	if !errors.Is(err, errReplayEnd) {
		t.Fatal(err)
	}
	// 9:56 is the keyframe before; at 8x the player sees an eighth of it.
	if want := (9*time.Minute + 56*time.Second) / 8; got[0] != want || !keys[0] {
		t.Fatalf("starts at %v (key %v), want %v", got[0], keys[0], want)
	}
	if len(got) != 8 {
		t.Fatalf("%d fragments", len(got))
	}
}

func TestReplayGoesOnInTheNextFileAndStopsAtAGap(t *testing.T) {
	e := newEnv(t)
	start := e.clock.now().Add(-time.Hour)
	e.replayable(t, start, 4*time.Second, 500*time.Millisecond, 2*time.Second, 0)
	e.replayable(t, start.Add(4*time.Second), 4*time.Second, 500*time.Millisecond, 2*time.Second, 0)
	e.replayable(t, start.Add(time.Minute), 4*time.Second, 500*time.Millisecond, 2*time.Second, 0)
	t0 := time.Now()
	r, err := e.m.Replay(context.Background(), "d1", 1, start, 4, "")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, _, err := play(t, r)
	if !errors.Is(err, errReplayEnd) || len(got) != 16 {
		t.Fatalf("%d fragments, %v", len(got), err)
	}
	for i, at := range got {
		if want := time.Duration(i) * 125 * time.Millisecond; (at - want).Abs() > time.Millisecond {
			t.Fatalf("fragment %d at %v, want %v", i, at, want)
		}
	}
	// 7.5 s at 4x, less what is sent ahead.
	if d := time.Since(t0); d < time.Second || d > 4*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestReplayFollowsTheFileBeingWritten(t *testing.T) {
	e := newEnv(t)
	start := e.clock.now().Add(-time.Minute)
	rec := e.replayable(t, start, 2*time.Second, 500*time.Millisecond, 2*time.Second, 0)
	whole, _ := os.ReadFile(rec.Path)
	if err := os.WriteFile(rec.Path, whole[:len(whole)-30], 0o640); err != nil {
		t.Fatal(err)
	}
	e.m.mu.Lock()
	e.m.open[rec.ID] = true
	e.m.mu.Unlock()
	r, err := e.m.Replay(context.Background(), "d1", 1, start, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	time.AfterFunc(600*time.Millisecond, func() {
		_ = os.WriteFile(rec.Path, whole, 0o640)
		e.m.mu.Lock()
		delete(e.m.open, rec.ID)
		e.m.mu.Unlock()
	})
	if got, _, err := play(t, r); len(got) != 4 || !errors.Is(err, errReplayEnd) {
		t.Fatalf("%d fragments, %v", len(got), err)
	}
}

func TestReplayRefusals(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	start := e.clock.now().Add(-time.Hour)
	if _, err := e.m.Replay(ctx, "d1", 1, start, 1, ""); !errors.Is(err, ErrNoRecording) {
		t.Fatal(err)
	}
	rec := e.replayable(t, start, 2*time.Second, 500*time.Millisecond, 2*time.Second, 0)
	if _, err := e.m.Replay(ctx, "d1", 2, start, 1, ""); !errors.Is(err, ErrNoRecording) {
		t.Fatal("another channel's recording: ", err)
	}
	_ = os.WriteFile(rec.Path, []byte("not a video at all"), 0o640)
	if _, err := e.m.Replay(ctx, "d1", 1, start, 1, ""); !errors.Is(err, errNotMP4) {
		t.Fatal(err)
	}
	_ = os.Remove(rec.Path)
	if _, err := e.m.Replay(ctx, "d1", 1, start, 1, ""); !errors.Is(err, ErrNoRecording) {
		t.Fatal(err)
	}
}

func TestReplayFromANASThatWentAway(t *testing.T) {
	e := newEnv(t)
	def := e.dir
	dir, disconnect, _ := e.nas(t, Config{})
	e.dir = dir
	start := e.clock.now().Add(-time.Hour)
	e.replayable(t, start, 2*time.Second, 500*time.Millisecond, 2*time.Second, 0)
	e.dir = def
	r, err := e.m.Replay(context.Background(), "d1", 1, start, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	disconnect()
	if _, err := e.m.Replay(context.Background(), "d1", 1, start, 1, ""); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
}
