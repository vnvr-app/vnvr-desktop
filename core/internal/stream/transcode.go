package stream

// H.265 turned into H.264 with the bundled ffmpeg, for a webview that cannot
// decode H.265 (many Windows computers). The source's fMP4 goes into ffmpeg
// and comes out as fMP4 again, in the same messages the player already takes.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	// transcodeOffer is asked of the source: its H.265 as it is, and any sound.
	transcodeOffer = "hvc1.1.6.L153.B0,mp4a.40.2,mp4a.40.5,flac,opus"
	// MaxTranscodes is how many videos are converted at once: each one costs a
	// good part of a processor core.
	MaxTranscodes = 4
	// maxMP4Box bounds one box of ffmpeg's output.
	maxMP4Box = 32 << 20
)

// startTimeout is how long ffmpeg has to give its first picture.
const startTimeout = 12 * time.Second

// ErrConvert marks a failure of the conversion itself, not of the source. The
// UI knows these words (VideoSurface.svelte) and then shows the SD stream.
var ErrConvert = errors.New("stream: convert")

// ErrBusy is returned when MaxTranscodes videos are being converted.
var ErrBusy = fmt.Errorf("%w: too many videos at once", ErrConvert)

// Transcoder converts H.265 streams to H.264.
type Transcoder struct {
	ffmpeg  string
	log     *slog.Logger
	encoder []string // nil: this system has no H.264 encoder we ship
	hwaccel []string
	slots   chan struct{}
}

// NewTranscoder uses the ffmpeg at path ("" turns converting off).
func NewTranscoder(path string, log *slog.Logger) *Transcoder {
	t := &Transcoder{ffmpeg: path, log: log, slots: make(chan struct{}, MaxTranscodes)}
	switch runtime.GOOS {
	case "windows":
		// Media Foundation: the H.264 encoder that comes with Windows.
		t.encoder = []string{"-c:v", "h264_mf"}
		t.hwaccel = []string{"-hwaccel", "d3d11va"}
	case "darwin":
		t.encoder = []string{"-c:v", "h264_videotoolbox", "-realtime", "1"}
		t.hwaccel = []string{"-hwaccel", "videotoolbox"}
	}
	return t
}

// Available reports whether videos can be converted here.
func (t *Transcoder) Available() bool { return t != nil && t.ffmpeg != "" && t.encoder != nil }

// Open opens a source and converts its H.265 video to H.264. A source that is
// not H.265 is returned as it is. The graphics hardware decodes if it can; if
// not, the source is opened again and the processor does.
func (t *Transcoder) Open(ctx context.Context, open MSEOpener) (MSEStream, error) {
	if !t.Available() {
		return nil, fmt.Errorf("%w: not possible on this computer", ErrConvert)
	}
	select {
	case t.slots <- struct{}{}:
	default:
		return nil, ErrBusy
	}
	release := sync.OnceFunc(func() { <-t.slots })
	var err error
	for _, hw := range [][]string{t.hwaccel, nil} {
		var src MSEStream
		if src, err = open(ctx, transcodeOffer); err != nil {
			break
		}
		if !strings.Contains(src.Mime(), "hvc1") && !strings.Contains(src.Mime(), "hev1") {
			release()
			return src, nil
		}
		var out *converted
		if out, err = t.start(ctx, src, hw, release); err == nil {
			return out, nil
		}
		src.Close()
		err = fmt.Errorf("%w: %w", ErrConvert, err)
		if ctx.Err() != nil {
			break
		}
		t.log.Warn("video conversion did not start", "hardware", hw != nil, "err", err)
	}
	release()
	return nil, err
}

// args is the whole ffmpeg command: live, no B-frames, a keyframe every 30
// pictures, at most 1920 wide, no sound (it is joined back, mp4join.go). The source's timestamps
// are kept: MSE ignores edit lists, so shifted tracks would not overlap.
func (t *Transcoder) args(hw []string) []string {
	a := []string{"-hide_banner", "-loglevel", "error", "-flags", "low_delay", "-probesize", "1000000", "-analyzeduration", "0", "-copyts"}
	a = append(a, hw...)
	a = append(a, "-f", "mov", "-i", "pipe:0", "-map", "0:v:0", "-an",
		"-vf", "scale=w='min(1920,iw)':h=-2,format=nv12")
	a = append(a, t.encoder...)
	return append(a, "-b:v", "4M", "-g", "30", "-bf", "0", "-fps_mode", "passthrough", "-bsf:v", "extract_extradata",
		"-f", "mp4", "-movflags", "frag_every_frame+empty_moov+delay_moov+default_base_moof+frag_discont", "-use_editlist", "0", "-flush_packets", "1", "pipe:1")
}

// converted is the H.264 stream that comes out of ffmpeg.
type converted struct {
	mime   string
	msgs   chan []byte
	first  []byte
	cancel context.CancelFunc
	done   chan struct{}
}

func (t *Transcoder) start(ctx context.Context, src MSEStream, hw []string, release func()) (*converted, error) {
	// The source's first message is its init segment.
	init, err := src.Next(ctx)
	if err != nil {
		return nil, fmt.Errorf("stream: no video from the source: %w", err)
	}
	audio := soundOf(init)
	// The process outlives the opening call: only Close ends it.
	run, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(run, t.ffmpeg, t.args(hw)...)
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

	c := &converted{msgs: make(chan []byte, 8), cancel: cancel, done: make(chan struct{})}
	// started is closed once the converted init segment is there; sound that
	// comes before it is dropped.
	started := make(chan struct{})
	fed := make(chan struct{})
	go func() {
		defer close(fed)
		defer in.Close()
		for b := init; ; {
			if audio != nil {
				var sound []byte
				b, sound = audio.split(b)
				select {
				case <-started:
					if len(sound) > 0 {
						select {
						case c.msgs <- sound:
						case <-run.Done():
						}
					}
				default:
				}
			}
			if _, err := in.Write(b); err != nil {
				return
			}
			if b, err = src.Next(run); err != nil {
				return
			}
		}
	}()

	ready := make(chan error, 1)
	go func() {
		defer close(c.done)
		defer close(c.msgs)
		head, err := readUntil(out, "moov")
		if err == nil {
			source := src.Mime()
			if audio == nil {
				source = ""
			}
			c.mime, err = h264Mime(head, source)
		}
		if err == nil && audio != nil {
			head, err = audio.join(head)
		}
		if err == nil {
			c.first = head
			close(started)
		}
		ready <- err
		for err == nil {
			var msg []byte
			if msg, err = readUntil(out, "mdat"); err == nil {
				select {
				case c.msgs <- msg:
				case <-run.Done():
					err = run.Err()
				}
			}
		}
		cancel()
		<-fed
		_ = cmd.Wait()
	}()

	stop := func(err error) (*converted, error) {
		cancel()
		// The source is closed by the caller; its Next has ended with run.
		<-c.done
		if line := stderr.last(); line != "" {
			err = fmt.Errorf("stream: ffmpeg: %s", line)
		}
		return nil, err
	}
	select {
	case err := <-ready:
		if err != nil {
			return stop(fmt.Errorf("stream: ffmpeg gave no video: %w", err))
		}
	case <-ctx.Done():
		return stop(ctx.Err())
	case <-time.After(startTimeout):
		return stop(errors.New("stream: ffmpeg gave no video in time"))
	}
	// Close releases the source and the slot.
	go func() {
		<-c.done
		src.Close()
		release()
	}()
	return c, nil
}

func (c *converted) Mime() string { return c.mime }

func (c *converted) Next(ctx context.Context) ([]byte, error) {
	if b := c.first; b != nil {
		c.first = nil
		return b, nil
	}
	select {
	case b, ok := <-c.msgs:
		if !ok {
			return nil, errors.New("stream: the converted video ended")
		}
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *converted) Close() {
	c.cancel()
	<-c.done
}

// readUntil reads whole MP4 boxes up to and including the one named last.
func readUntil(r io.Reader, last string) ([]byte, error) {
	var all []byte
	for {
		var h [8]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return nil, err
		}
		size := binary.BigEndian.Uint32(h[:4])
		if size < 8 || size > maxMP4Box || len(all) > maxMP4Box {
			return nil, errors.New("stream: unreadable video from ffmpeg")
		}
		at := len(all)
		all = append(all, make([]byte, size)...)
		copy(all[at:], h[:])
		if _, err := io.ReadFull(r, all[at+8:]); err != nil {
			return nil, err
		}
		if string(h[4:]) == last {
			return all, nil
		}
	}
}

// h264Mime is the MSE type of the converted video: the profile and level from
// its init segment, and the source's sound.
func h264Mime(init []byte, source string) (string, error) {
	i := bytes.Index(init, []byte("avcC"))
	if i < 0 || i+8 > len(init) {
		return "", errors.New("stream: no H.264 video in the converted stream")
	}
	codecs := []string{fmt.Sprintf("avc1.%02X%02X%02X", init[i+5], init[i+6], init[i+7])}
	if _, list, ok := strings.Cut(source, `codecs="`); ok {
		for _, c := range strings.Split(strings.TrimSuffix(list, `"`), ",") {
			if c = strings.TrimSpace(c); c != "" && !strings.HasPrefix(c, "hvc1") && !strings.HasPrefix(c, "hev1") {
				codecs = append(codecs, c)
			}
		}
	}
	return `video/mp4; codecs="` + strings.Join(codecs, ",") + `"`, nil
}

// tail keeps the end of what ffmpeg says, for the error.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	t.b = t.b[max(0, len(t.b)-2048):]
	return len(p), nil
}

func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	return firstLine([]byte(lines[len(lines)-1]))
}
