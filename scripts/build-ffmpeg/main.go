// Command build-ffmpeg builds the LGPL ffmpeg that vnvr-ai runs to decode
// camera video, from the source tarball
// pinned in core/third_party/ffmpeg.lock.
//
// It downloads the tarball (or takes -archive), checks its SHA-256 against
// the lock file and stops on a mismatch, then configures a minimal static
// build: no --enable-gpl, no --enable-nonfree, one external library (dav1d,
// BSD-2-Clause, for AV1 videos; pinned in core/third_party/dav1d.lock and
// linked statically, see dav1d.go), and only the components VNVR uses (see
// configureArgs). The results land in
// core/third_party/bin/<goos>_<goarch>/, where scripts/build-sidecars looks:
//
//	ffmpeg[.exe]           the program
//	ffmpeg[.exe].sha256    its SHA-256 (hex)
//	ffmpeg-LICENSE.txt     the LGPL text, FFmpeg's LICENSE.md and dav1d's licence
//	ffmpeg-configure.txt   version, source URL and digest, configure line
//
// Usage (from the repository root):
//
//	go -C scripts/build-ffmpeg run . [-target darwin_arm64] [-archive ffmpeg-x.y.tar.gz] [-jobs N]
//
// Targets and what they need on the build machine, besides pkg-config and
// python3 (meson and ninja are installed in a private venv if not on PATH):
//
//	darwin_arm64   a Mac with Xcode command line tools
//	darwin_amd64   a Mac with Xcode command line tools and nasm
//	windows_amd64  mingw-w64 (x86_64-w64-mingw32-gcc) and nasm, on Linux or macOS
//	linux_amd64    Linux with gcc and nasm (cross: gcc-x86-64-linux-gnu)
//	linux_arm64    Linux with gcc (cross: gcc-aarch64-linux-gnu)
//
// The tarball is kept in core/third_party/build/ (gitignored) between runs;
// the build tree there is made anew each time and removed after a good build
// unless -keep. It only uses the Go standard
// library and the system's sh, make and C compiler.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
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
)

// maxSource bounds the tarball size; FFmpeg's .tar.gz is ~20 MB.
const maxSource = 200 << 20

// macOSMin matches bundle.macOS.minimumSystemVersion in
// ui/src-tauri/tauri.bundle.conf.json.
const macOSMin = "11.0"

type lock struct {
	Version string
	URL     string
	SHA256  string
}

func main() {
	var (
		root    = flag.String("root", "", "repository root (default: found by walking up from the working directory)")
		tgt     = flag.String("target", runtime.GOOS+"_"+runtime.GOARCH, "target as <goos>_<goarch>: darwin_arm64, darwin_amd64, windows_amd64, linux_amd64 or linux_arm64")
		archive = flag.String("archive", "", "local source tarball instead of downloading (still verified)")
		jobs    = flag.Int("jobs", runtime.NumCPU(), "parallel make jobs")
		keep    = flag.Bool("keep", false, "keep the build tree in core/third_party/build/ (for config.log)")
		print   = flag.Bool("print-configure", false, "print the configure arguments for -target and exit")
	)
	flag.Parse()
	if *print {
		args, err := configureArgs(*tgt)
		if err != nil {
			fmt.Fprintln(os.Stderr, "build-ffmpeg:", err)
			os.Exit(1)
		}
		fmt.Println(strings.Join(args, "\n"))
		return
	}
	if err := run(*root, *tgt, *archive, *jobs, *keep); err != nil {
		fmt.Fprintln(os.Stderr, "build-ffmpeg:", err)
		os.Exit(1)
	}
}

func run(root, tgt, archive string, jobs int, keep bool) error {
	if root == "" {
		var err error
		if root, err = findRoot(); err != nil {
			return err
		}
	}
	args, err := configureArgs(tgt)
	if err != nil {
		return err
	}
	if err := checkTools(tgt); err != nil {
		return err
	}
	lockPath := filepath.Join(root, "core", "third_party", "ffmpeg.lock")
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return err
	}
	l, err := parseLock(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", lockPath, err)
	}

	work := filepath.Join(root, "core", "third_party", "build")
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	tarball := filepath.Join(work, filepath.Base(l.URL))
	if archive != "" {
		tarball = archive
	}
	data, err := source(tarball, archive == "", l)
	if err != nil {
		return err
	}

	dav1d, dl, err := buildDav1d(root, work, tgt, jobs, keep)
	if err != nil {
		return fmt.Errorf("dav1d: %w", err)
	}

	// A fresh tree per target: configure writes into the source directory.
	src := filepath.Join(work, "ffmpeg-"+l.Version+"-"+tgt)
	if err := os.RemoveAll(src); err != nil {
		return err
	}
	if err := extract(data, src); err != nil {
		return fmt.Errorf("extract: %w", err)
	}

	fmt.Printf("build-ffmpeg: %s %s, configure:\n  %s\n", l.Version, tgt, strings.Join(args, " \\\n  "))
	// Only our dav1d is visible to pkg-config, nothing from this machine.
	env := []string{"PKG_CONFIG_LIBDIR=" + filepath.Join(dav1d, "lib", "pkgconfig"), "PKG_CONFIG_PATH="}
	if err := sh(src, env, append([]string{"./configure"}, args...)...); err != nil {
		return fmt.Errorf("configure (see %s): %w", filepath.Join(src, "ffbuild", "config.log"), err)
	}
	if err := licenseIsLGPL(src); err != nil {
		return err
	}
	if err := sh(src, nil, "make", "-j"+strconv.Itoa(max(jobs, 1)), "ffmpeg"+exeExt(tgt)); err != nil {
		return fmt.Errorf("make: %w", err)
	}

	out := filepath.Join(root, "core", "third_party", "bin", tgt)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	name := "ffmpeg" + exeExt(tgt)
	bin, err := os.ReadFile(filepath.Join(src, name))
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(out, name), bin, 0o755); err != nil {
		return err
	}
	sum := sha256.Sum256(bin)
	if err := writeFile(filepath.Join(out, name+".sha256"), []byte(hex.EncodeToString(sum[:])+"\n"), 0o644); err != nil {
		return err
	}
	lic, err := licenseText(src)
	if err != nil {
		return err
	}
	dlic, err := os.ReadFile(filepath.Join(dav1d, "COPYING"))
	if err != nil {
		return err
	}
	lic = append(lic, fmt.Sprintf("==== dav1d %s (BSD-2-Clause) ====\n\n%s", dl.Version, dlic)...)
	if err := writeFile(filepath.Join(out, "ffmpeg-LICENSE.txt"), lic, 0o644); err != nil {
		return err
	}
	if err := writeFile(filepath.Join(out, "ffmpeg-configure.txt"), configureNote(l, dl, tgt, args), 0o644); err != nil {
		return err
	}
	if err := checkBinary(filepath.Join(out, name), tgt); err != nil {
		return err
	}
	if !keep {
		if err := errors.Join(os.RemoveAll(src), os.RemoveAll(dav1d)); err != nil {
			return err
		}
	}
	fmt.Printf("%s ffmpeg %s -> %s (%.1f MB)\n", tgt, l.Version, filepath.Join(out, name), float64(len(bin))/(1<<20))
	return nil
}

// configureArgs is the whole configuration. vnvr-ai runs ffmpeg as
// pipeline.FFmpegArgs says (core/internal/ai/pipeline/decode.go):
//
//	-flags low_delay -probesize .. -analyzeduration .. [-hwaccel videotoolbox|d3d11va]
//	-i pipe:0|<file> -an -sn -dn -vf fps=N,scale=<expr> -pix_fmt rgb24 -c:v ppm -f image2pipe pipe:1
//
// on fragmented MP4 from go2rtc (H.264 or H.265, sometimes MJPEG), and
// `vnvr-ai -file x -realtime` also remuxes a file to fragmented MP4 with
// -c copy -f mp4. The video lab (core/internal/ai/lab) also turns AV1 files
// into H.264 with the encoder of the operating system. RTSP, HTTP and Matroska input are kept for reading a
// camera or a test file directly. Everything else stays off.
func configureArgs(tgt string) ([]string, error) {
	args := []string{
		"--disable-everything",
		"--disable-autodetect", // no library found on the build machine sneaks in
		"--disable-shared", "--enable-static",
		"--disable-doc", "--disable-debug",
		"--disable-ffplay", "--disable-ffprobe",
		"--disable-avdevice",
		"--enable-pic",
		"--enable-protocol=file,pipe,http,tcp,udp,rtp",
		"--enable-demuxer=mov,h264,hevc,mjpeg,matroska,rtsp,sdp",
		"--enable-parser=h264,hevc,mjpeg,av1",
		"--enable-libdav1d", "--pkg-config=pkg-config", "--pkg-config-flags=--static",
		"--enable-decoder=h264,hevc,mjpeg,libdav1d",
		"--enable-bsf=h264_mp4toannexb,hevc_mp4toannexb,extract_extradata",
		"--enable-filter=fps,scale,format,null,setpts,trim",
		"--enable-encoder=ppm,rawvideo",
		"--enable-muxer=image2pipe,rawvideo,mp4,mov",
	}
	switch tgt {
	case "darwin_arm64", "darwin_amd64":
		if runtime.GOOS != "darwin" {
			return nil, fmt.Errorf("%s: build on a Mac (VideoToolbox needs Apple's SDK)", tgt)
		}
		arch := map[string]string{"darwin_arm64": "arm64", "darwin_amd64": "x86_64"}[tgt]
		flags := "-arch " + arch + " -mmacosx-version-min=" + macOSMin
		args = append(args,
			"--arch="+arch, "--target-os=darwin",
			"--cc=clang", "--extra-cflags="+flags, "--extra-ldflags="+flags,
			"--enable-pthreads",
			"--enable-videotoolbox",
			"--enable-hwaccel=h264_videotoolbox,hevc_videotoolbox",
			"--enable-encoder=h264_videotoolbox",
		)
		if arch != hostArch() {
			args = append(args, "--enable-cross-compile")
		}
	case "windows_amd64":
		if runtime.GOOS == "windows" {
			return nil, errors.New("windows_amd64: cross-compile with mingw-w64 on Linux or macOS")
		}
		args = append(args,
			"--arch=x86_64", "--target-os=mingw32", "--enable-cross-compile",
			"--cross-prefix=x86_64-w64-mingw32-",
			// No libwinpthread or libgcc DLL beside ffmpeg.exe.
			"--extra-ldflags=-static",
			"--enable-w32threads",
			"--enable-d3d11va", "--enable-dxva2",
			"--enable-hwaccel=h264_d3d11va,h264_d3d11va2,hevc_d3d11va,hevc_d3d11va2,h264_dxva2,hevc_dxva2",
			"--enable-mediafoundation", "--enable-encoder=h264_mf",
		)
	case "linux_amd64", "linux_arm64":
		// VNVR Server: decoding runs on the CPU, so no hardware library.
		// Build in the oldest distribution to support (docs/release.md).
		if runtime.GOOS != "linux" {
			return nil, fmt.Errorf("%s: build on Linux", tgt)
		}
		arch := map[string]string{"linux_arm64": "aarch64", "linux_amd64": "x86_64"}[tgt]
		args = append(args, "--arch="+arch, "--target-os=linux", "--enable-pthreads")
		if tgt != "linux_"+runtime.GOARCH {
			args = append(args, "--enable-cross-compile", "--cross-prefix="+arch+"-linux-gnu-")
		}
	default:
		return nil, fmt.Errorf("unsupported target %q (darwin_arm64, darwin_amd64, windows_amd64, linux_amd64 or linux_arm64)", tgt)
	}
	for _, a := range args {
		if a == "--enable-gpl" || a == "--enable-nonfree" || a == "--enable-version3" {
			return nil, fmt.Errorf("%s would change the licence", a)
		}
	}
	return args, nil
}

func hostArch() string {
	if runtime.GOARCH == "amd64" {
		return "x86_64"
	}
	return runtime.GOARCH
}

func exeExt(tgt string) string {
	if strings.HasPrefix(tgt, "windows_") {
		return ".exe"
	}
	return ""
}

// checkTools fails early, with what to install, rather than deep in configure.
func checkTools(tgt string) error {
	need := []string{"make", "pkg-config", "python3"}
	switch tgt {
	case "darwin_arm64", "darwin_amd64":
		need = append(need, "clang")
		if tgt == "darwin_amd64" {
			need = append(need, "nasm")
		}
	case "windows_amd64":
		need = append(need, "x86_64-w64-mingw32-gcc", "nasm")
	case "linux_amd64", "linux_arm64":
		cc := "gcc"
		if tgt != "linux_"+runtime.GOARCH {
			cc = map[string]string{"linux_arm64": "aarch64", "linux_amd64": "x86_64"}[tgt] + "-linux-gnu-gcc"
		}
		need = append(need, cc)
		if tgt == "linux_amd64" {
			need = append(need, "nasm")
		}
	}
	var missing []string
	for _, n := range need {
		if _, err := exec.LookPath(n); err != nil {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s needs %s on PATH (macOS: brew install pkgconf nasm mingw-w64; Ubuntu: apt install pkg-config python3-venv nasm mingw-w64)", tgt, strings.Join(missing, ", "))
	}
	return nil
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "core", "third_party", "ffmpeg.lock")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("repository root not found; pass -root")
		}
		dir = parent
	}
}

var reKV = regexp.MustCompile(`^([A-Za-z0-9_]+)\s*=\s*"([^"]*)"\s*$`)

// parseLock reads the small TOML subset used by ffmpeg.lock.
func parseLock(b []byte) (lock, error) {
	var l lock
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		m := reKV.FindStringSubmatch(line)
		if m == nil {
			return l, fmt.Errorf("line %d: unexpected %q", i+1, line)
		}
		switch m[1] {
		case "version":
			l.Version = m[2]
		case "url":
			l.URL = m[2]
		case "sha256":
			l.SHA256 = m[2]
		default:
			return l, fmt.Errorf("line %d: unknown key %q", i+1, m[1])
		}
	}
	switch {
	case l.Version == "":
		return l, errors.New("version is required")
	case !strings.HasPrefix(l.URL, "https://") || !(strings.HasSuffix(l.URL, ".tar.gz") || strings.HasSuffix(l.URL, ".tar.xz")):
		return l, errors.New("url must be an https .tar.gz or .tar.xz")
	case !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(l.SHA256):
		return l, errors.New("sha256 must be 64 lowercase hex digits")
	}
	return l, nil
}

// source returns the verified tarball: path if it exists (or was given),
// else downloaded to path. A file with the wrong digest is an error, and a
// download with the wrong digest is not kept.
func source(path string, download bool, l lock) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && download {
		fmt.Printf("build-ffmpeg: downloading %s\n", l.URL)
		if data, err = fetch(l.URL); err != nil {
			return nil, err
		}
		if err := verify(data, l); err != nil {
			return nil, err
		}
		return data, writeFile(path, data, 0o644)
	}
	if err != nil {
		return nil, err
	}
	if err := verify(data, l); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return data, nil
}

func verify(data []byte, l lock) error {
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != l.SHA256 {
		return fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", filepath.Base(l.URL), got, l.SHA256)
	}
	return nil
}

func fetch(url string) ([]byte, error) {
	c := &http.Client{Timeout: 15 * time.Minute}
	resp, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSource+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSource {
		return nil, fmt.Errorf("GET %s: larger than %d bytes", url, maxSource)
	}
	return data, nil
}

// extract unpacks the tarball into dst, dropping its top directory
// (ffmpeg-x.y/). Entries that would land outside dst are refused.
func extract(data []byte, dst string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		_, rel, ok := strings.Cut(filepath.ToSlash(h.Name), "/")
		if !ok || rel == "" {
			continue
		}
		p := filepath.Join(dst, filepath.FromSlash(rel))
		if !strings.HasPrefix(p, dst+string(filepath.Separator)) {
			return fmt.Errorf("entry %q leaves the source directory", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o755|0o644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			// FFmpeg's tarball has none; refuse rather than follow one.
			return fmt.Errorf("unexpected symlink %q", h.Name)
		}
	}
}

func sh(dir string, env []string, args ...string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// licenseIsLGPL reads configure's verdict: FFmpeg writes the licence the
// chosen options impose into config.h.
func licenseIsLGPL(src string) error {
	b, err := os.ReadFile(filepath.Join(src, "config.h"))
	if err != nil {
		return err
	}
	m := regexp.MustCompile(`#define FFMPEG_LICENSE "([^"]*)"`).FindSubmatch(b)
	if m == nil {
		return errors.New("config.h has no FFMPEG_LICENSE")
	}
	if lic := string(m[1]); !strings.HasPrefix(lic, "LGPL version 2.1") {
		return fmt.Errorf("configured licence is %q, want LGPL version 2.1 or later", lic)
	}
	return nil
}

func licenseText(src string) ([]byte, error) {
	var b bytes.Buffer
	for _, f := range []string{"LICENSE.md", "COPYING.LGPLv2.1"} {
		raw, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "==== %s ====\n\n", f)
		b.Write(raw)
		b.WriteString("\n\n")
	}
	return b.Bytes(), nil
}

func configureNote(l, dav1d lock, tgt string, args []string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "FFmpeg %s for %s, licensed under the GNU Lesser General Public License v2.1 or later\n", l.Version, tgt)
	fmt.Fprintf(&b, "(see ffmpeg-LICENSE.txt). Built unmodified from:\n\n")
	fmt.Fprintf(&b, "  %s\n  SHA-256 %s\n\n", l.URL, l.SHA256)
	fmt.Fprintf(&b, "and dav1d %s (BSD-2-Clause, linked statically), built unmodified from:\n\n", dav1d.Version)
	fmt.Fprintf(&b, "  %s\n  SHA-256 %s\n\n", dav1d.URL, dav1d.SHA256)
	fmt.Fprintf(&b, "with scripts/build-ffmpeg of VNVR Desktop (https://github.com/vnvr-app/vnvr-desktop):\n\n")
	fmt.Fprintf(&b, "  ./configure %s\n  make ffmpeg%s\n", strings.Join(quoteAll(args), " "), exeExt(tgt))
	return b.Bytes()
}

func quoteAll(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \"'") {
			k, v, _ := strings.Cut(a, "=")
			a = k + "='" + v + "'"
		}
		out[i] = a
	}
	return out
}

// checkBinary runs the program when this machine can (same OS and
// architecture) and checks it reports LGPL with no GPL option, and on macOS
// that it links only system libraries.
func checkBinary(path, tgt string) error {
	if strings.HasPrefix(tgt, "darwin_") {
		out, err := exec.Command("otool", "-L", path).Output()
		if err != nil {
			return fmt.Errorf("otool -L: %w", err)
		}
		var bad []string
		for _, line := range strings.Split(string(out), "\n")[1:] {
			lib := strings.TrimSpace(line)
			if lib == "" {
				continue
			}
			if !strings.HasPrefix(lib, "/usr/lib/") && !strings.HasPrefix(lib, "/System/Library/") {
				bad = append(bad, lib)
			}
		}
		if len(bad) > 0 {
			return fmt.Errorf("%s links non-system libraries:\n  %s", path, strings.Join(bad, "\n  "))
		}
	}
	if tgt != runtime.GOOS+"_"+runtime.GOARCH {
		return nil
	}
	ver, err := exec.Command(path, "-hide_banner", "-buildconf").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s -buildconf: %w: %s", path, err, ver)
	}
	for _, bad := range []string{"--enable-gpl", "--enable-nonfree"} {
		if bytes.Contains(ver, []byte(bad)) {
			return fmt.Errorf("%s was configured with %s", path, bad)
		}
	}
	lic, err := exec.Command(path, "-hide_banner", "-L").CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s -L: %w", path, err)
	}
	if !bytes.Contains(lic, []byte("GNU Lesser General Public")) {
		return fmt.Errorf("%s -L does not report the LGPL:\n%s", path, lic)
	}
	return nil
}

// writeFile replaces path atomically, so a failed run never leaves half a file.
func writeFile(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ffmpeg-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
