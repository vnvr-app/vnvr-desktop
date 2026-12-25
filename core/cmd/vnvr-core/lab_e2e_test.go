package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/lab"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// TestLabEndToEnd runs a real video through the AI video lab of the real
// core, with the real vnvr-ai sidecar and detector. It needs them, so it
// runs only when asked:
//
//	VNVR_LAB_E2E=1 VNVR_AI=/path/to/vnvr-ai VNVR_LAB_VIDEO=clip.mp4 \
//	  [VNVR_LAB_FILTER=settings.json] [VNVR_LAB_OUT=dir] go test ./cmd/vnvr-core -run LabEndToEnd -v
//
// VNVR_AI must sit next to the models, ONNX Runtime and ffmpeg (as in a
// release). VNVR_LAB_OUT receives result.json, frames.json, first.jpg,
// pics/ and video.mp4: with VNVR_LAB_OUT=core/third_party/samples/lab the UI
// dev server shows that real run in the mock (ui/vite.config.ts).
func TestLabEndToEnd(t *testing.T) {
	if os.Getenv("VNVR_LAB_E2E") == "" {
		t.Skip("set VNVR_LAB_E2E=1, VNVR_AI and VNVR_LAB_VIDEO")
	}
	video, err := filepath.Abs(os.Getenv("VNVR_LAB_VIDEO"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ready := make(chan struct{})
	c := config{DataDir: dir, Fake: true, AI: os.Getenv("VNVR_AI"), PipeName: fmt.Sprintf("vnvr-core-lab-%d", time.Now().UnixNano()),
		ready: func() { close(ready) }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, c, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("run: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("not ready")
	}
	icfg := ipc.Config{DataDir: dir, PipeName: c.PipeName}
	tok, _ := ipc.ReadToken(icfg)
	conn, err := ipc.Dial(ctx, icfg)
	if err != nil {
		t.Fatal(err)
	}
	tap := &progressTap{}
	cl := rpc.NewClient(conn, tap)
	go func() {
		for range cl.Notifications {
		}
	}()
	defer cl.Close()
	call := func(m string, p, r any) error {
		cctx, ccancel := context.WithTimeout(ctx, 60*time.Second)
		defer ccancel()
		return cl.Call(cctx, m, p, r)
	}
	if err := call(rpc.MethodHello, rpc.HelloParams{Proto: 1, Client: "lab-e2e", Token: tok}, nil); err != nil {
		t.Fatal(err)
	}
	var st lab.Status
	if err := call(rpc.MethodAILabOpen, lab.OpenParams{Path: video}, &st); err != nil {
		t.Fatal(err)
	}
	waitFor := func(want string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Minute)
		for st.State != want {
			if st.State == lab.StateFailed || st.State == lab.StateCancelled {
				t.Fatalf("job %s: %s", st.State, st.Error)
			}
			if time.Now().After(deadline) {
				t.Fatal("too slow")
			}
			time.Sleep(300 * time.Millisecond)
			if err := call(rpc.MethodAILabStatus, rpc.AILabJobParams{ID: st.ID}, &st); err != nil {
				t.Fatal(err)
			}
		}
	}
	waitFor(lab.StateReady)
	var pv struct {
		Data     []byte `json:"data"`
		VideoURL string `json:"videoUrl"`
	}
	if err := call(rpc.MethodAILabPreview, rpc.AILabJobParams{ID: st.ID}, &pv); err != nil || len(pv.Data) == 0 {
		t.Fatalf("preview: %v", err)
	}
	t.Logf("ready: %+v, first frame %d bytes", *st.Info, len(pv.Data))

	params := map[string]any{}
	if f := os.Getenv("VNVR_LAB_FILTER"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &params); err != nil {
			t.Fatal(err)
		}
	}
	params["id"] = st.ID
	if err := call(rpc.MethodAILabStart, params, &st); err != nil {
		t.Fatal(err)
	}
	waitFor(lab.StateDone)
	notes := tap.count()
	var res json.RawMessage
	if err := call(rpc.MethodAILabResult, rpc.AILabJobParams{ID: st.ID}, &res); err != nil {
		t.Fatal(err)
	}
	var r lab.Result
	_ = json.Unmarshal(res, &r)
	t.Logf("%d notifications; %d frames, %d objects, detect %.1f ms, %.1f ms/frame (%s %s); totals %+v",
		notes, r.Timing.Frames, len(r.Objects), r.Timing.DetectMs, r.Timing.PerFrameMs, r.Timing.Provider, r.Timing.Model, r.Totals)
	t.Logf("timing %+v", r.Timing)
	if r.Timing.Frames == 0 || len(r.Objects) == 0 {
		t.Fatal("nothing found")
	}
	var fr struct {
		Frames []lab.Frame `json:"frames"`
	}
	if err := call(rpc.MethodAILabFrames, rpc.AILabFramesParams{ID: st.ID}, &fr); err != nil || len(fr.Frames) != r.Timing.Frames {
		t.Fatalf("frames %d %v", len(fr.Frames), err)
	}
	pics := 0
	if out := os.Getenv("VNVR_LAB_OUT"); out != "" {
		_ = os.MkdirAll(filepath.Join(out, "pics"), 0o755)
		_ = os.WriteFile(filepath.Join(out, "result.json"), res, 0o644)
		b, _ := json.Marshal(fr.Frames)
		_ = os.WriteFile(filepath.Join(out, "frames.json"), b, 0o644)
		_ = os.WriteFile(filepath.Join(out, "first.jpg"), pv.Data, 0o644)
		// The whole file was analysed from 0 s: the original plays the same.
		if v, err := os.ReadFile(video); err == nil {
			_ = os.WriteFile(filepath.Join(out, "video.mp4"), v, 0o644)
		}
		for _, o := range r.Objects {
			for n := range o.Pictures {
				var pic rpc.SnapshotResult
				if err := call(rpc.MethodAILabPicture, rpc.AILabPictureParams{ID: st.ID, Object: o.ID, N: n}, &pic); err != nil {
					t.Fatal(err)
				}
				_ = os.WriteFile(filepath.Join(out, "pics", fmt.Sprintf("%d-%d.jpg", o.ID, n)), pic.Data, 0o644)
				pics++
			}
		}
	}
	t.Logf("%d pictures saved", pics)
	if err := call(rpc.MethodAILabClose, rpc.AILabJobParams{ID: st.ID}, nil); err != nil {
		t.Fatal(err)
	}
}

// progressTap counts ai.lab.progress notifications in what the client reads.
type progressTap struct {
	mu sync.Mutex
	n  int
}

func (p *progressTap) Write(b []byte) (int, error) {
	p.mu.Lock()
	p.n += bytes.Count(b, []byte(rpc.NotifyAILabProgress))
	p.mu.Unlock()
	return len(b), nil
}

func (p *progressTap) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.n
}
