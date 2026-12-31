package pipeline

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/procattr"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/mediaclock"
)

// MaxSide is the long side of analysed frames.
const MaxSide = 640

// EventSide bounds event pictures: a channel that is analysed in larger frames
// (PlateMaxSide) has more to show.
const EventSide = 1280

// DecodeSide is the long side frames are decoded at for analysis. It is
// MaxSide in the app; vnvr-ai -maxside changes it to measure larger frames. Set it before decoding starts.
var DecodeSide = MaxSide

// HWAccel is ffmpeg's hardware decoder on this OS: VideoToolbox on macOS,
// D3D11VA on Windows. ffmpeg falls back to software decoding by itself for
// most streams the hardware cannot open; decode does it for the rest (AV1 on
// a Mac without an AV1 decoder ends with an error and no frame).
func HWAccel() string {
	switch runtime.GOOS {
	case "darwin":
		return "videotoolbox"
	case "windows":
		return "d3d11va"
	}
	return ""
}

// FFmpegArgs returns the arguments that turn the video at input ("pipe:0"
// for stdin) into PPM frames on stdout at fps frames per second, long side at
// most DecodeSide.
func FFmpegArgs(input string, fps int, hwaccel string) []string {
	return FFmpegArgsSize(input, fps, hwaccel, DecodeSide)
}

// FFmpegArgsSize is FFmpegArgs with another long side (PlateMaxSide).
func FFmpegArgsSize(input string, fps int, hwaccel string, maxSide int) []string {
	return ffmpegArgs(input, fps, hwaccel, maxSide, false)
}

// shotMark begins the lines of stderr that say, for each frame that comes out
// (counted from 0), the stream time of the picture it is. The frame rate
// filter takes the nearest picture, up to half a step off its own times.
const shotMark = "shot "

func ffmpegArgs(input string, fps int, hwaccel string, maxSide int, timed bool) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostats",
		"-flags", "low_delay",
		"-probesize", "1000000", "-analyzeduration", "1000000"}
	// [VERIFIED-GOLDEN: vnvr-vm-ai-ffmpeg | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
	if hwaccel != "" {
		args = append(args, "-hwaccel", hwaccel)
	} else {
		// Bound software decoder threads on high-vCPU VMs so N cameras do not spawn N*vCPU pools.
		args = append(args, "-threads", "2")
	}
	scale := fmt.Sprintf("scale='if(gt(iw,ih),min(%d,iw),-2)':'if(gt(iw,ih),-2,min(%d,ih))'", maxSide, maxSide)
	if timed {
		args = append(args, "-copyts")
	}
	args = append(args, "-i", input, "-an", "-sn", "-dn")
	if hwaccel == "" {
		args = append(args, "-filter_threads", "1")
	}
	args = append(args, "-vf", "fps="+strconv.Itoa(fps)+","+scale,
		"-pix_fmt", "rgb24", "-c:v", "ppm")
	// [/VERIFIED-GOLDEN]
	if timed {
		args = append(args, "-stats_enc_pre:v", "pipe:2", "-stats_enc_pre_fmt:v", shotMark+"{n} {ti}")
	}
	return append(args, "-f", "image2pipe", "pipe:1")
}

var tells sync.Map // ffmpeg path → func() bool

// tellsShots: this ffmpeg can say which picture a frame is (since 6.0; the
// bundled one does).
func tellsShots(ffmpeg string) bool {
	f, _ := tells.LoadOrStore(ffmpeg, sync.OnceValue(func() bool {
		cmd := exec.Command(ffmpeg, "-hide_banner", "-h", "full")
		procattr.Hide(cmd)
		out, _ := cmd.Output()
		return bytes.Contains(out, []byte("-stats_enc_pre_fmt"))
	}))
	return f.(func() bool)()
}

// FindFFmpeg returns the ffmpeg to use: next to the running executable, then
// core/third_party/bin/<goos>_<goarch>/ above the working directory, then
// PATH. Release builds ship an LGPL ffmpeg next to vnvr-ai.
func FindFFmpeg() (string, error) {
	name := "ffmpeg"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if fileExists(p) {
			return p, nil
		}
	}
	if wd, err := os.Getwd(); err == nil {
		for dir := wd; ; dir = filepath.Dir(dir) {
			p := filepath.Join(dir, "core", "third_party", "bin", runtime.GOOS+"_"+runtime.GOARCH, name)
			if fileExists(p) {
				return p, nil
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return exec.LookPath(name)
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// Frames is a running decoder.
type Frames struct {
	// C delivers decoded frames. When the consumer is slow only the newest
	// frame waits; older ones are dropped and counted.
	C <-chan *vision.RGB

	mu      sync.Mutex
	dropped int
	err     error
	done    chan struct{}
}

// Dropped returns and resets the count of frames skipped because the
// consumer was busy.
func (f *Frames) Dropped() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := f.dropped
	f.dropped = 0
	return n
}

// Err is why decoding stopped (nil at a clean end of input). Valid after C
// is closed.
func (f *Frames) Err() error {
	<-f.done
	return f.err
}

// Decode starts ffmpeg on in (fragmented MP4 or any streamable format). C is
// closed when in ends, ffmpeg fails or ctx is done.
func Decode(ctx context.Context, ffmpeg string, in io.Reader, fps int, hwaccel string) (*Frames, error) {
	return decode(ctx, ffmpeg, "pipe:0", in, fps, hwaccel, false, DecodeSide)
}

// DecodeSize is Decode with frames up to maxSide (PlateMaxSide).
func DecodeSize(ctx context.Context, ffmpeg string, in io.Reader, fps int, hwaccel string, maxSide int) (*Frames, error) {
	return decode(ctx, ffmpeg, "pipe:0", in, fps, hwaccel, false, maxSide)
}

// DecodeFile is Decode on a file, which ffmpeg may seek in. No frame is
// dropped: a file waits for the consumer.
func DecodeFile(ctx context.Context, ffmpeg, path string, fps int, hwaccel string) (*Frames, error) {
	return decode(ctx, ffmpeg, path, nil, fps, hwaccel, true, DecodeSide)
}

// DecodeFileSize is DecodeFile with frames up to maxSide.
func DecodeFileSize(ctx context.Context, ffmpeg, path string, fps int, hwaccel string, maxSide int) (*Frames, error) {
	return decode(ctx, ffmpeg, path, nil, fps, hwaccel, true, maxSide)
}

func decode(ctx context.Context, ffmpeg, input string, in io.Reader, fps int, hwaccel string, lossless bool, maxSide int) (*Frames, error) {
	// What the hardware attempt reads from in is kept until its first frame,
	// so the software attempt can start over.
	var clock *mediaclock.Clock
	if in != nil && !lossless && tellsShots(ffmpeg) {
		clock = &mediaclock.Clock{}
		in = &clocked{in, clock}
	}
	var rep *replay
	if in != nil && hwaccel != "" {
		rep = &replay{r: in}
		in = rep
	}
	run, err := startDecoder(ctx, ffmpeg, input, in, fps, hwaccel, maxSide, clock)
	if err != nil {
		return nil, err
	}
	ch := make(chan *vision.RGB, 1)
	f := &Frames{C: ch, done: make(chan struct{})}
	var live *pacer
	if !lossless {
		live = newPacer(ctx, fps, ch, func(n int) {
			f.mu.Lock()
			f.dropped += n
			f.mu.Unlock()
		})
	}
	go func() {
		defer close(f.done)
		defer close(ch)
		if live != nil {
			// What waits is still handed over before C closes.
			defer live.close()
		}
		if rep != nil {
			// The hardware may refuse every picture and yet never end: then
			// it is ended here, and the software takes over.
			t := time.AfterFunc(hwPatience, func() {
				if rep.waiting() {
					_ = run.cmd.Process.Kill()
				}
			})
			defer t.Stop()
		}
		n, err := f.pump(ctx, run, ch, live, rep)
		if n == 0 && err != nil && hwaccel != "" && ctx.Err() == nil && (rep == nil || !rep.lost()) {
			if rep != nil {
				in = rep.again()
			}
			if run, serr := startDecoder(ctx, ffmpeg, input, in, fps, "", maxSide, clock); serr == nil {
				_, err = f.pump(ctx, run, ch, live, nil)
			}
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		f.mu.Lock()
		f.err = err
		f.mu.Unlock()
	}()
	return f, nil
}

// decoder is one running ffmpeg.
type decoder struct {
	cmd    *exec.Cmd
	out    io.Reader
	stderr *tail
	// clock and shots say which picture each frame is; nil: nobody does.
	clock *mediaclock.Clock
	shots chan shot
}

type shot struct {
	n int
	t float64 // stream time, seconds
}

// clocked shows what is read from r to a clock.
type clocked struct {
	r     io.Reader
	clock *mediaclock.Clock
}

func (c *clocked) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.clock.See(b[:n], time.Now())
	return n, err
}

// shotLines passes ffmpeg's messages on to w, and its shot lines to shots.
type shotLines struct {
	w     io.Writer
	shots chan<- shot
	line  []byte
}

func (s *shotLines) Write(p []byte) (int, error) {
	n := len(p)
	for {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			break
		}
		s.line = append(s.line, p[:i+1]...)
		p = p[i+1:]
		s.end()
	}
	if s.line = append(s.line, p...); len(s.line) > 4096 {
		s.end()
	}
	return n, nil
}

func (s *shotLines) end() {
	if rest, ok := bytes.CutPrefix(s.line, []byte(shotMark)); ok {
		var x shot
		if _, err := fmt.Sscan(string(rest), &x.n, &x.t); err == nil {
			select {
			case s.shots <- x:
			default: // frames do not come out: no use for their times
			}
		}
	} else {
		_, _ = s.w.Write(s.line)
	}
	s.line = s.line[:0]
}

// at is when the picture of frame n reached this computer; zero: not known.
// ffmpeg says it before it writes the frame, on another pipe.
func (d *decoder) at(n int) time.Time {
	if d.shots == nil {
		return time.Time{}
	}
	late := time.NewTimer(100 * time.Millisecond)
	defer late.Stop()
	for {
		select {
		case s := <-d.shots:
			if s.n == n && s.t >= 0 { // not NaN
				return d.clock.At(s.t)
			}
			if s.n >= n {
				return time.Time{}
			}
		case <-late.C:
			return time.Time{}
		}
	}
}

func startDecoder(ctx context.Context, ffmpeg, input string, in io.Reader, fps int, hwaccel string, maxSide int, clock *mediaclock.Clock) (*decoder, error) {
	cmd := exec.CommandContext(ctx, ffmpeg, ffmpegArgs(input, fps, hwaccel, maxSide, clock != nil)...)
	cmd.Stdin = in
	d := &decoder{cmd: cmd, stderr: &tail{}, clock: clock}
	cmd.Stderr = d.stderr
	if clock != nil {
		d.shots = make(chan shot, 64)
		cmd.Stderr = &shotLines{w: d.stderr, shots: d.shots}
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	d.out = out
	procattr.Hide(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}
	return d, nil
}

// pump sends d's frames to ch until it ends, and returns how many it decoded
// and why it stopped. With live, frames go through its pacing; without, every
// frame waits for the consumer.
func (f *Frames) pump(ctx context.Context, d *decoder, ch chan *vision.RGB, live *pacer, rep *replay) (int, error) {
	r := vision.NewPPMReader(d.out)
	var rerr error
	n := 0
	for {
		img, err := r.Next(nil)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				rerr = err
			}
			break
		}
		img.Shot = d.at(n)
		if n++; n == 1 && rep != nil {
			rep.stop()
		}
		if live == nil {
			select {
			case ch <- img:
			case <-ctx.Done():
			}
			continue
		}
		live.push(img)
		if ctx.Err() != nil {
			break
		}
	}
	_, _ = io.Copy(io.Discard, d.out)
	if err := d.cmd.Wait(); err != nil {
		return n, fmt.Errorf("ffmpeg: %v: %s", err, d.stderr.String())
	}
	return n, rerr
}

// maxReplay bounds what replay keeps: far more than a decoder reads before
// its first frame or its error.
const maxReplay = 32 << 20

// hwPatience is how long the hardware has for its first picture: a camera may
// send a whole one only every 10 s.
var hwPatience = 14 * time.Second

// replay passes r through and keeps what was read until stop, so that it can
// be read again.
type replay struct {
	r    io.Reader
	mu   sync.Mutex
	kept []byte
	off  bool // stopped, or more than maxReplay went by
}

func (p *replay) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.off {
		if len(p.kept)+n > maxReplay {
			p.off, p.kept = true, nil
		} else {
			p.kept = append(p.kept, b[:n]...)
		}
	}
	return n, err
}

func (p *replay) stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.off, p.kept = true, nil
}

// waiting: video came in, and no picture out.
func (p *replay) waiting() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.off && len(p.kept) > 0
}

func (p *replay) lost() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.off
}

// again is everything read so far followed by the rest of r. Call it only
// when nothing reads from p any more (the process it fed was waited for).
func (p *replay) again() io.Reader {
	p.mu.Lock()
	defer p.mu.Unlock()
	return io.MultiReader(bytes.NewReader(p.kept), p.r)
}

// tail keeps the last 2 KB written (ffmpeg's error lines).
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 2048 {
		t.b = t.b[len(t.b)-2048:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(bytes.ToValidUTF8(t.b, nil)))
}
