package stream

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

type fileSource struct {
	mime string
	msgs [][]byte
}

func (f *fileSource) Mime() string { return f.mime }
func (f *fileSource) Next(ctx context.Context) ([]byte, error) {
	if len(f.msgs) == 0 {
		return nil, io.EOF
	}
	b := f.msgs[0]
	f.msgs = f.msgs[1:]
	return b, nil
}
func (f *fileSource) Close() {}

func TestH264Mime(t *testing.T) {
	init := []byte("....avcC\x01\x64\x00\x33")
	got, err := h264Mime(init, `video/mp4; codecs="hvc1.1.6.L153.B0,flac"`)
	if err != nil || got != `video/mp4; codecs="avc1.640033,flac"` {
		t.Fatalf("mime %q, %v", got, err)
	}
	if _, err := h264Mime([]byte("no video"), ""); err == nil {
		t.Fatal("want an error without H.264 video")
	}
}

func TestJoinSound(t *testing.T) {
	id := func(typ string, at int, n byte) []byte {
		body := make([]byte, at+8)
		body[at+3] = n
		return wrap(typ, body)
	}
	trak := func(n byte, kind string) []byte {
		hdlr := wrap("hdlr", make([]byte, 8), []byte(kind), make([]byte, 12))
		return wrap("trak", id("tkhd", 12, n), wrap("mdia", hdlr))
	}
	// The sound is track 1 here: beside the converted video it must become 2.
	source := append(wrap("ftyp"), wrap("moov", trak(1, "soun"), trak(2, "vide"), wrap("mvex", id("trex", 4, 1), id("trex", 4, 2)))...)
	s := soundOf(source)
	if s == nil || s.from != 1 || s.as != 2 {
		t.Fatalf("sound %+v", s)
	}
	out, err := s.join(append(wrap("ftyp"), wrap("moov", trak(1, "vide"), wrap("mvex", id("trex", 4, 1)))...))
	if err != nil {
		t.Fatal(err)
	}
	if got := soundOf(out); got == nil || got.from != 2 {
		t.Fatalf("joined sound %+v", got)
	}
	frag := func(n byte, data string) []byte {
		return append(wrap("moof", wrap("traf", id("tfhd", 4, n))), wrap("mdat", []byte(data))...)
	}
	video, audio := s.split(append(frag(1, "sound"), frag(2, "picture")...))
	if !strings.Contains(string(audio), "sound") || strings.Contains(string(audio), "picture") || !strings.Contains(string(video), "picture") {
		t.Fatalf("split %q / %q", video, audio)
	}
	if soundOf([]byte("nothing")) != nil {
		t.Fatal("want no sound")
	}
}

// With an ffmpeg that can make H.265 test video (VNVR_TEST_FFMPEG), a real
// conversion from end to end.
func TestTranscodeReal(t *testing.T) {
	ffmpeg := os.Getenv("VNVR_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set VNVR_TEST_FFMPEG")
	}
	enc := "libx265"
	if runtime.GOOS == "windows" {
		enc = "hevc_mf"
	}
	path := filepath.Join(t.TempDir(), "h265.mp4")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=2592x1944:rate=20",
		"-f", "lavfi", "-i", "sine=sample_rate=8000", "-t", "3", "-c:v", enc, "-pix_fmt", "yuv420p", "-c:a", "flac", "-strict", "-2",
		"-movflags", "frag_every_frame+empty_moov+default_base_moof", path).CombinedOutput(); err != nil {
		t.Fatalf("test video: %v: %s", err, out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tc := NewTranscoder(ffmpeg, slog.Default())
	if !tc.Available() {
		t.Skip("no encoder on this system")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for round := range MaxTranscodes + 1 {
		s, err := tc.Open(ctx, 0, func(context.Context, string) (MSEStream, error) {
			return &fileSource{mime: `video/mp4; codecs="hvc1.1.6.L153.B0,flac"`, msgs: [][]byte{raw}}, nil
		})
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if !strings.HasPrefix(s.Mime(), `video/mp4; codecs="avc1.`) || !strings.HasSuffix(s.Mime(), `,flac"`) {
			t.Fatalf("mime %q", s.Mime())
		}
		init, err := s.Next(ctx)
		if err != nil || !strings.Contains(string(init), "avcC") {
			t.Fatalf("init: %v", err)
		}
		frag, err := s.Next(ctx)
		if err != nil || string(frag[4:8]) != "moof" {
			t.Fatalf("fragment: %v", err)
		}
		// Each closes before the next: the slot must come back.
		s.Close()
		time.Sleep(50 * time.Millisecond)
	}
}

// Damaged H.264 comes out whole when a repair is asked for, and as it is
// otherwise.
func TestRepairReal(t *testing.T) {
	ffmpeg := os.Getenv("VNVR_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set VNVR_TEST_FFMPEG")
	}
	path := filepath.Join(t.TempDir(), "h264.mp4")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=15",
		"-f", "lavfi", "-i", "sine=sample_rate=8000", "-t", "4", "-c:v", "libx264", "-g", "15", "-bf", "0", "-pix_fmt", "yuv420p", "-c:a", "flac", "-strict", "-2",
		"-bsf:v", "noise=amount=4000*not(key)", "-movflags", "frag_every_frame+empty_moov+default_base_moof", path).CombinedOutput(); err != nil {
		t.Skipf("no test video: %v: %s", err, out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tc := NewTranscoder(ffmpeg, slog.Default())
	if !tc.Available() {
		t.Skip("no encoder on this system")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	src := &fileSource{mime: `video/mp4; codecs="avc1.640029,flac"`, msgs: [][]byte{raw}}
	var offered string
	open := func(_ context.Context, codecs string) (MSEStream, error) { offered = codecs; return src, nil }
	if s, err := tc.Open(ctx, 0, open); err != nil || s != MSEStream(src) {
		t.Fatalf("not asked to repair: %v, %v", s, err)
	}
	s, err := tc.Open(ctx, RepairPictures, open)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !strings.Contains(offered, "avc1") || strings.Count(s.Mime(), "avc1") != 1 || !strings.HasSuffix(s.Mime(), `,flac"`) {
		t.Fatalf("offered %q, mime %q", offered, s.Mime())
	}
	if init, err := s.Next(ctx); err != nil || !strings.Contains(string(init), "avcC") {
		t.Fatalf("init: %v", err)
	}
	for i := range 20 {
		if _, err := s.Next(ctx); err != nil {
			t.Fatalf("fragment %d: %v", i, err)
		}
	}
}

// pacedSource gives an init segment, then one message every so often; after
// the last it stays silent.
type pacedSource struct {
	msgs  [][]byte
	every time.Duration
	given int
}

func (p *pacedSource) Mime() string { return `video/mp4; codecs="hvc1.1.6.L153.B0"` }
func (p *pacedSource) Close()       {}
func (p *pacedSource) Next(ctx context.Context) ([]byte, error) {
	wait := p.every
	if p.given == 0 {
		wait = 0
	} else if p.given >= len(p.msgs) {
		wait = time.Hour
	}
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	p.given++
	return p.msgs[p.given-1], nil
}

// lowRate is an SD stream of 5 pictures a second: its init segment, then one
// message a picture.
func lowRate(t *testing.T, ffmpeg string) [][]byte {
	t.Helper()
	enc := "libx265"
	if runtime.GOOS == "windows" {
		enc = "hevc_mf"
	}
	path := filepath.Join(t.TempDir(), "h265.mp4")
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=5",
		"-t", "10", "-c:v", enc, "-bf", "0", "-pix_fmt", "yuv420p", "-movflags", "frag_every_frame+empty_moov+default_base_moof", path).CombinedOutput(); err != nil {
		t.Fatalf("test video: %v: %s", err, out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	msgs := [][]byte{nil}
	for _, x := range boxes(raw) {
		switch x.typ {
		case "moof":
			msgs = append(msgs, x.b)
		case "mdat":
			last := len(msgs) - 1
			msgs[last] = slices.Concat(msgs[last], x.b)
		case "ftyp", "moov":
			msgs[0] = slices.Concat(msgs[0], x.b)
		}
	}
	return msgs
}

// The first converted picture must not wait for the frame rate to be known.
func TestTranscodeLowRateStartsSoon(t *testing.T) {
	ffmpeg := os.Getenv("VNVR_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set VNVR_TEST_FFMPEG")
	}
	tc := NewTranscoder(ffmpeg, slog.Default())
	if !tc.Available() {
		t.Skip("no encoder on this system")
	}
	src := &pacedSource{msgs: lowRate(t, ffmpeg), every: 200 * time.Millisecond}
	s, err := tc.Open(t.Context(), 0, func(context.Context, string) (MSEStream, error) { return src, nil })
	if err != nil {
		t.Fatal(err)
	}
	s.Close() // src is no longer read after this
	if src.given > 12 {
		t.Fatalf("the first picture took %d of the camera's", src.given)
	}
}

// A camera without a picture is not this computer failing to convert, and a
// second decoder is not tried.
func TestTranscodeNoPicture(t *testing.T) {
	ffmpeg := os.Getenv("VNVR_TEST_FFMPEG")
	if ffmpeg == "" {
		t.Skip("set VNVR_TEST_FFMPEG")
	}
	tc := NewTranscoder(ffmpeg, slog.Default())
	if !tc.Available() {
		t.Skip("no encoder on this system")
	}
	old := sourceTimeout
	sourceTimeout = time.Second
	defer func() { sourceTimeout = old }()
	init := lowRate(t, ffmpeg)[:1]
	opened := 0
	_, err := tc.Open(t.Context(), 0, func(context.Context, string) (MSEStream, error) {
		opened++
		return &pacedSource{msgs: init}, nil
	})
	if !errors.Is(err, errNoPicture) || errors.Is(err, ErrConvert) || opened != 1 {
		t.Fatalf("opened %d times, %v", opened, err)
	}
	// A camera that drops before its first picture, and compatibility mode.
	gone := func(context.Context, string) (MSEStream, error) {
		return &fileSource{mime: `video/mp4; codecs="hvc1"`, msgs: init}, nil
	}
	s, err := tc.Open(t.Context(), 0, gone)
	if err == nil { // ffmpeg may still have written its init segment
		for err == nil {
			_, err = s.Next(t.Context())
		}
		s.Close()
		time.Sleep(50 * time.Millisecond) // the slot comes back just after
	}
	if errors.Is(err, ErrConvert) || !errors.Is(err, io.EOF) || strings.Contains(err.Error(), "the converted video ended") {
		t.Fatalf("dropped: %v", err)
	}
	if _, err := tc.OpenCompat(t.Context(), gone); !errors.Is(err, errNoPicture) || errors.Is(err, ErrCompat) {
		t.Fatalf("dropped, as pictures: %v", err)
	}
	if len(tc.slots) != 0 || len(tc.pictureSlots) != 0 {
		t.Fatal("a slot was kept")
	}
}

// Graphics hardware that takes pictures and gives none back is left out after
// it did so twice. A stand-in for ffmpeg hangs when asked to use it.
func TestTranscodeHardwareStalls(t *testing.T) {
	ffmpeg := os.Getenv("VNVR_TEST_FFMPEG")
	if ffmpeg == "" || runtime.GOOS == "windows" {
		t.Skip("set VNVR_TEST_FFMPEG, not on Windows")
	}
	script := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncase \"$*\" in *-hwaccel*) cat >/dev/null; exit;; esac\nexec '"+ffmpeg+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	tc := NewTranscoder(script, slog.Default())
	if !tc.Available() {
		t.Skip("no encoder on this system")
	}
	old := startTimeout
	startTimeout = 3 * time.Second
	defer func() { startTimeout = old }()
	msgs := lowRate(t, ffmpeg)
	for i, want := range []int{2, 2, 1} {
		opened := 0
		s, err := tc.Open(t.Context(), 0, func(context.Context, string) (MSEStream, error) {
			opened++
			return &pacedSource{msgs: msgs, every: 20 * time.Millisecond}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
		if opened != want {
			t.Fatalf("video %d: opened %d times, want %d", i, opened, want)
		}
	}
}
