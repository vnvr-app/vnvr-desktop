package recorder

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "frag.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The fixture is 3 s of 10 fps H.264 with a keyframe every 10 frames, one
// frame per fragment.
func TestFragmenter(t *testing.T) {
	var init []byte
	var keys []bool
	f := &fragmenter{
		onInit:     func(b []byte) error { init = append([]byte(nil), b...); return nil },
		onFragment: func(_ []byte, key bool) error { keys = append(keys, key); return nil },
	}
	data := fixture(t)
	// Feed in odd-sized pieces, as from the network.
	for i := 0; i < len(data); i += 777 {
		if _, err := f.Write(data[i:min(i+777, len(data))]); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.HasPrefix(init[4:], []byte("ftyp")) || !bytes.Contains(init, []byte("moov")) || f.video == 0 {
		t.Fatalf("init %d bytes, video track %d", len(init), f.video)
	}
	if len(keys) != 30 {
		t.Fatalf("%d fragments", len(keys))
	}
	for i, k := range keys {
		if k != (i%10 == 0) {
			t.Fatalf("fragment %d keyframe=%v", i, k)
		}
	}
	if _, err := (&fragmenter{}).Write([]byte{0, 0, 0, 1, 'm', 'd', 'a', 't'}); err == nil {
		t.Fatal("a 64-bit box size was accepted")
	}
}

// fakeStreams replays the fixture, one fragment every step of the clock.
type fakeStreams struct {
	data     []byte
	clock    *fakeClock
	acquired int
	released int
	mu       sync.Mutex
	fail     error
}

func (s *fakeStreams) Acquire(ctx context.Context, deviceID string, channel int, kind model.StreamKind) (string, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return "", nil, s.fail
	}
	s.acquired++
	return "d" + deviceID, func() { s.mu.Lock(); s.released++; s.mu.Unlock() }, nil
}

func (s *fakeStreams) Record(ctx context.Context, name string, w io.Writer) (int64, error) {
	var n int64
	off := 0
	for off+8 <= len(s.data) {
		size := int(uint32(s.data[off])<<24 | uint32(s.data[off+1])<<16 | uint32(s.data[off+2])<<8 | uint32(s.data[off+3]))
		box := s.data[off : off+size]
		if string(box[4:8]) == "moof" {
			s.clock.add(200 * time.Millisecond)
		}
		k, err := w.Write(box)
		n += int64(k)
		if err != nil {
			return n, err
		}
		off += size
	}
	<-ctx.Done()
	return n, nil
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type env struct {
	st    *store.SQLite
	m     *Manager
	fs    *fakeStreams
	clock *fakeClock
	dir   string
	free  func() (uint64, uint64)
	awake atomic.Bool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.OpenSQLite(ctx, filepath.Join(tmp, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.PutDevice(ctx, model.Device{ID: "d1", Name: "NVR", Channels: []model.Channel{{Index: 1}, {Index: 2}}}); err != nil {
		t.Fatal(err)
	}
	e := &env{st: st, dir: filepath.Join(tmp, "rec"), clock: &fakeClock{t: time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local)}}
	e.free = func() (uint64, uint64) { return 800 << 30, 1000 << 30 }
	e.fs = &fakeStreams{data: fixture(t), clock: e.clock}
	e.m = New(Options{
		Store: st, Streams: e.fs, DefaultDir: e.dir,
		SegmentLength: 2 * time.Second, Reconcile: time.Hour, Janitor: time.Hour, Backoff: 10 * time.Millisecond,
		Now:      e.clock.now,
		DiskFree: func(string) (uint64, uint64, error) { f, t := e.free(); return f, t, nil },
		Awake:    func(on bool) { e.awake.Store(on) },
	})
	if err := e.m.SetConfig(ctx, Config{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	return e
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRecordsInSegments(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	// 30 fragments 200 ms apart; a file starts at the first keyframe after
	// 2 s: frames 0, 10 and 20 open files.
	waitFor(t, "three files", func() bool {
		recs, _ := e.st.ListRecordings(ctx, store.RecordingQuery{DeviceID: "d1", Channel: 1})
		return len(recs) == 3
	})
	if st := e.m.Status("d1", 1); st.State != "recording" {
		t.Fatalf("status %+v", st)
	}
	e.m.Stop()
	recs, _ := e.st.ListRecordings(ctx, store.RecordingQuery{DeviceID: "d1", Channel: 1})
	for i, r := range recs {
		b, err := os.ReadFile(r.Path)
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(b)) != r.Size || !bytes.Contains(b[:200], []byte("ftyp")) || r.Stream != "main" {
			t.Fatalf("file %d: %d bytes, index %d, %s", i, len(b), r.Size, r.Stream)
		}
		var keys []bool
		fr := &fragmenter{onFragment: func(_ []byte, k bool) error { keys = append(keys, k); return nil }}
		_, _ = fr.Write(b)
		// Each file's media time starts at zero.
		var tfdts []uint64
		children(b, 0, len(b), func(typ string, s, n int) bool {
			if typ == "moof" {
				if j := bytes.Index(b[s:s+n], []byte("tfdt")); j > 0 {
					o := s + j - 4
					if b[o+8] == 1 {
						tfdts = append(tfdts, binary.BigEndian.Uint64(b[o+12:]))
					} else {
						tfdts = append(tfdts, uint64(binary.BigEndian.Uint32(b[o+12:])))
					}
				}
			}
			return true
		})
		if len(tfdts) != 10 || tfdts[0] != 0 || tfdts[9] == 0 {
			t.Fatalf("file %d: tfdt %v", i, tfdts)
		}
		if len(keys) != 10 || !keys[0] {
			t.Fatalf("file %d: %d fragments, starts with keyframe %v", i, len(keys), len(keys) > 0 && keys[0])
		}
		if !filepath.IsAbs(r.Path) || filepath.Dir(filepath.Dir(r.Path)) != filepath.Join(e.dir, "d1", "01") {
			t.Fatalf("path %s", r.Path)
		}
		if i > 0 && !r.Start.After(recs[i-1].Start) {
			t.Fatal("files out of order")
		}
	}
	if e.fs.released != e.fs.acquired {
		t.Fatalf("stream acquired %d, released %d", e.fs.acquired, e.fs.released)
	}
}

func TestRetentionAndDiskPolicy(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	mk := func(age time.Duration) store.Recording {
		p := filepath.Join(e.dir, "d1", "01", "x", age.String()+".mp4")
		_ = os.MkdirAll(filepath.Dir(p), 0o750)
		_ = os.WriteFile(p, []byte("data"), 0o640)
		r := store.Recording{DeviceID: "d1", Channel: 1, Stream: "main", Path: p, Start: e.clock.now().Add(-age), End: e.clock.now().Add(-age + time.Minute), Size: 4}
		r.ID, _ = e.st.AddRecording(ctx, r)
		return r
	}
	old := mk(40 * 24 * time.Hour)
	mid := mk(5 * 24 * time.Hour)
	recent := mk(time.Hour)
	if err := e.m.SetConfig(ctx, Config{Enabled: true, Dir: e.dir, RetentionDays: 30}); err != nil {
		t.Fatal(err)
	}
	e.m.janitor(ctx)
	if _, err := os.Stat(old.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a file past retention was kept")
	}
	if _, err := e.st.GetRecording(ctx, old.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("its index row was kept")
	}
	if _, err := os.Stat(e.dir); err != nil {
		t.Fatal("the recording folder itself was removed")
	}
	// Low disk: the oldest goes first, until free space is back over 15%.
	n := 0
	e.free = func() (uint64, uint64) {
		recs, _ := e.st.ListRecordings(ctx, store.RecordingQuery{})
		n = len(recs)
		if n >= 2 {
			return 140 << 30, 1000 << 30 // 14%
		}
		return 200 << 30, 1000 << 30
	}
	e.m.janitor(ctx)
	if _, err := os.Stat(mid.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the oldest file was not deleted for space")
	}
	if _, err := os.Stat(recent.Path); err != nil {
		t.Fatal("a newer file was deleted although space was back")
	}
	// Nearly full and nothing left to delete: paused.
	e.free = func() (uint64, uint64) { return 5 << 30, 1000 << 30 }
	e.m.janitor(ctx)
	if d, _ := e.m.Disk(ctx); !d.Paused {
		t.Fatalf("not paused at 0.5%% free: %+v", d)
	}
	e.free = func() (uint64, uint64) { return 500 << 30, 1000 << 30 }
	e.m.janitor(ctx)
	if d, _ := e.m.Disk(ctx); d.Paused {
		t.Fatal("still paused with space back")
	}
	if _, err := os.Stat(e.dir); err != nil {
		t.Fatal("the recording folder was removed after its last file")
	}
}

func TestConfigAndChannelSettings(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c, err := e.m.GetConfig(ctx)
	if err != nil || c.Dir != e.dir || c.MinFreePercent != 15 || c.RetentionDays != 0 {
		t.Fatalf("defaults %+v %v", c, err)
	}
	if err := e.m.SetConfig(ctx, Config{Dir: "relative/path"}); !errors.Is(err, ErrBadDir) {
		t.Fatalf("relative dir: %v", err)
	}
	other := filepath.Join(t.TempDir(), "elsewhere")
	if err := e.m.SetConfig(ctx, Config{Enabled: true, Dir: other, RetentionDays: 7}); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.m.GetConfig(ctx); c.Dir != other || c.RetentionDays != 7 || c.MinFreePercent != 15 {
		t.Fatalf("after set %+v", c)
	}
	cs, _ := e.m.GetChannel(ctx, "d1", 2)
	if cs.Enabled || cs.Stream != model.StreamMain {
		t.Fatalf("channel default %+v", cs)
	}
	_ = e.m.SetChannel(ctx, "d1", 2, ChannelSettings{Enabled: true, Stream: model.StreamSub})
	if cs, _ := e.m.GetChannel(ctx, "d1", 2); !cs.Enabled || cs.Stream != model.StreamSub {
		t.Fatalf("channel after set %+v", cs)
	}
}

func TestRetriesWhenTheStreamFails(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.fs.fail = errors.New("Cannot reach the device")
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true})
	_ = e.m.Start(ctx)
	defer e.m.Stop()
	waitFor(t, "retrying", func() bool { return e.m.Status("d1", 1).State == "retrying" })
	if st := e.m.Status("d1", 1); st.Error != "Cannot reach the device" {
		t.Fatalf("status %+v", st)
	}
	_ = e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: false})
	waitFor(t, "off", func() bool { return e.m.Status("d1", 1).State == "off" })
}

func TestDiskFreeOfAFolderNotCreatedYet(t *testing.T) {
	free, total, err := existingDiskFree(filepath.Join(t.TempDir(), "a", "b", "c"))
	if err != nil || total == 0 || free > total {
		t.Fatalf("%d / %d %v", free, total, err)
	}
}

func TestRemoveKeepsTheRecordingFolder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	p := filepath.Join(e.dir, "d1", "01", "2026-12-17", "100000-main.mp4")
	_ = os.MkdirAll(filepath.Dir(p), 0o750)
	_ = os.WriteFile(p, []byte("x"), 0o640)
	r := store.Recording{DeviceID: "d1", Channel: 1, Stream: "main", Path: p, Start: e.clock.now(), End: e.clock.now()}
	r.ID, _ = e.st.AddRecording(ctx, r)
	if !e.m.remove(ctx, r, e.dir) {
		t.Fatal("not removed")
	}
	if _, err := os.Stat(filepath.Join(e.dir, "d1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty device folder kept")
	}
	if fi, err := os.Stat(e.dir); err != nil || !fi.IsDir() {
		t.Fatal("the recording folder itself was removed")
	}
}

func TestMasterSwitchAndKeepAwake(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if err := e.m.SetChannel(ctx, "d1", 1, ChannelSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := e.m.SetConfig(ctx, Config{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	e.m.reconcile(ctx)
	e.fs.mu.Lock()
	n := e.fs.acquired
	e.fs.mu.Unlock()
	if n != 0 || e.awake.Load() {
		t.Fatalf("recording with the master switch off (%d streams, awake %v)", n, e.awake.Load())
	}
	if err := e.m.SetConfig(ctx, Config{Enabled: true}); err != nil {
		t.Fatal(err)
	}
	e.m.reconcile(ctx)
	waitFor(t, "keep awake", e.awake.Load)
	if err := e.m.SetConfig(ctx, Config{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	e.m.reconcile(ctx)
	if e.awake.Load() {
		t.Fatal("still kept awake with nothing recording")
	}
}
