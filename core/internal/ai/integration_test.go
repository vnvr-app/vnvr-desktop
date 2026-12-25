package ai

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// go2rtcStreams is the app's path in miniature: a stream added to a real
// go2rtc and read back through /api/stream.mp4.
type go2rtcStreams struct {
	s   *stream.Sidecar
	src string
}

func (g go2rtcStreams) Acquire(ctx context.Context, deviceID string, channel int) (string, func(), error) {
	name := fmt.Sprintf("d%sc%ds", deviceID, channel)
	if err := g.s.Ensure(ctx, name, g.src); err != nil {
		return "", nil, err
	}
	return name, func() {}, nil
}

func (g go2rtcStreams) Record(ctx context.Context, name string, w io.Writer) (int64, error) {
	return g.s.Record(ctx, name, w)
}

// TestIntegrationGo2rtcToSidecar runs the whole chain with real programs: a
// video file served as live MPEG-TS over HTTP, go2rtc pulling it, the
// manager streaming go2rtc's fragmented MP4 to a real vnvr-ai (ffmpeg,
// ONNX Runtime, YOLOX), and events landing in the store. It needs
// VNVR_AI_BIN (a built vnvr-ai that finds its models and runtime),
// VNVR_AI_TEST_VIDEO (people walking; not in the repository; H.264, or H.265
// with VNVR_AI_TEST_H265=1), ffmpeg and
// go2rtc (scripts/fetch-go2rtc).
func TestIntegrationGo2rtcToSidecar(t *testing.T) {
	bin, video := os.Getenv("VNVR_AI_BIN"), os.Getenv("VNVR_AI_TEST_VIDEO")
	ff, ffErr := exec.LookPath("ffmpeg")
	g2r := stream.DefaultBinary()
	if bin == "" || video == "" || ffErr != nil || g2r == "" {
		t.Skip("set VNVR_AI_BIN and VNVR_AI_TEST_VIDEO; needs ffmpeg and go2rtc")
	}
	bsf := "h264_mp4toannexb"
	if os.Getenv("VNVR_AI_TEST_H265") == "1" {
		bsf = "hevc_mp4toannexb"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// The "camera": the file looped at its own speed as MPEG-TS.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		cmd := exec.CommandContext(r.Context(), ff, "-hide_banner", "-loglevel", "error", "-re", "-stream_loop", "-1",
			"-i", video, "-an", "-c:v", "copy", "-bsf:v", bsf, "-f", "mpegts", "pipe:1")
		cmd.Stdout = w
		_ = cmd.Run()
	})}
	go hs.Serve(ln)
	defer hs.Close()

	side := stream.NewSidecar(stream.Options{Binary: g2r})
	if err := side.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer side.Stop()

	dir := t.TempDir()
	st, err := store.OpenSQLite(ctx, filepath.Join(dir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	dev := model.Device{ID: "itest2", Host: "127.0.0.1", Channels: []model.Channel{{Index: 1}}}
	_ = st.PutDevice(ctx, dev)
	_ = PutSettings(ctx, st, dev.ID, 1, ChannelSettings{Enabled: true})

	events := make(chan model.Event, 16)
	m := New(Options{Binary: bin, Store: st, Streams: go2rtcStreams{side, "http://" + ln.Addr().String() + "/live.ts"},
		EventDir: filepath.Join(dir, "events"), Notify: func(e model.Event) { events <- e }})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	select {
	case e := <-events:
		if e.Source != model.SourceAI || e.Kind != model.EventPerson || !e.Snapshot {
			t.Fatalf("event %+v", e)
		}
		if _, err := os.Stat(filepath.Join(dir, "events", fmt.Sprintf("%d.jpg", e.ID))); err != nil {
			t.Fatal(err)
		}
		t.Logf("person event %d after %v, provider %s", e.ID, time.Since(e.Start).Round(time.Millisecond), m.Status().Provider)
	case <-ctx.Done():
		t.Fatalf("no event; status %+v", m.Status())
	}
}
