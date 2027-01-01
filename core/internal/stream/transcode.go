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
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/mediaclock"
)

const (
	// transcodeOffer is asked of the source: its H.265 as it is, and any sound.
	transcodeOffer = "hvc1.1.6.L153.B0,mp4a.40.2,mp4a.40.5,flac,opus"
	// repairOffer is asked of a source whose H.264 a webview cannot decode.
	repairOffer = "avc1.640029,avc1.64002A,avc1.640033,mp4a.40.2,mp4a.40.5,flac,opus"
	// MaxTranscodes is how many videos are converted at once: each one costs a
	// good part of a processor core.
	MaxTranscodes = 4
	// maxMP4Box bounds one box of ffmpeg's output.
	maxMP4Box = 32 << 20
)

// The ways to repair H.264 that does not play (Transcoder.Open).
const (
	RepairPack     = 1
	RepairPictures = 2
)

var (
	// sourceTimeout is how long the source has to give its first picture: some
	// cameras send one that can be decoded on its own only every 10 to 25 seconds.
	sourceTimeout = 30 * time.Second
	// startTimeout is how long ffmpeg has, from then on, to give its own.
	startTimeout = 12 * time.Second
)

// errNoPicture: the source sent nothing to convert, or stopped before there was
// a picture. Another decoder would have nothing either, and it says nothing
// about this computer: never an ErrConvert or ErrCompat.
var errNoPicture = errors.New("stream: the source gave no picture")

// errStalled: ffmpeg had pictures and gave none back.
var errStalled = errors.New("stream: ffmpeg gave no video in time")

// maxStalls is how often the graphics hardware may keep a video waiting in
// vain before it is left out: each time costs the user startTimeout.
const maxStalls = 2

// ErrConvert marks a failure of the conversion itself, not of the source. The
// UI knows these words (VideoSurface.svelte) and then shows the SD stream.
var ErrConvert = errors.New("stream: convert")

// ErrBusy is returned when MaxTranscodes videos are being converted. The
// UI knows these words too.
var ErrBusy = fmt.Errorf("%w: too many videos at once", ErrConvert)

// Transcoder converts H.265 streams to H.264.
type Transcoder struct {
	ffmpeg  string
	log     *slog.Logger
	encoder []string // nil: this system has no H.264 encoder we ship
	hwaccel []string
	slots   chan struct{}
	// pictureSlots are those of compatibility mode (compat.go).
	pictureSlots chan struct{}
	// stalls counts the videos the graphics hardware gave nothing for and the
	// processor did.
	stalls atomic.Int32
}

// NewTranscoder uses the ffmpeg at path ("" turns converting off).
func NewTranscoder(path string, log *slog.Logger) *Transcoder {
	t := &Transcoder{ffmpeg: path, log: log, slots: make(chan struct{}, MaxTranscodes), pictureSlots: make(chan struct{}, MaxCompat)}
	switch runtime.GOOS {
	case "windows":
		// Media Foundation: the H.264 encoder that comes with Windows.
		// low_delay here is for the encoder: without it Media Foundation
		// holds pictures back (the flag before -i only reaches the decoder).
		t.encoder = []string{"-c:v", "h264_mf", "-flags", "low_delay"}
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
//
// repair: the source is H.264 that a webview's decoder gives up on. RepairPack
// puts right how the camera packs it (mend.go) and leaves the pictures alone;
// if nothing is wrong there, or with RepairPictures, the pictures are damaged:
// the processor decodes them, carries on past the damage, and they are encoded
// again.
func (t *Transcoder) Open(ctx context.Context, repair int, open MSEOpener) (MSEStream, error) {
	if repair == RepairPack {
		src, err := open(ctx, repairOffer)
		if err != nil {
			return nil, err
		}
		m := mend(src)
		pctx, cancel := context.WithTimeout(ctx, sourceTimeout)
		found, err := m.peek(pctx)
		cancel()
		if err != nil {
			m.Close()
			return nil, fmt.Errorf("stream: no video from the source: %w", err)
		}
		if found || !strings.Contains(m.Mime(), "avc1") {
			return m, nil
		}
		m.Close()
	}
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
	offer, decoders := transcodeOffer, [][]string{t.hwaccel, nil}
	if repair > 0 {
		offer, decoders = repairOffer, [][]string{nil}
	} else if t.stalls.Load() >= maxStalls {
		decoders = [][]string{nil}
	}
	stalled := false
	for _, hw := range decoders {
		var src MSEStream
		if src, err = open(ctx, offer); err != nil {
			break
		}
		if m := src.Mime(); !strings.Contains(m, "hvc1") && !strings.Contains(m, "hev1") && !(repair > 0 && strings.Contains(m, "avc1")) {
			release()
			return src, nil
		}
		var out *converted
		if out, err = t.start(ctx, src, hw, release); err == nil {
			if stalled && t.stalls.Add(1) == maxStalls {
				t.log.Warn("video conversion: the graphics hardware keeps stalling, the processor decodes from now on")
			}
			return out, nil
		}
		stalled = hw != nil && errors.Is(err, errStalled)
		src.Close()
		if errors.Is(err, errNoPicture) {
			break
		}
		err = fmt.Errorf("%w: %w", ErrConvert, err)
		if ctx.Err() != nil {
			break
		}
		t.log.Warn("video conversion did not start", "hardware", hw != nil, "err", err)
	}
	release()
	return nil, err
}

// noRateGuess: ffmpeg otherwise reads some 20 pictures to work out the frame
// rate, which nobody asks for, before it decodes the first: 4 seconds of an SD
// stream with 5 pictures a second.
var noRateGuess = [2]string{"-fpsprobesize", "0"}

// args is the whole ffmpeg command: live, no B-frames, a keyframe every 30
// pictures, at most 1920 wide, no sound (it is joined back, mp4join.go). The source's timestamps
// are kept: MSE ignores edit lists, so shifted tracks would not overlap.
func (t *Transcoder) args(hw []string) []string {
	a := []string{"-hide_banner", "-loglevel", "error", "-flags", "low_delay", "-probesize", "1000000", "-analyzeduration", "0", noRateGuess[0], noRateGuess[1], "-copyts"}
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
	// in and out are the clocks of the camera's video and of this one,
	// which count the same stream time (-copyts).
	in, out mediaclock.Clock
	// err says why the video ended; set before msgs is closed.
	err error
}

func (t *Transcoder) start(ctx context.Context, src MSEStream, hw []string, release func()) (*converted, error) {
	// The source's first message is its init segment.
	init, err := src.Next(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errNoPicture, err)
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
	// pictured is closed once ffmpeg was given a picture.
	pictured := make(chan struct{})
	// lost says why the source stopped giving, when that came first.
	var lost atomic.Pointer[error]
	go func() {
		defer close(fed)
		defer in.Close()
		waiting := true
		for b := init; ; {
			c.in.See(b, time.Now())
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
			if waiting {
				if _, ok := child(b, "moof"); ok {
					waiting = false
					close(pictured)
				}
			}
			if b, err = src.Next(run); err != nil {
				if run.Err() == nil {
					gone := err
					lost.Store(&gone)
				}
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
			c.out.See(head, time.Now())
			c.first = head
			close(started)
		}
		ready <- err
		started := err == nil
		for err == nil {
			var msg []byte
			if msg, err = readUntil(out, "mdat"); err == nil {
				c.out.See(msg, time.Now())
				select {
				case c.msgs <- msg:
				case <-run.Done():
					err = run.Err()
				}
			}
		}
		// Ended by itself, not closed by us.
		ended := started && run.Err() == nil
		cancel()
		<-fed
		exit := cmd.Wait()
		if gone := lost.Load(); ended && gone != nil {
			// The camera or the way to it, not this computer (compat-rule.ts).
			c.err = fmt.Errorf("stream: the source of the converted video stopped: %w", *gone)
		} else if ended {
			c.err = fmt.Errorf("stream: the converted video ended: %v; ffmpeg: %v %s", err, exit, stderr.last())
		}
	}()

	stop := func(err error) (*converted, error) {
		cancel()
		// The source is closed by the caller; its Next has ended with run.
		<-c.done
		if errors.Is(err, errNoPicture) {
			return nil, err
		}
		if gone := lost.Load(); gone != nil {
			return nil, fmt.Errorf("%w: %w", errNoPicture, *gone)
		}
		if line := stderr.last(); line != "" {
			err = fmt.Errorf("%w: %s", err, line)
		}
		return nil, err
	}
	late, why := time.After(sourceTimeout), errNoPicture
	given := (<-chan struct{})(pictured)
	for waiting := true; waiting; {
		select {
		case err := <-ready:
			if err != nil {
				return stop(fmt.Errorf("stream: ffmpeg gave no video: %w", err))
			}
			waiting = false
		case <-given:
			given = nil
			late, why = time.After(startTimeout), errStalled
		case <-ctx.Done():
			return stop(ctx.Err())
		case <-late:
			return stop(why)
		}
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

// Behind is how much later than the camera's a converted picture comes.
func (c *converted) Behind() time.Duration {
	in, ok := c.in.Zero()
	out, ok2 := c.out.Zero()
	if !ok || !ok2 {
		return 0
	}
	return max(0, out.Sub(in))
}

func (c *converted) Next(ctx context.Context) ([]byte, error) {
	if b := c.first; b != nil {
		c.first = nil
		return b, nil
	}
	select {
	case b, ok := <-c.msgs:
		if !ok {
			if c.err != nil {
				return nil, c.err
			}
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
			if c = strings.TrimSpace(c); c != "" && !strings.HasPrefix(c, "hvc1") && !strings.HasPrefix(c, "hev1") && !strings.HasPrefix(c, "avc1") {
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
