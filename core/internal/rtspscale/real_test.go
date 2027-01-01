package rtspscale

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestSealedVideoThroughGo2rtc plays encrypted H.264 and H.265 the way the app
// does: device, proxy, go2rtc, ffmpeg. Set VNVR_GO2RTC and VNVR_FFMPEG to run.
func TestSealedVideoThroughGo2rtc(t *testing.T) {
	go2rtc, ffmpeg := os.Getenv("VNVR_GO2RTC"), os.Getenv("VNVR_FFMPEG")
	if go2rtc == "" || ffmpeg == "" {
		t.Skip("VNVR_GO2RTC and VNVR_FFMPEG not set")
	}
	port := func() int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	p := New(nil)
	t.Cleanup(p.Close)
	for _, name := range []string{"h264", "h265"} {
		play := func(w func(byte, *frame)) {
			h265 := name == "h265"
			pk := &packer{pt: 96, h265: h265, marked: true, size: 1400}
			ts := uint32(1000)
			var nals [][]byte
			b, _ := os.ReadFile("../stream/testdata/testsrc." + name)
			for _, n := range bytes.Split(b, []byte{0, 0, 1}) {
				if n = bytes.TrimRight(n, "\x00"); len(n) > 2 {
					nals = append(nals, n)
				}
			}
			for range 6 {
				for _, n := range nals {
					typ := int(n[0] & 31)
					vcl := typ >= 1 && typ <= 5
					if h265 {
						vcl = n[0]>>1&63 < 32
					}
					fs := pk.pack(seal(t, n, sealKey, h265))
					for i, f := range fs {
						f.data[4], f.data[5], f.data[6], f.data[7] = byte(ts>>24), byte(ts>>16), byte(ts>>8), byte(ts)
						if vcl && i == len(fs)-1 {
							f.data[1] |= 0x80
						}
						w(0, f)
					}
					if vcl {
						ts += 3600
						time.Sleep(20 * time.Millisecond)
					}
				}
			}
		}
		up := sealedCam(t, strings.Replace(sdpH264, "H264", strings.ToUpper(name), 1), play)
		for _, key := range []string{sealKey, ""} {
			t.Run(name+"/key="+key, func(t *testing.T) {
				t.Parallel()
				src := up
				if key != "" {
					var err error
					if src, err = p.Register(name, up, Options{Key: key}); err != nil {
						t.Fatal(err)
					}
				}
				api, rtsp := port(), port()
				cfg := filepath.Join(t.TempDir(), "g.yaml")
				_ = os.WriteFile(cfg, fmt.Appendf(nil, "api: {listen: '127.0.0.1:%d'}\nrtsp: {listen: '127.0.0.1:%d'}\nwebrtc: {listen: ''}\nstreams: {cam: '%s'}\n", api, rtsp, src), 0o600)
				g := exec.Command(go2rtc, "-config", cfg)
				if err := g.Start(); err != nil {
					t.Fatal(err)
				}
				time.Sleep(700 * time.Millisecond)
				ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
				defer cancel()
				out, _ := exec.CommandContext(ctx, ffmpeg, "-hide_banner", "-loglevel", "error", "-i",
					fmt.Sprintf("http://127.0.0.1:%d/api/stream.mp4?src=cam", api), "-t", "3", "-an", "-f", "null", "-progress", "pipe:1", "-").CombinedOutput()
				_ = g.Process.Kill()
				_ = g.Wait()
				n := 0
				for _, m := range regexp.MustCompile(`frame=\s*(\d+)`).FindAllSubmatch(out, -1) {
					_, _ = fmt.Sscan(string(m[1]), &n)
				}
				t.Logf("%s key %q: %d frames", name, key, n)
				if (key != "") != (n > 20) {
					t.Errorf("%s key %q: %d frames\n%.600s", name, key, n, out)
				}
			})
		}
	}
}
