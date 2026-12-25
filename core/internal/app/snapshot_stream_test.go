package app_test

import (
	"bytes"
	"context"
	"image/jpeg"
	"io"
	"os"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// clipStreams records a real short video instead of the fake bytes.
type clipStreams struct{ *fakes.Manager }

func (c clipStreams) Record(_ context.Context, _ string, w io.Writer) (int64, error) {
	b, err := os.ReadFile("testdata/clip.mp4")
	if err != nil {
		return 0, err
	}
	n, err := w.Write(b)
	return int64(n), err
}

func TestSnapshotFromVideo(t *testing.T) {
	ffmpeg, err := pipeline.FindFFmpeg()
	if err != nil {
		t.Skip("no ffmpeg")
	}
	e := newEnv(t, func(d *app.Deps) { d.Streams = clipStreams{d.Streams.(*fakes.Manager)} })
	e.app.SetFFmpeg(ffmpeg)
	c := e.connect()
	d := e.addHik(c)
	e.hik.NoSnapshot = true

	var snap rpc.SnapshotResult
	if err := call(c, rpc.MethodSnapshotGet, rpc.SnapshotParams{DeviceID: d.ID, Channel: 1}, &snap); err != nil {
		t.Fatalf("%v\n%s", err, e.logs.String())
	}
	img, err := jpeg.Decode(bytes.NewReader(snap.Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); snap.Mime != "image/jpeg" || b.Dx() != 320 || b.Dy() != 240 {
		t.Fatalf("%s %v", snap.Mime, b)
	}
}
