package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// frameTimeout bounds opening a stream and decoding its first picture; a
// vendor P2P connection takes several seconds.
const frameTimeout = 20 * time.Second

// SetFFmpeg is the ffmpeg that takes a still picture from a camera's video
// ("" : none). Call it before the server starts serving.
func (a *App) SetFFmpeg(path string) { a.ffmpeg = path }

// streamPicture is a JPEG of the channel's video as it is now, for a camera
// that gives no snapshot of its own (vendor P2P, a plain RTSP address). It
// is the sub stream, the one Live and VNVR AI look at.
func (a *App) streamPicture(ctx context.Context, deviceID string, channel int) ([]byte, error) {
	if a.ffmpeg == "" {
		return nil, errors.New("no ffmpeg")
	}
	ctx, cancel := context.WithTimeout(ctx, frameTimeout)
	defer cancel()
	name, release, err := a.acquireStream(ctx, deviceID, channel, model.StreamSub)
	if err != nil {
		return nil, err
	}
	defer release()
	pr, pw := io.Pipe()
	recording := make(chan struct{})
	go func() {
		defer close(recording)
		_, err := aiStreams{a}.Record(ctx, name, pw)
		_ = pw.CloseWithError(err)
	}()
	defer func() {
		cancel()
		_ = pr.Close()
		<-recording
	}()
	frames, err := pipeline.DecodeSize(ctx, a.ffmpeg, pr, 5, "", 1920)
	if err != nil {
		return nil, err
	}
	select {
	case img, ok := <-frames.C:
		if !ok {
			return nil, errors.New("the video gave no picture")
		}
		return encodeRGB(img)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func encodeRGB(img *vision.RGB) ([]byte, error) {
	out := image.NewRGBA(image.Rect(0, 0, img.W, img.H))
	for y := 0; y < img.H; y++ {
		for x := 0; x < img.W; x++ {
			i := (y*img.W + x) * 3
			out.SetRGBA(x, y, color.RGBA{R: img.Pix[i], G: img.Pix[i+1], B: img.Pix[i+2], A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, out, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
