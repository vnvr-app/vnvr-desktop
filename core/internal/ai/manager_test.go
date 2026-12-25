package ai

import (
	"bufio"
	"context"
	"fmt"
	"image/jpeg"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/server"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// The test binary doubles as a fake vnvr-ai: same server and pipeline, a
// detector that finds bright rectangles, raw PPM input instead of ffmpeg.
func TestMain(m *testing.M) {
	if os.Getenv("VNVR_AI_FAKE_SIDECAR") == "1" {
		fakeSidecar()
		return
	}
	os.Exit(m.Run())
}

func fakeSidecar() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(2)
	}
	fmt.Printf("listening %s\n", ln.Addr())
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		cancel()
	}()
	eng := &pipeline.Engine{NewDetector: func() pipeline.Detector { return aitest.Detector{} }, StatsEvery: -1}
	srv := &server.Server{Token: os.Getenv(proto.TokenEnv), Engine: eng, Provider: "cpu", Model: "fake"}
	_ = srv.Serve(ctx, ln)
}

// fakeStreams plays a synthetic scene as PPM frames: a person walks for 4 s
// (20 frames at 5 fps), then 12 s of empty street, then the stream stays
// open without frames like a quiet live stream.
type fakeStreams struct {
	mu       sync.Mutex
	acquired int
	released int
	recEnded chan struct{}
}

func (f *fakeStreams) Acquire(ctx context.Context, deviceID string, channel int) (string, func(), error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acquired++
	name := fmt.Sprintf("d%sc%ds", deviceID, channel)
	return name, func() {
		f.mu.Lock()
		f.released++
		f.mu.Unlock()
	}, nil
}

func (f *fakeStreams) Record(ctx context.Context, name string, w io.Writer) (int64, error) {
	defer func() {
		select {
		case f.recEnded <- struct{}{}:
		default:
		}
	}()
	bw := bufio.NewWriter(w)
	for i := 0; i < 80; i++ {
		var objs []aitest.Object
		if i < 20 {
			x := float32(20 + i*8)
			objs = append(objs, aitest.Object{Box: vision.Box{X1: x, Y1: 40, X2: x + 40, Y2: 200}, Level: 240})
		}
		if err := vision.WritePPM(bw, aitest.Frame(320, 240, objs...)); err != nil {
			return 0, err
		}
	}
	if err := bw.Flush(); err != nil {
		return 0, err
	}
	<-ctx.Done()
	return 0, nil
}

func TestManagerStoresAIEvents(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := store.OpenSQLite(ctx, filepath.Join(dir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dev := model.Device{ID: "abc234", Host: "10.0.0.1", Info: model.DeviceInfo{Vendor: model.VendorDahua},
		Channels: []model.Channel{{Index: 1}, {Index: 2}}}
	if err := st.PutDevice(ctx, dev); err != nil {
		t.Fatal(err)
	}
	if cs, _ := GetSettings(ctx, st, dev.ID, 1); cs.Enabled {
		t.Fatal("AI must be off by default")
	}
	if err := PutSettings(ctx, st, dev.ID, 1, ChannelSettings{Enabled: true}); err != nil {
		t.Fatal(err)
	}

	events := make(chan model.Event, 16)
	fs := &fakeStreams{recEnded: make(chan struct{}, 1)}
	t.Setenv("VNVR_AI_FAKE_SIDECAR", "1")
	m := New(Options{Binary: os.Args[0], Store: st, Streams: fs, EventDir: filepath.Join(dir, "events"),
		Notify: func(e model.Event) { events <- e }, Format: "ppm", Clock: "media", Backoff: 50 * time.Millisecond})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()

	next := func() model.Event {
		t.Helper()
		select {
		case e := <-events:
			return e
		case <-time.After(20 * time.Second):
			t.Fatal("no event")
		}
		return model.Event{}
	}
	start := next()
	if start.Source != model.SourceAI || start.Kind != model.EventPerson || start.Raw != "person" ||
		start.DeviceID != dev.ID || start.Channel != 1 || !start.End.IsZero() || !start.Snapshot || start.ID == 0 {
		t.Fatalf("start event %+v", start)
	}
	end := next()
	if end.ID != start.ID || end.End.IsZero() || !end.End.After(end.Start) || !end.Snapshot {
		t.Fatalf("end event %+v", end)
	}
	if d := end.End.Sub(end.Start); d < 3*time.Second || d > 5*time.Second {
		t.Fatalf("appearance lasted %v, want ~3.8 s", d)
	}
	stored, err := st.GetEvent(ctx, start.ID)
	if err != nil || !stored.Snapshot || stored.Source != model.SourceAI || stored.End.IsZero() {
		t.Fatalf("stored %+v %v", stored, err)
	}
	f, err := os.Open(filepath.Join(dir, "events", fmt.Sprintf("%d.jpg", start.ID)))
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(f)
	f.Close()
	if err != nil || img.Bounds().Dx() != 320 {
		t.Fatalf("picture: %v %v", err, img)
	}
	if st := m.Status(); !st.Running || st.Provider != "cpu" || st.Model != "fake" {
		t.Fatalf("status %+v", st)
	}

	// Turning the channel off stops its video and, as no channel is left,
	// the sidecar.
	if err := PutSettings(ctx, st, dev.ID, 1, ChannelSettings{Enabled: false}); err != nil {
		t.Fatal(err)
	}
	m.Changed()
	select {
	case <-fs.recEnded:
	case <-time.After(10 * time.Second):
		t.Fatal("video not stopped")
	}
	deadline := time.Now().Add(10 * time.Second)
	for m.Status().Running {
		if time.Now().After(deadline) {
			t.Fatal("sidecar still running with no channel on")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if fs.acquired != fs.released || fs.acquired == 0 {
		t.Fatalf("streams acquired %d released %d", fs.acquired, fs.released)
	}
}

func TestManagerWithoutBinary(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_ = st.PutDevice(ctx, model.Device{ID: "abc234", Host: "h", Channels: []model.Channel{{Index: 1}}})
	_ = PutSettings(ctx, st, "abc234", 1, ChannelSettings{Enabled: true})
	m := New(Options{Store: st, Streams: &fakeStreams{}, Reconcile: 50 * time.Millisecond})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	deadline := time.Now().Add(5 * time.Second)
	for m.Status().Error == "" {
		if time.Now().After(deadline) {
			t.Fatal("no error status without a binary")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
