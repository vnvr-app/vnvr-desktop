package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

// Build tools of dav1d, installed in a private venv when missing.
const (
	mesonVersion = "1.8.2"
	ninjaVersion = "1.13.0"
)

// buildDav1d builds the static dav1d of core/third_party/dav1d.lock for tgt
// and returns where it is installed, with its licence as COPYING. The caller
// removes it.
func buildDav1d(root, work, tgt string, jobs int, keep bool) (string, lock, error) {
	lockPath := filepath.Join(root, "core", "third_party", "dav1d.lock")
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return "", lock{}, err
	}
	l, err := parseLock(raw)
	if err != nil {
		return "", l, fmt.Errorf("%s: %w", lockPath, err)
	}
	cross, err := crossFile(tgt)
	if err != nil {
		return "", l, err
	}
	tarball := filepath.Join(work, filepath.Base(l.URL))
	if _, err := source(tarball, true, l); err != nil {
		return "", l, err
	}
	src := filepath.Join(work, "dav1d-"+l.Version+"-"+tgt)
	prefix := src + "-install"
	for _, d := range []string{src, prefix} {
		if err := os.RemoveAll(d); err != nil {
			return "", l, err
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			return "", l, err
		}
	}
	// The system's tar: Go's library reads no xz. The digest was checked.
	if err := sh(work, nil, "tar", "-xJf", tarball, "-C", src, "--strip-components=1"); err != nil {
		return "", l, fmt.Errorf("extract: %w", err)
	}
	meson, env, err := mesonTool(work)
	if err != nil {
		return "", l, err
	}
	cf := filepath.Join(src, "vnvr-cross.ini")
	if err := os.WriteFile(cf, []byte(cross), 0o644); err != nil {
		return "", l, err
	}
	if err := sh(src, env, meson, "setup", "build", "--cross-file", cf, "--prefix", prefix, "--libdir", "lib",
		"--buildtype", "release", "--default-library", "static",
		"-Denable_tools=false", "-Denable_tests=false"); err != nil {
		return "", l, fmt.Errorf("meson setup: %w", err)
	}
	if err := sh(src, env, meson, "compile", "-C", "build", "-j", strconv.Itoa(max(jobs, 1))); err != nil {
		return "", l, fmt.Errorf("meson compile: %w", err)
	}
	if err := sh(src, env, meson, "install", "-C", "build", "--quiet"); err != nil {
		return "", l, fmt.Errorf("meson install: %w", err)
	}
	lic, err := os.ReadFile(filepath.Join(src, "COPYING"))
	if err != nil {
		return "", l, err
	}
	if err := os.WriteFile(filepath.Join(prefix, "COPYING"), lic, 0o644); err != nil {
		return "", l, err
	}
	if !keep {
		if err := os.RemoveAll(src); err != nil {
			return "", l, err
		}
	}
	return prefix, l, nil
}

// mesonTool is meson and the environment it runs in: the ones on PATH, else
// pinned versions in a venv under work.
func mesonTool(work string) (string, []string, error) {
	if m, err := exec.LookPath("meson"); err == nil {
		if _, err := exec.LookPath("ninja"); err == nil {
			return m, nil, nil
		}
	}
	venv := filepath.Join(work, "meson-"+mesonVersion+"-ninja-"+ninjaVersion)
	bin := filepath.Join(venv, "bin")
	if _, err := os.Stat(filepath.Join(bin, "ninja")); err != nil {
		if err := sh(work, nil, "python3", "-m", "venv", venv); err != nil {
			return "", nil, fmt.Errorf("python3 -m venv (Ubuntu: apt install python3-venv): %w", err)
		}
		if err := sh(work, nil, filepath.Join(bin, "python"), "-m", "pip", "install", "--quiet", "--disable-pip-version-check",
			"meson=="+mesonVersion, "ninja=="+ninjaVersion); err != nil {
			return "", nil, fmt.Errorf("install meson: %w", err)
		}
	}
	return filepath.Join(bin, "meson"), []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}, nil
}

// crossFile is meson's description of the target. It is used for the build
// machine's own target too, so every build has the same flags.
func crossFile(tgt string) (string, error) {
	mac := func(arch, cpu string) string {
		flags := fmt.Sprintf("['-arch', '%s', '-mmacosx-version-min=%s']", arch, macOSMin)
		return fmt.Sprintf(`[binaries]
c = 'clang'
ar = 'ar'
strip = 'strip'
pkg-config = 'pkg-config'

[built-in options]
c_args = %s
c_link_args = %s

[host_machine]
system = 'darwin'
cpu_family = '%s'
cpu = '%s'
endian = 'little'
`, flags, flags, cpu, cpu)
	}
	linux := func(arch string, cross bool) string {
		p := ""
		if cross {
			p = arch + "-linux-gnu-"
		}
		return fmt.Sprintf(`[binaries]
c = '%sgcc'
ar = '%sar'
strip = '%sstrip'
pkg-config = 'pkg-config'

[host_machine]
system = 'linux'
cpu_family = '%s'
cpu = '%s'
endian = 'little'
`, p, p, p, arch, arch)
	}
	switch tgt {
	case "linux_amd64", "linux_arm64":
		if runtime.GOOS != "linux" {
			return "", fmt.Errorf("%s: build on Linux", tgt)
		}
		arch := map[string]string{"linux_arm64": "aarch64", "linux_amd64": "x86_64"}[tgt]
		return linux(arch, tgt != "linux_"+runtime.GOARCH), nil
	case "darwin_arm64", "darwin_amd64":
		if runtime.GOOS != "darwin" {
			return "", fmt.Errorf("%s: build on a Mac", tgt)
		}
		if tgt == "darwin_arm64" {
			return mac("arm64", "aarch64"), nil
		}
		return mac("x86_64", "x86_64"), nil
	case "windows_amd64":
		return `[binaries]
c = 'x86_64-w64-mingw32-gcc'
ar = 'x86_64-w64-mingw32-ar'
strip = 'x86_64-w64-mingw32-strip'
windres = 'x86_64-w64-mingw32-windres'
pkg-config = 'pkg-config'

[host_machine]
system = 'windows'
cpu_family = 'x86_64'
cpu = 'x86_64'
endian = 'little'
`, nil
	}
	return "", fmt.Errorf("unsupported target %q", tgt)
}
