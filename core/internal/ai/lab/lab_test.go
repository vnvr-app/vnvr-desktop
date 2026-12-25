package lab

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

func TestCheckFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "clip.MP4")
	if err := os.WriteFile(good, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.mp4")
	_ = os.WriteFile(empty, nil, 0o600)
	text := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(text, []byte("x"), 0o600)
	_ = os.Mkdir(filepath.Join(dir, "folder.mp4"), 0o700)
	link := filepath.Join(dir, "link.mp4")
	_ = os.Symlink(text, link) // a video name pointing at something else

	if p, err := CheckFile(good); err != nil || !strings.HasSuffix(p, "clip.MP4") {
		t.Fatalf("good file: %q %v", p, err)
	}
	for name, p := range map[string]string{
		"relative":     "clip.mp4",
		"missing":      filepath.Join(dir, "none.mp4"),
		"empty":        empty,
		"not a video":  text,
		"folder":       filepath.Join(dir, "folder.mp4"),
		"symlink":      link,
		"nul":          good + "\x00.mp4",
		"dotdot clean": filepath.Join(dir, "x", "..", "notes.txt"),
	} {
		if _, err := CheckFile(p); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
	if runtime.GOOS != "windows" {
		if _, err := CheckFile("/dev/null"); !errors.Is(err, ErrInvalid) {
			t.Errorf("/dev/null: %v", err)
		}
	}
}

func TestCheckURL(t *testing.T) {
	for _, ok := range []string{
		"rtsp://admin:pw@192.168.1.10:554/Streaming/Channels/101",
		"RTSPS://cam.local/live",
		"http://example.com/clip.mp4",
		"https://example.com/live/index.m3u8?token=abc",
	} {
		if _, err := CheckURL(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"exec:ffmpeg -i x",
		"echo:/bin/sh",
		"ffmpeg:rtsp://x",
		"file:///etc/passwd",
		"/Users/x/clip.mp4",
		"rtmp://example.com/live",
		"concat:a.mp4|b.mp4",
		"http://",
		"http:///path",
		"https://example.com/a b",
		"rtsp://cam\n/x",
		"https://" + strings.Repeat("a", 3000) + ".com",
	} {
		if _, err := CheckURL(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: want ErrInvalid, got %v", bad, err)
		}
	}
	if _, err := CheckSource("/a.mp4", "rtsp://x/y"); !errors.Is(err, ErrInvalid) {
		t.Error("both a file and a URL must be refused")
	}
	if _, err := CheckSource("", ""); !errors.Is(err, ErrInvalid) {
		t.Error("nothing must be refused")
	}
}

func TestLabel(t *testing.T) {
	u, _ := CheckURL("rtsp://admin:secret@10.0.0.2/live?token=zzz")
	if l := (Source{URL: u}).Label(); strings.Contains(l, "secret") || strings.Contains(l, "zzz") || l != "rtsp://10.0.0.2/live" {
		t.Fatalf("label %q", l)
	}
	if l := (Source{File: "/a/b/clip.mp4"}).Label(); l != "clip.mp4" {
		t.Fatalf("label %q", l)
	}
}

func TestSettingsNormalize(t *testing.T) {
	var s Settings
	if err := s.Normalize(); err != nil || s.FPS != 5 || s.Sensitivity != zone.Medium {
		t.Fatalf("defaults: %+v %v", s, err)
	}
	s = Settings{Zones: []zone.Zone{{ID: "l1", Type: "line", Points: []zone.Point{{X: 0, Y: 0.5}, {X: 1, Y: 0.5}}}}}
	if err := s.Normalize(); err != nil || s.FPS != 10 {
		t.Fatalf("a line means 10 fps: %+v %v", s, err)
	}
	for _, bad := range []Settings{
		{FPS: 30},
		{Sensitivity: "max"},
		{Kinds: []string{"Bad Kind"}},
		{Zones: []zone.Zone{{ID: "a", Points: []zone.Point{{X: 0, Y: 0}}}}},
	} {
		if err := bad.Normalize(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: want ErrInvalid, got %v", bad, err)
		}
	}
}

// fakeMedia writes a small file and reports a 3 s video.
type fakeMedia struct {
	block chan struct{} // when set, Prepare waits for it or ctx
	err   error
}

func (f *fakeMedia) Picture(context.Context, string) ([]byte, error) {
	return []byte{0xff, 0xd8}, nil
}

func (f *fakeMedia) Prepare(ctx context.Context, _ Source, _, _ float64, out string, progress func(float64)) (Info, error) {
	if f.block != nil {
		select {
		case <-f.block:
		case <-ctx.Done():
			return Info{}, ctx.Err()
		}
	}
	if f.err != nil {
		return Info{}, f.err
	}
	progress(1)
	return Info{Duration: 3, Codec: "h264", Width: 640, Height: 360}, os.WriteFile(out, []byte("video"), 0o600)
}

// fakeAnalyser plays a car crossing a line "in" and a parked-free person.
type fakeAnalyser struct {
	mu   sync.Mutex
	spec ai.ScanSpec
}

func (f *fakeAnalyser) Analyse(ctx context.Context, spec ai.ScanSpec, feed func(context.Context, io.Writer) error, emit func(proto.Message)) (time.Time, error) {
	f.mu.Lock()
	f.spec = spec
	f.mu.Unlock()
	at := func(s float64) time.Time { return spec.Start.Add(time.Duration(s * float64(time.Second))) }
	for i := range 30 {
		emit(proto.Message{Type: proto.TypeFrame, Frame: &proto.Frame{T: at(float64(i) / 10), W: 640, H: 360,
			Tracks: []proto.FrameTrack{{ID: 1, Class: "car", Score: 0.9, Box: [4]float32{0.1, 0.1, 0.3, 0.3}}}}})
	}
	emit(proto.Message{Type: proto.TypeStats, Frames: 30, DetectMs: 8})
	emit(proto.Message{Type: proto.TypeObject, Key: 1, Kind: "vehicle", Class: "car", Start: at(0), End: at(2.9), Score: 0.9,
		Dir: proto.DirIn, Crossings: []proto.Crossing{{Line: "l1", Dir: proto.DirIn, At: at(1.5)}},
		JPEGs: [][]byte{{0xff, 0xd8, 1}, {0xff, 0xd8, 2}}})
	emit(proto.Message{Type: proto.TypeObject, Key: 2, Kind: "person", Class: "person", Start: at(0.5), End: at(2), Score: 0.7, Dir: proto.DirPass})
	if ctx.Err() != nil {
		return time.Time{}, ctx.Err()
	}
	return at(2.9), nil
}

func newTestManager(t *testing.T, media Media) (*Manager, *fakeAnalyser, func() []Status) {
	t.Helper()
	an := &fakeAnalyser{}
	var mu sync.Mutex
	var got []Status
	m := New(Options{Dir: filepath.Join(t.TempDir(), "lab"), Media: media, Analyser: an, Notify: func(s Status) {
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
	}})
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Stop)
	return m, an, func() []Status { mu.Lock(); defer mu.Unlock(); return slices.Clone(got) }
}

func video(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "street.mp4")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func wait(t *testing.T, m *Manager, id string, want string) Status {
	t.Helper()
	for range 200 {
		st, err := m.Status(id)
		if err != nil {
			t.Fatal(err)
		}
		if st.State == want {
			j, _ := m.get(id)
			<-j.done // the last notification has gone out
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	st, _ := m.Status(id)
	t.Fatalf("state %q, want %q (%s)", st.State, want, st.Error)
	return st
}

// open waits until a video is ready.
func open(t *testing.T, m *Manager, p OpenParams) Status {
	t.Helper()
	st, err := m.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	return wait(t, m, st.ID, StateReady)
}

func TestJobRunsToResult(t *testing.T) {
	m, an, notes := newTestManager(t, &fakeMedia{})
	st, err := m.Open(OpenParams{Path: video(t)})
	if err != nil {
		t.Fatal(err)
	}
	if st.State != StatePreparing || st.Source != "street.mp4" || st.Ready {
		t.Fatalf("open: %+v", st)
	}
	if _, err := m.Analyse(StartParams{ID: st.ID}); !errors.Is(err, ErrNotReady) && !errors.Is(err, ErrBusy) {
		t.Fatalf("analyse before ready: %v", err)
	}
	st = wait(t, m, st.ID, StateReady)
	if !st.Ready || st.Info == nil || st.Info.Width != 640 {
		t.Fatalf("ready: %+v", st)
	}
	if pic, err := m.First(st.ID); err != nil || len(pic) != 2 {
		t.Fatalf("first frame: %v", err)
	}
	line := zone.Zone{ID: "l1", Type: "line", Name: "Gate", Points: []zone.Point{{X: 0, Y: 0.5}, {X: 1, Y: 0.5}}}
	if _, err := m.Analyse(StartParams{ID: st.ID, Settings: Settings{Zones: []zone.Zone{line}}}); err != nil {
		t.Fatal(err)
	}
	wait(t, m, st.ID, StateDone)

	an.mu.Lock()
	spec := an.spec
	an.mu.Unlock()
	if !spec.Lab || spec.FPS != 10 || spec.Path == "" || spec.Filter == nil || len(spec.Filter.Zones) != 1 {
		t.Fatalf("spec: %+v", spec)
	}
	res, videoPath, err := m.Result(st.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(videoPath); err != nil {
		t.Fatalf("video: %v", err)
	}
	if len(res.Objects) != 2 || res.Objects[0].Pictures != 2 || res.Objects[0].Crossings[0].At != 1.5 {
		t.Fatalf("objects: %+v", res.Objects)
	}
	if c := res.Totals["car"]; c.In != 1 || c.Out != 0 {
		t.Fatalf("car totals: %+v", c)
	}
	if c := res.Totals["person"]; c.Pass != 1 {
		t.Fatalf("person totals: %+v", c)
	}
	if len(res.Lines) != 1 || res.Lines[0].Name != "Gate" || res.Lines[0].Totals["car"].In != 1 {
		t.Fatalf("lines: %+v", res.Lines)
	}
	if res.Timing.Frames != 30 || res.Timing.DetectMs != 8 {
		t.Fatalf("timing: %+v", res.Timing)
	}
	fr, err := m.Frames(st.ID, 1, 2)
	if err != nil || len(fr) != 11 || fr[0].T != 1 || fr[0].Tracks[0].Class != "car" {
		t.Fatalf("frames 1..2 s: %d %v", len(fr), err)
	}
	pic, err := m.Picture(st.ID, 1, 1)
	if err != nil || pic[2] != 2 {
		t.Fatalf("picture: %v %v", pic, err)
	}
	if _, err := m.Picture(st.ID, 1, 2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("picture out of range: %v", err)
	}
	if _, err := m.Picture(st.ID, 2, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("object without pictures: %v", err)
	}
	if got := notes(); len(got) == 0 || got[len(got)-1].State != StateDone {
		t.Fatalf("notifications end with done: %+v", got)
	}
	// Analysed again with other settings: the old result goes.
	again, err := m.Analyse(StartParams{ID: st.ID, Settings: Settings{Kinds: []string{"person"}}})
	if err != nil || again.Runs != 2 {
		t.Fatalf("again: %+v %v", again, err)
	}
	wait(t, m, st.ID, StateDone)
	res, _, _ = m.Result(st.ID)
	if res.Settings.FPS != 5 || len(res.Settings.Kinds) != 1 {
		t.Fatalf("second run settings: %+v", res.Settings)
	}
	// Close deletes the files.
	dir := filepath.Dir(videoPath)
	if err := m.Close(st.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("folder still there: %v", err)
	}
	if _, err := m.Status(st.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closed job: %v", err)
	}
}

// blockAnalyser runs until it is cancelled.
type blockAnalyser struct{ started chan struct{} }

func (b *blockAnalyser) Analyse(ctx context.Context, spec ai.ScanSpec, _ func(context.Context, io.Writer) error, emit func(proto.Message)) (time.Time, error) {
	close(b.started)
	<-ctx.Done()
	return time.Time{}, ctx.Err()
}

func TestStopRunKeepsVideo(t *testing.T) {
	m := New(Options{Dir: filepath.Join(t.TempDir(), "lab"), Media: &fakeMedia{}, Analyser: &blockAnalyser{started: make(chan struct{})}})
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	st := open(t, m, OpenParams{Path: video(t)})
	if _, err := m.Analyse(StartParams{ID: st.ID}); err != nil {
		t.Fatal(err)
	}
	<-m.o.Analyser.(*blockAnalyser).started
	if err := m.StopRun(st.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Status(st.ID)
	if got.State != StateReady || !got.Ready {
		t.Fatalf("after stop: %+v", got)
	}
	if _, err := m.Video(st.ID); err != nil {
		t.Fatalf("video gone: %v", err)
	}
	// Cancel on an idle job deletes it all.
	if err := m.Cancel(st.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = m.Status(st.ID)
	if got.State != StateCancelled || got.Ready {
		t.Fatalf("after cancel: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(m.o.Dir, st.ID)); !os.IsNotExist(err) {
		t.Fatal("files kept after cancel")
	}
}

func TestCancelDeletesFiles(t *testing.T) {
	media := &fakeMedia{block: make(chan struct{})}
	m, _, _ := newTestManager(t, media)
	st, err := m.Open(OpenParams{URL: "rtsp://user:pw@10.0.0.9/live", Seconds: 30})
	if err != nil {
		t.Fatal(err)
	}
	if st.State != StateCapturing || st.Source != "rtsp://10.0.0.9/live" {
		t.Fatalf("open: %+v", st)
	}
	// One at a time.
	if _, err := m.Open(OpenParams{Path: video(t)}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second job: %v", err)
	}
	if _, _, err := m.Result(st.ID); !errors.Is(err, ErrNotReady) {
		t.Fatalf("result while running: %v", err)
	}
	if err := m.Cancel(st.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Status(st.ID)
	if got.State != StateCancelled {
		t.Fatalf("state %q", got.State)
	}
	if _, err := os.Stat(filepath.Join(m.o.Dir, st.ID)); !os.IsNotExist(err) {
		t.Fatalf("files kept after cancel: %v", err)
	}
	// The slot is free again.
	if _, err := m.Open(OpenParams{Path: video(t)}); err != nil {
		t.Fatalf("after cancel: %v", err)
	}
}

func TestFailedJob(t *testing.T) {
	m, _, _ := newTestManager(t, &fakeMedia{err: errors.New("cannot read the video: Invalid data")})
	st, err := m.Open(OpenParams{Path: video(t)})
	if err != nil {
		t.Fatal(err)
	}
	got := wait(t, m, st.ID, StateFailed)
	if !strings.Contains(got.Error, "Invalid data") || got.Ready {
		t.Fatalf("failed: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(m.o.Dir, st.ID)); !os.IsNotExist(err) {
		t.Fatal("files kept after failure")
	}
}

func TestOpenRefuses(t *testing.T) {
	m, _, _ := newTestManager(t, &fakeMedia{})
	for name, p := range map[string]OpenParams{
		"exec source":   {URL: "exec:ffmpeg"},
		"echo source":   {URL: "echo:/bin/sh"},
		"no source":     {},
		"too long":      {Path: video(t), Seconds: MaxSeconds + 1},
		"negative":      {Path: video(t), StartSec: -1},
		"short stream":  {URL: "rtsp://10.0.0.1/x", Seconds: 2},
		"text file":     {Path: "/etc/hosts"},
		"relative path": {Path: "clip.mp4"},
	} {
		if _, err := m.Open(p); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: want ErrInvalid, got %v", name, err)
		}
	}
	st := open(t, m, OpenParams{Path: video(t)})
	if _, err := m.Analyse(StartParams{ID: st.ID, Settings: Settings{FPS: 99}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad fps: %v", err)
	}
	if _, err := m.Analyse(StartParams{ID: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown job: %v", err)
	}
}

func TestSweepAndStop(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	root := filepath.Join(t.TempDir(), "lab")
	// Leftovers of a previous session are deleted at Start.
	_ = os.MkdirAll(filepath.Join(root, "old"), 0o700)
	m := New(Options{Dir: root, Media: &fakeMedia{}, Analyser: &fakeAnalyser{}, Now: clock})
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "old")); !os.IsNotExist(err) {
		t.Fatal("leftover folder kept")
	}
	st := open(t, m, OpenParams{Path: video(t)})
	m.Sweep()
	if _, err := m.Status(st.ID); err != nil {
		t.Fatal("a fresh job must stay")
	}
	mu.Lock()
	now = now.Add(25 * time.Hour)
	mu.Unlock()
	m.Sweep()
	if _, err := m.Status(st.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("a job older than 24 h must go")
	}
	m.Stop()
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("lab folder kept after Stop")
	}
}

func TestParseInfo(t *testing.T) {
	s := `Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'file:x.mp4':
  Duration: 00:01:02.50, start: 0.000000, bitrate: 4000 kb/s
  Stream #0:0[0x1](und): Video: h264 (High) (avc1 / 0x31637661), yuv420p(tv, bt709, progressive), 1920x1080 [SAR 1:1 DAR 16:9], 3999 kb/s, 30 fps`
	in := parseInfo(s)
	if in.Duration != 62.5 || in.Codec != "h264" || in.Width != 1920 || in.Height != 1080 {
		t.Fatalf("%+v", in)
	}
	if l := lastLine("rtsp://admin:pw@10.0.0.2/x: Connection refused\n", nil); strings.Contains(l, "pw") || l != "Connection refused" {
		t.Fatalf("lastLine %q", l)
	}
}

// TestPrepareAV1: an AV1 video becomes H.264, which every webview plays.
func TestPrepareAV1(t *testing.T) {
	gen, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	ff := gen
	if p := os.Getenv("VNVR_TEST_FFMPEG"); p != "" {
		ff = p
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("no system H.264 encoder")
	}
	dir := t.TempDir()
	av1 := filepath.Join(dir, "in.mp4")
	if out, err := exec.Command(gen, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-t", "3",
		"-c:v", "libsvtav1", "-preset", "12", "-pix_fmt", "yuv420p", av1).CombinedOutput(); err != nil {
		t.Skipf("libsvtav1: %v %s", err, out)
	}
	out := filepath.Join(dir, "video.mp4")
	got, err := (&FFmpeg{Path: ff}).Prepare(context.Background(), Source{File: av1}, 1, 1.5, out, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Codec != "h264" || got.Width != 640 || got.Height != 360 || math.Abs(got.Duration-1.5) > 0.15 {
		t.Errorf("%+v", got)
	}
}
