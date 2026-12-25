package lab

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/procattr"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Info describes a video.
type Info struct {
	Duration float64 `json:"duration"` // seconds
	Codec    string  `json:"codec,omitempty"`
	Width    int     `json:"width,omitempty"`
	Height   int     `json:"height,omitempty"`
}

// Media reads videos. FFmpeg is the real one; tests use a fake.
type Media interface {
	// Prepare writes the stretch to analyse into out as an MP4 the
	// webview can play, reporting progress in 0..1, and returns what it
	// wrote. A file is copied (start and length); a stream is recorded for
	// seconds.
	Prepare(ctx context.Context, src Source, startSec, seconds float64, out string, progress func(float64)) (Info, error)
	// Picture returns the first frame of a local file as JPEG (long side
	// at most 1280), unaltered.
	Picture(ctx context.Context, file string) ([]byte, error)
}

// FFmpeg is Media on the ffmpeg that ships with vnvr-ai. That build is
// small (no TLS, no HLS, no encoder but raw frames and the operating system's
// H.264): H.264 and H.265 videos are copied, never re-encoded, and pictures
// are encoded here. AV1 videos become H.264, because the webview plays AV1
// only on machines with a hardware decoder.
type FFmpeg struct {
	Path string
	// HTTP fetches http(s) sources (nil: a client with sane timeouts).
	HTTP *http.Client
}

func (f *FFmpeg) client() *http.Client {
	if f.HTTP != nil {
		return f.HTTP
	}
	return &http.Client{Timeout: 0, Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 20 * time.Second, TLSHandshakeTimeout: 15 * time.Second}}
}

// input is ffmpeg's input for a local file or an RTSP URL.
func input(src Source) []string {
	if !src.IsURL() {
		// file: keeps a name such as "concat:x.mp4" from being read as a
		// protocol.
		return []string{"-i", "file:" + src.File}
	}
	// RTSP only (http is fetched in Go): no file, pipe or subprocess.
	return []string{"-protocol_whitelist", "tcp,udp,rtp,rtsp,rtsps,tls", "-rtsp_transport", "tcp", "-i", src.URL.String()}
}

func (f *FFmpeg) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, f.Path, args...)
	procattr.Hide(cmd)
	return cmd
}

// probe describes an input: ffmpeg prints it and stops (no output given).
func (f *FFmpeg) probe(ctx context.Context, src Source) (Info, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	cmd := f.command(ctx, append([]string{"-hide_banner", "-nostdin"}, input(src)...)...)
	cmd.Stderr = &limited{w: &stderr, n: 64 << 10}
	_ = cmd.Run() // always "an output file must be specified"
	in := parseInfo(stderr.String())
	if in.Codec == "" {
		return in, fmt.Errorf("cannot read the video: %s", lastLine(stderr.String(), nil))
	}
	return in, nil
}

// Picture implements Media.
func (f *FFmpeg) Picture(ctx context.Context, file string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := append([]string{"-hide_banner", "-nostdin", "-loglevel", "error"}, input(Source{File: file})...)
	args = append(args, "-map", "0:v:0", "-frames:v", "1",
		"-vf", "scale='if(gt(iw,ih),min(1280,iw),-2)':'if(gt(iw,ih),-2,min(1280,ih))'",
		"-pix_fmt", "rgb24", "-c:v", "ppm", "-f", "image2pipe", "pipe:1")
	var out, stderr bytes.Buffer
	cmd := f.command(ctx, args...)
	cmd.Stdout, cmd.Stderr = &out, &limited{w: &stderr, n: 16 << 10}
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("cannot read the video: %s", lastLine(stderr.String(), err))
	}
	img, err := vision.NewPPMReader(&out).Next(nil)
	if err != nil {
		return nil, fmt.Errorf("cannot read the video: %v", err)
	}
	return img.JPEG(88, 0)
}

// Prepare implements Media.
func (f *FFmpeg) Prepare(ctx context.Context, src Source, startSec, seconds float64, out string, progress func(float64)) (Info, error) {
	fetchShare := 0.0
	if src.IsURL() && (src.URL.Scheme == "http" || src.URL.Scheme == "https") {
		// Fetched here, then copied by ffmpeg like a file.
		fetchShare = 0.9
		p, err := fetchHTTP(ctx, f.client(), src.URL, seconds, strings.TrimSuffix(out, filepath.Ext(out)), func(v float64) {
			if progress != nil {
				progress(v * fetchShare)
			}
		})
		if p != "" {
			defer os.Remove(p)
		}
		if err != nil {
			return Info{}, err
		}
		src, startSec = Source{File: p}, 0
	}
	in, err := f.probe(ctx, src)
	if err != nil {
		return Info{}, err
	}
	codec := []string{"-c:v", "copy"}
	switch in.Codec {
	case "h264":
	case "hevc":
		codec = append(codec, "-tag:v", "hvc1") // so Safari/WebKit plays it
	case "av1":
		codec = h264Encoder(runtime.GOOS, in)
	default:
		return Info{}, fmt.Errorf("VNVR plays H.264, H.265 and AV1 videos; this one is %s", in.Codec)
	}
	wall := 15 * time.Minute
	if src.IsURL() {
		wall = time.Duration(seconds+60) * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, wall)
	defer cancel()
	args := []string{"-hide_banner", "-nostdin", "-loglevel", "error", "-nostats", "-progress", "pipe:1"}
	if startSec > 0 {
		args = append(args, "-ss", strconv.FormatFloat(startSec, 'f', 3, 64))
	}
	args = append(args, input(src)...)
	if seconds > 0 {
		args = append(args, "-t", strconv.FormatFloat(seconds, 'f', 3, 64))
	}
	args = append(args, "-map", "0:v:0")
	args = append(args, codec...)
	args = append(args, "-an", "-sn", "-dn", "-movflags", "+faststart", "-avoid_negative_ts", "make_zero", "-y", out)
	cmd := f.command(ctx, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &limited{w: &stderr, n: 64 << 10}
	pr, err := cmd.StdoutPipe()
	if err != nil {
		return Info{}, err
	}
	if err := cmd.Start(); err != nil {
		return Info{}, err
	}
	total := seconds
	if in.Duration > 0 && (total <= 0 || in.Duration-startSec < total) {
		total = in.Duration - startSec
	}
	sc := bufio.NewScanner(pr)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok || (k != "out_time_us" && k != "out_time_ms") || total <= 0 || progress == nil {
			continue
		}
		if us, err := strconv.ParseInt(v, 10, 64); err == nil {
			progress(fetchShare + (1-fetchShare)*min(float64(us)/1e6/total, 1))
		}
	}
	_, _ = io.Copy(io.Discard, pr)
	werr := cmd.Wait()
	switch {
	case werr == nil:
	case src.IsURL() && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return Info{}, errors.New("the stream sent no video in time")
	case ctx.Err() != nil:
		return Info{}, ctx.Err()
	default:
		return Info{}, fmt.Errorf("cannot read the video: %s", lastLine(stderr.String(), werr))
	}
	got, err := f.probe(ctx, Source{File: out})
	if err != nil {
		return Info{}, err
	}
	if got.Duration <= 0 {
		return Info{}, errors.New("the video is empty")
	}
	return got, nil
}

// h264Encoder is the operating system's H.264 encoder at a high bit rate
// (6 bits a pixel a second: ~12 Mbps at 1080p), so that small things such as
// plates stay as legible as in the original.
func h264Encoder(goos string, in Info) []string {
	rate := min(max(in.Width*in.Height*6, 4_000_000), 40_000_000)
	args := []string{"-pix_fmt", "nv12", "-c:v", "h264_videotoolbox", "-allow_sw", "1"}
	if goos == "windows" {
		args = []string{"-pix_fmt", "nv12", "-c:v", "h264_mf"}
	}
	return append(args, "-b:v", strconv.Itoa(rate))
}

var (
	durRE   = regexp.MustCompile(`Duration: (\d+):(\d+):(\d+(?:\.\d+)?)`)
	videoRE = regexp.MustCompile(`Stream #\d+:\d+[^\n]*?: Video: (\w+)[^\n]*?, (\d{2,5})x(\d{2,5})`)
)

// parseInfo reads ffmpeg's description of its input.
func parseInfo(s string) Info {
	var in Info
	if m := durRE.FindStringSubmatch(s); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		sec, _ := strconv.ParseFloat(m[3], 64)
		in.Duration = float64(h*3600+mi*60) + sec
	}
	if m := videoRE.FindStringSubmatch(s); m != nil {
		in.Codec = m[1]
		in.Width, _ = strconv.Atoi(m[2])
		in.Height, _ = strconv.Atoi(m[3])
	}
	return in
}

// lastLine is the last meaningful line ffmpeg wrote (its error), without
// the URL it may repeat (which can hold a password).
func lastLine(s string, err error) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || strings.HasPrefix(l, "Input #") || strings.HasPrefix(l, "Duration:") ||
			strings.Contains(l, "At least one output file must be specified") {
			continue
		}
		if strings.Contains(l, "://") || strings.Contains(l, "file:") {
			j := strings.LastIndex(l, ": ")
			if j < 0 {
				continue
			}
			l = strings.TrimSpace(l[j+2:])
		}
		if len(l) > 200 {
			l = l[:200]
		}
		return l
	}
	if err != nil {
		return err.Error()
	}
	return "no video"
}

// limited keeps the first n bytes written.
type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.n > 0 {
		k := min(len(p), l.n)
		_, _ = l.w.Write(p[:k])
		l.n -= k
	}
	return len(p), nil
}
