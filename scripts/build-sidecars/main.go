// Command build-sidecars prepares what the desktop bundle ships next to the
// app executable:
//
//   - vnvr-core and vnvr-ai, built from core/ for the target;
//   - go2rtc, fetched by scripts/fetch-go2rtc and checked against the SHA-256
//     in core/third_party/go2rtc.lock;
//   - ffmpeg for vnvr-ai: the LGPL build of scripts/build-ffmpeg (see
//     -ffmpeg and -release);
//   - the AI models and ONNX Runtime library, fetched and checked by
//     scripts/fetch-ai, so AI works without a download (LAN-only sites).
//
// Usage (from the repository root):
//
//	go -C scripts/build-sidecars run . [-target darwin_arm64] [-version 0.1.0] [-ffmpeg path] [-release]
//
// -release is for installers that leave this computer (.github/workflows/release.yml):
// it refuses any ffmpeg but an LGPL build of scripts/build-ffmpeg. Without
// it, a build for this computer's own target may fall back to the ffmpeg on
// PATH, with a warning.
//
// The executables land in ui/src-tauri/binaries/ as <name>-<rust target triple>[.exe],
// the names Tauri expects for bundle.externalBin (see
// ui/src-tauri/tauri.bundle.conf.json). Tauri strips the triple and places
// them beside the app executable (Contents/MacOS on macOS, the install
// folder on Windows), which is where vnvr-core looks for go2rtc
// (stream.DefaultBinary) and vnvr-ai, where the shell looks for vnvr-core,
// and where vnvr-ai looks for ffmpeg. The AI files land in ui/src-tauri/ai/,
// bundled as resources: Contents/Resources/ai on macOS, ai\ beside the
// executables on Windows, both places vnvr-ai and vnvr-core look
// (assets.Dirs). Licence notices (THIRD_PARTY_NOTICES.md, and ffmpeg's LGPL
// text and configure line) land in ui/src-tauri/licenses/, bundled as
// Contents/Resources/licenses on macOS and licenses\ on Windows.
//
// It only uses the Go standard library.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// triples maps <goos>_<goarch> to the Rust target triple Tauri builds for.
var triples = map[string]string{
	"windows_amd64": "x86_64-pc-windows-msvc",
	"windows_arm64": "aarch64-pc-windows-msvc",
	"darwin_arm64":  "aarch64-apple-darwin",
	"darwin_amd64":  "x86_64-apple-darwin",
	"linux_amd64":   "x86_64-unknown-linux-gnu",
	"linux_arm64":   "aarch64-unknown-linux-gnu",
}

func main() {
	var (
		root    = flag.String("root", "", "repository root (default: found by walking up from the working directory)")
		tgt     = flag.String("target", runtime.GOOS+"_"+runtime.GOARCH, "target as <goos>_<goarch>")
		version = flag.String("version", "", "version stamped into vnvr-core (default: ui/src-tauri/tauri.conf.json)")
		archive = flag.String("archive", "", "local go2rtc release archive instead of downloading (still verified)")
		ffmpeg  = flag.String("ffmpeg", "", "ffmpeg for the target (default: core/third_party/bin/<target>/ffmpeg, else, for this computer's own target and without -release, the one on PATH)")
		release = flag.Bool("release", false, "release build: ship only an LGPL ffmpeg made by scripts/build-ffmpeg")
	)
	flag.Parse()
	if err := run(*root, *tgt, *version, *archive, *ffmpeg, *release); err != nil {
		fmt.Fprintln(os.Stderr, "build-sidecars:", err)
		os.Exit(1)
	}
}

func run(root, tgt, version, archive, ffmpeg string, release bool) error {
	triple, ok := triples[tgt]
	if !ok {
		known := make([]string, 0, len(triples))
		for k := range triples {
			known = append(known, k)
		}
		sort.Strings(known)
		return fmt.Errorf("unknown target %q (one of %s)", tgt, strings.Join(known, ", "))
	}
	if root == "" {
		var err error
		if root, err = findRoot(); err != nil {
			return err
		}
	}
	if version == "" {
		var err error
		if version, err = appVersion(root); err != nil {
			return err
		}
	}
	goos, goarch, _ := strings.Cut(tgt, "_")
	ext := ""
	if goos == "windows" {
		ext = ".exe"
	}
	// ffmpeg first: a release without an LGPL build stops before building anything.
	ff, err := findFFmpeg(root, tgt, ext, ffmpeg, release)
	if err != nil {
		return err
	}
	out := filepath.Join(root, "ui", "src-tauri", "binaries")
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}

	// go2rtc: the fetch script verifies the digest and writes nothing on a mismatch.
	fetch := []string{"-C", filepath.Join(root, "scripts", "fetch-go2rtc"), "run", ".", "-root", root, "-target", tgt}
	if archive != "" {
		abs, err := filepath.Abs(archive)
		if err != nil {
			return err
		}
		fetch = append(fetch, "-archive", abs)
	}
	if err := goCmd(nil, fetch...); err != nil {
		return fmt.Errorf("fetch go2rtc: %w", err)
	}
	src := filepath.Join(root, "core", "third_party", "bin", tgt, "go2rtc"+ext)
	go2rtc := filepath.Join(out, "go2rtc-"+triple+ext)
	if err := copyFile(src, go2rtc); err != nil {
		return err
	}

	// vnvr-core: pure Go (modernc SQLite) everywhere but macOS, where the
	// vault keeps secrets in the login Keychain through cgo
	// (core/internal/vault/keychain_darwin.go). Without cgo it would fall
	// back to a file vault and not see the secrets a Keychain build saved.
	core := filepath.Join(out, "vnvr-core-"+triple+ext)
	env := []string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0"}
	coreEnv, err := coreBuildEnv(goos, goarch)
	if err != nil {
		return err
	}
	ldflags := "-s -w -X main.version=" + version
	// Official builds only. Without them the app has no VNVR Cloud and sends
	// nothing to VNVR, so a build from source never uses VNVR's servers.
	const pkg = "github.com/vnvr-app/vnvr-desktop/core/internal/"
	for _, v := range []struct{ env, name string }{
		{"VNVR_RELAY_URL", "hub.DefaultCloudRelay"},
		{"VNVR_API_URL", "cloud.APIURL"},
		// Cloud backup: without these a drive is not offered.
		{"VNVR_GOOGLE_DRIVE_CLIENT_ID", "backup/remote.GoogleClientID"},
		{"VNVR_GOOGLE_DRIVE_CLIENT_SECRET", "backup/remote.GoogleClientSecret"},
		{"VNVR_ONEDRIVE_CLIENT_ID", "backup/remote.OneDriveClientID"},
		{"VNVR_DROPBOX_APP_KEY", "backup/remote.DropboxAppKey"},
	} {
		if u := os.Getenv(v.env); u != "" {
			ldflags += " -X " + pkg + v.name + "=" + u
		}
	}
	if err := goCmd(coreEnv, "-C", filepath.Join(root, "core"), "build", "-trimpath", "-ldflags", ldflags, "-o", core, "./cmd/vnvr-core"); err != nil {
		return fmt.Errorf("build vnvr-core: %w", err)
	}
	// vnvr-ai: pure Go on every target (ONNX Runtime is loaded at run time).
	aiBin := filepath.Join(out, "vnvr-ai-"+triple+ext)
	if err := goCmd(env, "-C", filepath.Join(root, "core"), "build", "-trimpath", "-ldflags", ldflags, "-o", aiBin, "./cmd/vnvr-ai"); err != nil {
		return fmt.Errorf("build vnvr-ai: %w", err)
	}

	ffOut := filepath.Join(out, "ffmpeg-"+triple+ext)
	if err := copyFile(ff, ffOut); err != nil {
		return err
	}
	if err := licenses(root, ff); err != nil {
		return err
	}

	aiDir, err := aiFiles(root, tgt)
	if err != nil {
		return err
	}
	fmt.Printf("%s (%s) %s\n  %s\n  %s\n  %s\n  %s (from %s)\n  %s\n", tgt, triple, version, core, aiBin, go2rtc, ffOut, ff, aiDir)
	return nil
}

// findFFmpeg picks the ffmpeg to ship. Releases ship the LGPL build of
// scripts/build-ffmpeg from core/third_party/bin/<target>/ (or -ffmpeg, with
// the same notice files beside it), checked by checkLGPL. A development
// build of this computer's own target may use the one on PATH, which may be
// GPL and need libraries only this computer has.
func findFFmpeg(root, tgt, ext, given string, release bool) (string, error) {
	p := given
	if p == "" {
		p = filepath.Join(root, "core", "third_party", "bin", tgt, "ffmpeg"+ext)
		if _, err := os.Stat(p); err != nil {
			p = ""
		}
	}
	if p != "" {
		err := checkLGPL(p)
		switch {
		case err == nil:
			return p, nil
		case release:
			return "", fmt.Errorf("ffmpeg %s: %w", p, err)
		}
		fmt.Fprintf(os.Stderr, "build-sidecars: warning: %v; not for a release\n", err)
		return p, nil
	}
	if release {
		return "", fmt.Errorf("no LGPL ffmpeg for %s: run go -C scripts/build-ffmpeg run . -target %s (docs/release.md)", tgt, tgt)
	}
	if tgt == runtime.GOOS+"_"+runtime.GOARCH {
		if p, err := exec.LookPath("ffmpeg" + ext); err == nil {
			if r, err := filepath.EvalSymlinks(p); err == nil {
				p = r
			}
			fmt.Fprintf(os.Stderr, "build-sidecars: warning: shipping %s from PATH. Fine for testing on this computer; it may be GPL and need libraries other computers lack. Releases need an LGPL build: go -C scripts/build-ffmpeg run . -target %s\n", p, tgt)
			return p, nil
		}
	}
	return "", fmt.Errorf("no ffmpeg for %s: run go -C scripts/build-ffmpeg run . -target %s or pass -ffmpeg", tgt, tgt)
}

// checkLGPL checks that ffmpeg at p is what scripts/build-ffmpeg wrote: its
// digest matches the .sha256 beside it, and the configure line beside it has
// no option that makes ffmpeg GPL or non-free. It works for any target
// without running the program.
func checkLGPL(p string) error {
	dir := filepath.Dir(p)
	want, err := os.ReadFile(p + ".sha256")
	if err != nil {
		return fmt.Errorf("no %s.sha256: not built by scripts/build-ffmpeg", filepath.Base(p))
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != strings.TrimSpace(string(want)) {
		return fmt.Errorf("SHA-256 %s does not match %s.sha256", got, filepath.Base(p))
	}
	conf, err := os.ReadFile(filepath.Join(dir, "ffmpeg-configure.txt"))
	if err != nil {
		return errors.New("no ffmpeg-configure.txt beside it (the LGPL notice)")
	}
	for _, bad := range []string{"--enable-gpl", "--enable-nonfree", "--enable-version3"} {
		if strings.Contains(string(conf), bad) {
			return fmt.Errorf("configured with %s", bad)
		}
	}
	if !strings.Contains(string(conf), "Lesser General Public License") {
		return errors.New("ffmpeg-configure.txt does not state the LGPL")
	}
	if _, err := os.Stat(filepath.Join(dir, "ffmpeg-LICENSE.txt")); err != nil {
		return errors.New("no ffmpeg-LICENSE.txt beside it")
	}
	return nil
}

// licenses fills ui/src-tauri/licenses/ (emptied first) with
// VNVR's licence, the third-party notices and, when ff is an LGPL build, ffmpeg's licence
// text and configure line, which the LGPL asks to ship with the program.
func licenses(root, ff string) error {
	dst := filepath.Join(root, "ui", "src-tauri", "licenses")
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	// VNVR's own licence (AGPL-3.0) and the Apache text of the bundled models.
	for _, f := range []string{"LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.md", "LICENSES/Apache-2.0.txt"} {
		if err := copyFile(filepath.Join(root, f), filepath.Join(dst, filepath.Base(f))); err != nil {
			return err
		}
	}
	if checkLGPL(ff) != nil {
		return nil
	}
	for _, f := range []string{"ffmpeg-LICENSE.txt", "ffmpeg-configure.txt"} {
		if err := copyFile(filepath.Join(filepath.Dir(ff), f), filepath.Join(dst, f)); err != nil {
			return err
		}
	}
	return nil
}

// aiFiles fetches (or checks) the models and ONNX Runtime library for tgt and
// copies them into ui/src-tauri/ai/ (the library into ui/src-tauri/ai-runtime/
// for macOS), emptied first so another target's library never ships.
func aiFiles(root, tgt string) (string, error) {
	if err := goCmd(nil, "-C", filepath.Join(root, "scripts", "fetch-ai"), "run", ".", "-root", root, "-target", tgt); err != nil {
		return "", fmt.Errorf("fetch AI files: %w", err)
	}
	var m struct {
		Models []struct {
			File string `json:"file"`
		} `json:"models"`
		OnnxRuntime struct {
			Targets map[string]struct {
				As string `json:"as"`
			} `json:"targets"`
		} `json:"onnxruntime"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "models", "manifest.json"))
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", fmt.Errorf("models/manifest.json: %w", err)
	}
	t, ok := m.OnnxRuntime.Targets[tgt]
	if !ok {
		return "", fmt.Errorf("no ONNX Runtime pinned for %s", tgt)
	}
	dst := filepath.Join(root, "ui", "src-tauri", "ai")
	if err := os.RemoveAll(dst); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	for _, e := range m.Models {
		if err := copyFile(filepath.Join(root, "core", "third_party", "models", e.File), filepath.Join(dst, e.File)); err != nil {
			return "", err
		}
	}
	// macOS: the library goes to Contents/Frameworks (bundle.macOS.frameworks),
	// where Tauri signs it with the app; Resources is not signed. Elsewhere it
	// sits with the models.
	libDir := dst
	if strings.HasPrefix(tgt, "darwin_") {
		libDir = filepath.Join(root, "ui", "src-tauri", "ai-runtime")
		if err := os.RemoveAll(libDir); err != nil {
			return "", err
		}
		if err := os.MkdirAll(libDir, 0o755); err != nil {
			return "", err
		}
	}
	if err := copyFile(filepath.Join(root, "core", "third_party", "bin", tgt, t.As), filepath.Join(libDir, t.As)); err != nil {
		return "", err
	}
	return dst, nil
}

// coreBuildEnv is the environment vnvr-core is built with: cgo for macOS
// (the Keychain vault; only a Mac can build it, for either architecture with
// Apple's clang), off for every other target.
func coreBuildEnv(goos, goarch string) ([]string, error) {
	env := []string{"GOOS=" + goos, "GOARCH=" + goarch}
	if goos != "darwin" {
		return append(env, "CGO_ENABLED=0"), nil
	}
	if runtime.GOOS != "darwin" {
		return nil, errors.New("vnvr-core for macOS needs cgo (Keychain vault): build it on a Mac")
	}
	arch := map[string]string{"arm64": "arm64", "amd64": "x86_64"}[goarch]
	if arch == "" {
		return nil, fmt.Errorf("no macOS architecture for %s", goarch)
	}
	return append(env, "CGO_ENABLED=1", "CC=clang -arch "+arch), nil
}

func goCmd(env []string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func appVersion(root string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(root, "ui", "src-tauri", "tauri.conf.json"))
	if err != nil {
		return "", err
	}
	var c struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", fmt.Errorf("tauri.conf.json: %w", err)
	}
	if c.Version == "" {
		return "", errors.New("tauri.conf.json has no version")
	}
	return c.Version, nil
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "core", "third_party", "go2rtc.lock")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("repository root not found; pass -root")
		}
		dir = parent
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".sidecar-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}
