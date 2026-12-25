package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const goodLock = `# comment
version = "9.1"
url = "https://ffmpeg.org/releases/ffmpeg-9.1.tar.gz"
sha256 = "` + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" + `"
`

func TestParseLock(t *testing.T) {
	l, err := parseLock([]byte(goodLock))
	if err != nil || l.Version != "9.1" || !strings.HasSuffix(l.URL, "ffmpeg-9.1.tar.gz") {
		t.Fatalf("%+v %v", l, err)
	}
	for _, bad := range []string{
		strings.Replace(goodLock, "https://", "http://", 1),
		strings.Replace(goodLock, `sha256 = "0`, `sha256 = "Z`, 1),
		goodLock + "extra = \"x\"\n",
	} {
		if _, err := parseLock([]byte(bad)); err == nil {
			t.Errorf("accepted:\n%s", bad)
		}
	}
}

func TestVerify(t *testing.T) {
	l, _ := parseLock([]byte(goodLock))
	if err := verify([]byte("tampered"), l); err == nil || !strings.Contains(err.Error(), "mismatch") {
		t.Fatalf("want a mismatch, got %v", err)
	}
}

// Every component pipeline.FFmpegArgs relies on is enabled, nothing makes
// the build GPL, and no external library is picked up.
func TestConfigureArgs(t *testing.T) {
	targets := []string{"windows_amd64"}
	if runtime.GOOS == "darwin" {
		targets = append(targets, "darwin_arm64", "darwin_amd64")
	}
	if runtime.GOOS == "windows" {
		targets = nil
	}
	for _, tgt := range targets {
		args, err := configureArgs(tgt)
		if err != nil {
			t.Fatalf("%s: %v", tgt, err)
		}
		line := " " + strings.Join(args, " ") + " "
		for _, want := range []string{
			"--disable-everything", "--disable-autodetect", "--enable-static",
			"pipe", "file", "mov", "h264", "hevc", "fps", "scale", "ppm", "image2pipe", "libdav1d",
		} {
			if !strings.Contains(line, want) {
				t.Errorf("%s: %s missing", tgt, want)
			}
		}
		for _, bad := range []string{"--enable-gpl", "--enable-nonfree", "--enable-version3", "--enable-libx"} {
			if strings.Contains(line, bad) {
				t.Errorf("%s: has %s", tgt, bad)
			}
		}
		hw := map[string]string{"darwin_arm64": "--enable-videotoolbox", "darwin_amd64": "--enable-videotoolbox", "windows_amd64": "--enable-d3d11va"}[tgt]
		if enc := map[bool]string{true: "h264_mf", false: "--enable-encoder=h264_videotoolbox"}[tgt == "windows_amd64"]; !strings.Contains(line, enc) {
			t.Errorf("%s: encoder %s missing", tgt, enc)
		}
		if !strings.Contains(line, hw) {
			t.Errorf("%s: %s missing", tgt, hw)
		}
	}
	if _, err := configureArgs("linux_amd64"); err == nil {
		t.Error("linux_amd64 accepted")
	}
}

func tarball(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtract(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "src")
	if err := extract(tarball(t, map[string]string{"ffmpeg-9.1/configure": "#!/bin/sh\n", "ffmpeg-9.1/libavcodec/h264.c": "x"}), dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "libavcodec", "h264.c")); err != nil {
		t.Fatal(err)
	}
	if err := extract(tarball(t, map[string]string{"ffmpeg-9.1/../../evil": "x"}), filepath.Join(t.TempDir(), "src")); err == nil {
		t.Fatal("path outside the source directory accepted")
	}
}

func TestLicenseIsLGPL(t *testing.T) {
	dir := t.TempDir()
	for lic, ok := range map[string]bool{"LGPL version 2.1 or later": true, "GPL version 2 or later": false, "nonfree and unredistributable": false} {
		if err := os.WriteFile(filepath.Join(dir, "config.h"), []byte("#define FFMPEG_LICENSE \""+lic+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := licenseIsLGPL(dir); (err == nil) != ok {
			t.Errorf("%q: %v", lic, err)
		}
	}
}
