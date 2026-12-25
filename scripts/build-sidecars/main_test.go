package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestAppVersion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ui", "src-tauri")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tauri.conf.json"), []byte(`{"productName":"VNVR","version":"1.2.3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := appVersion(root)
	if err != nil || v != "1.2.3" {
		t.Fatalf("got %q %v", v, err)
	}
}

func TestUnknownTarget(t *testing.T) {
	if err := run(t.TempDir(), "plan9_386", "1.0.0", "", "", false); err == nil {
		t.Fatal("want an error for an unknown target")
	}
}

func TestReleaseTargetsHaveTriples(t *testing.T) {
	for _, tgt := range []string{"windows_amd64", "darwin_arm64", "darwin_amd64"} {
		if triples[tgt] == "" {
			t.Errorf("%s has no triple", tgt)
		}
	}
}

// macOS's vnvr-core keeps secrets in the Keychain, which needs cgo; every
// other target stays pure Go.
func TestCoreBuildEnv(t *testing.T) {
	env, err := coreBuildEnv("windows", "amd64")
	if err != nil || !slices.Contains(env, "CGO_ENABLED=0") {
		t.Fatalf("windows: %v %v", env, err)
	}
	env, err = coreBuildEnv("darwin", "amd64")
	if runtime.GOOS != "darwin" {
		if err == nil {
			t.Fatal("macOS core built off a Mac")
		}
		return
	}
	if err != nil || !slices.Contains(env, "CGO_ENABLED=1") || !slices.Contains(env, "CC=clang -arch x86_64") {
		t.Fatalf("darwin: %v %v", env, err)
	}
}

// writeFFmpeg lays out what scripts/build-ffmpeg writes, with conf as the
// configure note.
func writeFFmpeg(t *testing.T, dir, conf string) string {
	t.Helper()
	p := filepath.Join(dir, "ffmpeg")
	bin := []byte("not really ffmpeg")
	sum := sha256.Sum256(bin)
	for name, data := range map[string][]byte{
		"ffmpeg":               bin,
		"ffmpeg.sha256":        []byte(hex.EncodeToString(sum[:]) + "\n"),
		"ffmpeg-LICENSE.txt":   []byte("LGPL"),
		"ffmpeg-configure.txt": []byte(conf),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

const lgplNote = "FFmpeg 9.1, licensed under the GNU Lesser General Public License v2.1 or later\n./configure --disable-everything\n"

func TestCheckLGPL(t *testing.T) {
	ok := writeFFmpeg(t, t.TempDir(), lgplNote)
	if err := checkLGPL(ok); err != nil {
		t.Fatalf("LGPL build refused: %v", err)
	}
	gpl := writeFFmpeg(t, t.TempDir(), lgplNote+"--enable-gpl\n")
	if err := checkLGPL(gpl); err == nil || !strings.Contains(err.Error(), "--enable-gpl") {
		t.Fatalf("GPL build accepted: %v", err)
	}
	changed := writeFFmpeg(t, t.TempDir(), lgplNote)
	if err := os.WriteFile(changed, []byte("another binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkLGPL(changed); err == nil {
		t.Fatal("binary that does not match its .sha256 accepted")
	}
	bare := filepath.Join(t.TempDir(), "ffmpeg")
	if err := os.WriteFile(bare, []byte("homebrew"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := checkLGPL(bare); err == nil {
		t.Fatal("ffmpeg without notices accepted")
	}
}

// A release never falls back to PATH; a development build may.
func TestFindFFmpegRelease(t *testing.T) {
	root := t.TempDir()
	host := runtime.GOOS + "_" + runtime.GOARCH
	if _, err := findFFmpeg(root, host, "", "", true); err == nil {
		t.Fatal("release build without an LGPL ffmpeg did not fail")
	}
	dir := filepath.Join(root, "core", "third_party", "bin", host)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	want := writeFFmpeg(t, dir, lgplNote)
	if got, err := findFFmpeg(root, host, "", "", true); err != nil || got != want {
		t.Fatalf("got %q %v, want %q", got, err, want)
	}
	writeFFmpeg(t, dir, lgplNote+"--enable-gpl\n")
	if _, err := findFFmpeg(root, host, "", "", true); err == nil {
		t.Fatal("release build accepted a GPL ffmpeg")
	}
	if _, err := findFFmpeg(root, host, "", "", false); err != nil {
		t.Fatalf("development build refused a local ffmpeg: %v", err)
	}
}
