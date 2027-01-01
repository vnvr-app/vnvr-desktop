package stream

// Compatibility mode: the last way to show a camera when the webview shows
// neither its video nor the converted one. ffmpeg decodes on the processor,
// no graphics hardware or driver involved, and the webview only gets pictures
// (JPEG), which every one of them can draw. No sound.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

const (
	// CompatMime is what such a stream says it is, instead of a video type.
	CompatMime = "image/jpeg"
	// compatOffer asks the source for video only.
	compatOffer   = "avc1.640029,avc1.64002A,avc1.640033,hvc1.1.6.L153.B0"
	compatFPS     = 8
	compatWidth   = 1280
	compatQuality = 75
	// MaxCompat is how many cameras are shown this way at once.
	MaxCompat = 9
)

// compatStart is how long ffmpeg has to give its first picture: some cameras
// send a picture that can be decoded on its own only every 10 to 25 seconds.
var compatStart = 30 * time.Second

// ErrCompat marks a failure of compatibility mode itself. The UI knows these
// words (VideoSurface.svelte).
var ErrCompat = errors.New("stream: compat")

// CompatAvailable reports whether cameras can be shown as pictures here. It
// needs no video encoder, only ffmpeg.
func (t *Transcoder) CompatAvailable() bool { return t != nil && t.ffmpeg != "" }

func compatArgs() []string {
	return []string{"-hide_banner", "-loglevel", "error", "-nostats", "-flags", "low_delay",
		"-probesize", "1000000", "-analyzeduration", "0", noRateGuess[0], noRateGuess[1],
		// Few threads: each one more holds another picture back.
		"-threads", "2", "-f", "mov", "-i", "pipe:0", "-map", "0:v:0", "-an",
		"-vf", fmt.Sprintf("fps=%d,scale=w='min(%d,iw)':h=-2,format=rgb24", compatFPS, compatWidth),
		"-c:v", "ppm", "-f", "image2pipe", "-flush_packets", "1", "pipe:1"}
}

type pictures struct {
	msgs   chan []byte // holds the newest picture only
	first  []byte
	cancel context.CancelFunc
	done   chan struct{}
	err    error // why it ended; set before msgs is closed
}

// OpenCompat opens a source and turns its video into JPEG pictures.
func (t *Transcoder) OpenCompat(ctx context.Context, open MSEOpener) (MSEStream, error) {
	if !t.CompatAvailable() {
		return nil, fmt.Errorf("%w: not possible on this computer", ErrCompat)
	}
	select {
	case t.pictureSlots <- struct{}{}:
	default:
		return nil, fmt.Errorf("%w: too many videos at once", ErrCompat)
	}
	release := sync.OnceFunc(func() { <-t.pictureSlots })
	src, err := open(ctx, compatOffer)
	if err != nil {
		release()
		return nil, err
	}
	p, err := t.startCompat(ctx, src)
	if err != nil {
		src.Close()
		release()
		if errors.Is(err, errNoPicture) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %w", ErrCompat, err)
	}
	// Close releases the source and the slot.
	go func() {
		<-p.done
		src.Close()
		release()
	}()
	return p, nil
}

func (t *Transcoder) startCompat(ctx context.Context, src MSEStream) (*pictures, error) {
	// The process outlives the opening call: only Close ends it.
	run, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(run, t.ffmpeg, compatArgs()...)
	configureCmd(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderr := &tail{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("stream: start ffmpeg: %w", err)
	}

	p := &pictures{msgs: make(chan []byte, 1), cancel: cancel, done: make(chan struct{})}
	fed := make(chan error, 1)
	// lost says why the source stopped giving, when that came first; given is
	// set once ffmpeg has a picture of it.
	var lost atomic.Pointer[error]
	var given atomic.Bool
	go func() {
		defer in.Close()
		for {
			b, err := src.Next(run)
			if err != nil && run.Err() == nil {
				gone := err
				lost.Store(&gone)
			}
			if err == nil {
				_, err = in.Write(b)
				if _, ok := child(b, "moof"); ok {
					given.Store(true)
				}
			}
			if err != nil {
				fed <- err
				return
			}
		}
	}()

	ready := make(chan error, 1)
	go func() {
		defer close(p.done)
		defer close(p.msgs)
		r := vision.NewPPMReader(out)
		var frame *vision.RGB
		started := false
		var err error
		for {
			if frame, err = r.Next(frame); err != nil {
				break
			}
			var b []byte
			if b, err = frame.JPEG(compatQuality, 0); err != nil {
				break
			}
			if !started {
				started, p.first = true, b
				ready <- nil
				continue
			}
			// A player that is behind gets the newest picture, not all of them.
			select {
			case <-p.msgs:
			default:
			}
			p.msgs <- b
		}
		if !started {
			ready <- err
		}
		ended := started && run.Err() == nil
		cancel()
		source := <-fed
		exit := cmd.Wait()
		if ended {
			if errors.Is(err, io.EOF) {
				err = source
			}
			p.err = fmt.Errorf("%w: the pictures ended: %v; ffmpeg: %v %s", ErrCompat, err, exit, stderr.last())
		}
	}()

	stop := func(err error) (*pictures, error) {
		cancel()
		<-p.done
		if gone := lost.Load(); gone != nil {
			return nil, fmt.Errorf("%w: %w", errNoPicture, *gone)
		}
		if !given.Load() && ctx.Err() == nil {
			return nil, fmt.Errorf("%w: %w", errNoPicture, err)
		}
		if line := stderr.last(); line != "" {
			err = fmt.Errorf("stream: ffmpeg: %s", line)
		}
		return nil, err
	}
	select {
	case err := <-ready:
		if err != nil {
			return stop(fmt.Errorf("stream: ffmpeg gave no picture: %w", err))
		}
	case <-ctx.Done():
		return stop(ctx.Err())
	case <-time.After(compatStart):
		return stop(errors.New("stream: ffmpeg gave no picture in time"))
	}
	return p, nil
}

func (p *pictures) Mime() string { return CompatMime }

func (p *pictures) Next(ctx context.Context) ([]byte, error) {
	if b := p.first; b != nil {
		p.first = nil
		return b, nil
	}
	select {
	case b, ok := <-p.msgs:
		if !ok {
			if p.err != nil {
				return nil, p.err
			}
			return nil, fmt.Errorf("%w: the pictures ended", ErrCompat)
		}
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *pictures) Close() {
	p.cancel()
	<-p.done
}
