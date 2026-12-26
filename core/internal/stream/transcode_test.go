package stream

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
		s, err := tc.Open(ctx, func(context.Context, string) (MSEStream, error) {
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
