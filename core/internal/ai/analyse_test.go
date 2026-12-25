package ai

import (
	"bufio"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// A recording scan starts the sidecar though no channel has AI on, stamps
// what it finds with the recording's time and stops at the end.
func TestAnalyseRecording(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	t.Setenv("VNVR_AI_FAKE_SIDECAR", "1")
	m := New(Options{Binary: os.Args[0], Store: st, Streams: &fakeStreams{}, Format: "ppm", Backoff: 50 * time.Millisecond})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()

	start := time.Date(2026, 3, 1, 22, 0, 0, 0, time.UTC)
	// 2 frames per recorded second at speed 4: FPS 8 on the wire. A person
	// is there from frame 4 to 15 (2 s to 8 s); the video runs on past the
	// 20 s end.
	feed := func(ctx context.Context, w io.Writer) error {
		bw := bufio.NewWriter(w)
		for i := 0; i < 80; i++ {
			var objs []aitest.Object
			if i >= 4 && i < 16 {
				objs = append(objs, aitest.Object{Box: vision.Box{X1: 100, Y1: 40, X2: 130, Y2: 200}, Level: 240})
			}
			if err := vision.WritePPM(bw, aitest.Frame(320, 240, objs...)); err != nil {
				return err
			}
		}
		return bw.Flush()
	}
	var got []proto.Message
	reached, err := m.Analyse(ctx, ScanSpec{Label: "t", Start: start, End: start.Add(20 * time.Second), Speed: 4, FPS: 2}, feed, func(msg proto.Message) { got = append(got, msg) })
	if err != nil {
		t.Fatal(err)
	}
	if !reached.Equal(start.Add(19500 * time.Millisecond)) {
		t.Fatalf("reached %v", reached.Sub(start))
	}
	var s, e *proto.Message
	for i := range got {
		switch got[i].Type {
		case proto.TypeStart:
			s = &got[i]
		case proto.TypeEnd:
			e = &got[i]
		}
	}
	if s == nil || e == nil || s.Kind != "person" || !s.Start.Equal(start.Add(2*time.Second)) || e.End.Before(start.Add(7*time.Second)) || e.End.After(start.Add(9*time.Second)) {
		t.Fatalf("messages %+v", got)
	}
	// The sidecar goes away once nothing needs it.
	deadline := time.Now().Add(10 * time.Second)
	for m.Status().Running && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if m.Status().Running {
		t.Fatal("sidecar still running")
	}
}
