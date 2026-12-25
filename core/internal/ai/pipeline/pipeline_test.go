package pipeline

import (
	"bytes"
	"context"
	"fmt"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/appear"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ort"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// ffmpegOrSkip is the ffmpeg that decodes: VNVR_TEST_FFMPEG when set (the
// LGPL build of scripts/build-ffmpeg, to check it does all vnvr-ai needs),
// else the one on PATH.
func ffmpegOrSkip(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("VNVR_TEST_FFMPEG"); p != "" {
		return p
	}
	return generatorOrSkip(t)
}

// generatorOrSkip is the ffmpeg that makes test video: the one on PATH,
// which has encoders (libx264, libx265) the shipped build leaves out.
func generatorOrSkip(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	return p
}

// TestDecodeFragmentedMP4 feeds ffmpeg a generated test pattern as fragmented
// MP4 on stdin, the way go2rtc's stream.mp4 arrives, with and without the
// hardware decoder.
func TestDecodeFragmentedMP4(t *testing.T) {
	ff, genFF := ffmpegOrSkip(t), generatorOrSkip(t)
	for _, codec := range []string{"libx264", "libx265"} {
		for _, hw := range []string{"", HWAccel()} {
			gen := exec.Command(genFF, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=704x576:rate=25",
				"-t", "2", "-c:v", codec, "-pix_fmt", "yuv420p", "-g", "25",
				"-f", "mp4", "-movflags", "frag_keyframe+empty_moov+default_base_moof", "pipe:1")
			var mp4 bytes.Buffer
			gen.Stdout = &mp4
			if err := gen.Run(); err != nil {
				t.Logf("%s not available: %v", codec, err)
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			fr, err := decode(ctx, ff, "pipe:0", bytes.NewReader(mp4.Bytes()), 5, hw, true, MaxSide)
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			n, size := 0, ""
			for img := range fr.C {
				if img.W != 640 || img.H != 524 {
					size = fmt.Sprintf("%dx%d", img.W, img.H)
				}
				n++
			}
			cancel()
			err = fr.Err()
			bad := err != nil || size != "" || n < 9 || n > 11
			if bad && hw != "" {
				// CI machines are often VMs without a GPU decoder.
				t.Logf("%s hw=%q unusable here: err=%v size=%s frames=%d", codec, hw, err, size, n)
				continue
			}
			if bad {
				t.Fatalf("%s: err=%v size=%s (want 640x524) frames=%d (want ~10 from 2 s at 5 fps)", codec, err, size, n)
			}
		}
	}
}

func TestDecodeBadInput(t *testing.T) {
	ff := ffmpegOrSkip(t)
	fr, err := Decode(context.Background(), ff, bytes.NewReader([]byte("not a video")), 5, "")
	if err != nil {
		t.Fatal(err)
	}
	for range fr.C {
		t.Fatal("frame from garbage")
	}
	if fr.Err() == nil {
		t.Fatal("no error for garbage input")
	}
}

// Event pictures are the camera's frame as it was: nothing blurred, nothing
// drawn (owner's decision, 2026-12-17).
func TestRenderKeepsPictureRaw(t *testing.T) {
	person := vision.Box{X1: 100, Y1: 50, X2: 160, Y2: 250}
	img := aitest.Frame(320, 300, aitest.Object{Box: person, Level: 240})
	b, err := (&Engine{}).Render(&appear.Picture{Frame: img, Subject: person})
	if err != nil {
		t.Fatal(err)
	}
	out, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	got := vision.FromImage(out)
	if got.W != img.W || got.H != img.H {
		t.Fatalf("size %dx%d", got.W, got.H)
	}
	// Only JPEG loss: every pixel within a small error of the original.
	var worst int
	for i := range img.Pix {
		worst = max(worst, abs(int(got.Pix[i])-int(img.Pix[i])))
	}
	if worst > 40 {
		t.Fatalf("picture altered: a pixel differs by %d", worst)
	}
	head := vision.Box{X1: 110, Y1: 60, X2: 150, Y2: 85}
	if got.Sharpness(head) < img.Sharpness(head)/2 {
		t.Fatal("head region lost its detail")
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// TestRealModelOnVideo runs the real detector on a video named by
// VNVR_AI_TEST_VIDEO (not in the repository: no camera footage is committed)
// and expects at least one person appearance.
func TestRealModelOnVideo(t *testing.T) {
	video, lib, models := os.Getenv("VNVR_AI_TEST_VIDEO"), os.Getenv("VNVR_ORT_LIB"), os.Getenv("VNVR_AI_MODELS")
	if video == "" || lib == "" || models == "" {
		t.Skip("set VNVR_AI_TEST_VIDEO, VNVR_ORT_LIB and VNVR_AI_MODELS")
	}
	ff := ffmpegOrSkip(t)
	rt, err := ort.Load(lib)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	b, err := os.ReadFile(filepath.Join(models, "yolox_nano.onnx"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := rt.NewSession(b, ort.Options{Threads: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	eng := &Engine{NewDetector: func() Detector { return vision.NewYOLOX(sessionModel{s}, 416) }, StatsEvery: -1}
	fr, err := DecodeFile(context.Background(), ff, video, 5, HWAccel())
	if err != nil {
		t.Fatal(err)
	}
	var starts int
	err = eng.Run(context.Background(), fr.C, MediaClock(time.Unix(0, 0), 5), nil, func(m proto.Message) {
		if m.Type == proto.TypeStart && m.Kind == "person" {
			starts++
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if starts == 0 {
		t.Fatal("no person appearance")
	}
}

type sessionModel struct{ s *ort.Session }

func (m sessionModel) Run(shape []int64, data []float32) ([][]float32, error) {
	out, err := m.s.Run(ort.Tensor{Shape: shape, Data: data})
	if err != nil {
		return nil, err
	}
	res := make([][]float32, len(out))
	for i, t := range out {
		res[i] = t.Data
	}
	return res, nil
}

// TestDecodeSoftwareFallback: a hardware decoder that ends with an error
// before its first frame (AV1 on a Mac without an AV1 decoder) is replaced by
// the software one, from the start of the video, on a file and on a stream.
func TestDecodeSoftwareFallback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	ff, genFF := ffmpegOrSkip(t), generatorOrSkip(t)
	dir := t.TempDir()
	clip := filepath.Join(dir, "clip.mp4")
	if out, err := exec.Command(genFF, "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25", "-t", "2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", clip).CombinedOutput(); err != nil {
		t.Skipf("libx264: %v %s", err, out)
	}
	// Reads some input, then fails when asked for the hardware decoder.
	fake := filepath.Join(dir, "ffmpeg")
	script := "#!/bin/sh\ncase \"$*\" in *-hwaccel*) head -c 20000 >/dev/null; echo no hardware >&2; exit 69;; esac\nexec '" + ff + "' \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for name, start := range map[string]func() (*Frames, error){
		"file": func() (*Frames, error) { return decode(ctx, fake, clip, nil, 5, "hw", true, MaxSide) },
		"stream": func() (*Frames, error) {
			return decode(ctx, fake, "pipe:0", bytes.NewReader(data), 5, "hw", true, MaxSide)
		},
	} {
		fr, err := start()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for range fr.C {
			n++
		}
		if err := fr.Err(); err != nil || n < 9 || n > 11 {
			t.Errorf("%s: %d frames, err %v", name, n, err)
		}
	}
}
