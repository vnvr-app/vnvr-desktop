// Command fetch-go2rtc downloads the go2rtc release pinned in
// core/third_party/go2rtc.lock, verifies its SHA-256 and extracts the binary
// to core/third_party/bin/<goos>_<goarch>/go2rtc[.exe].
//
// Usage (from the repository root):
//
//	go -C scripts/fetch-go2rtc run . [-target darwin_arm64] [-all] [-root ../..]
//
// The script exits non-zero and leaves nothing behind when a digest does not
// match. It only uses the Go standard library.
package main

import (
	"archive/tar"
	"archive/zip"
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
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// maxAsset bounds the download size; go2rtc assets are ~10-20 MB.
const maxAsset = 200 << 20

type target struct {
	File   string
	SHA256 string
}

type lock struct {
	Version string
	BaseURL string
	Targets map[string]target
}

func main() {
	var (
		root    = flag.String("root", "", "repository root (default: found by walking up from the working directory)")
		tgt     = flag.String("target", runtime.GOOS+"_"+runtime.GOARCH, "target as <goos>_<goarch>")
		all     = flag.Bool("all", false, "fetch every target in the lock file")
		archive = flag.String("archive", "", "use this local file instead of downloading (still verified)")
	)
	flag.Parse()
	if err := run(*root, *tgt, *all, *archive); err != nil {
		fmt.Fprintln(os.Stderr, "fetch-go2rtc:", err)
		os.Exit(1)
	}
}

func run(root, tgt string, all bool, archive string) error {
	if root == "" {
		var err error
		if root, err = findRoot(); err != nil {
			return err
		}
	}
	lockPath := filepath.Join(root, "core", "third_party", "go2rtc.lock")
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return err
	}
	l, err := parseLock(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", lockPath, err)
	}
	names := []string{tgt}
	if all {
		if archive != "" {
			return errors.New("-archive cannot be used with -all")
		}
		names = names[:0]
		for n := range l.Targets {
			names = append(names, n)
		}
		sort.Strings(names)
	}
	for _, n := range names {
		t, ok := l.Targets[n]
		if !ok {
			return fmt.Errorf("target %q is not in the lock file", n)
		}
		out, err := fetch(root, l, n, t, archive)
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		fmt.Printf("%s go2rtc %s -> %s\n", n, l.Version, out)
	}
	return nil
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

var (
	reKV     = regexp.MustCompile(`^([A-Za-z0-9_]+)\s*=\s*"([^"]*)"\s*$`)
	reTarget = regexp.MustCompile(`^([a-z0-9]+_[a-z0-9]+)\s*=\s*\{\s*file\s*=\s*"([^"]+)"\s*,\s*sha256\s*=\s*"([0-9a-f]{64})"\s*\}\s*$`)
)

// parseLock reads the small TOML subset used by go2rtc.lock.
func parseLock(b []byte) (lock, error) {
	l := lock{Targets: map[string]target{}}
	section := ""
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.Trim(line, "[]")
			continue
		}
		switch section {
		case "":
			m := reKV.FindStringSubmatch(line)
			if m == nil {
				return l, fmt.Errorf("line %d: unexpected %q", i+1, line)
			}
			switch m[1] {
			case "version":
				l.Version = m[2]
			case "base_url":
				l.BaseURL = m[2]
			}
		case "targets":
			m := reTarget.FindStringSubmatch(line)
			if m == nil {
				return l, fmt.Errorf("line %d: bad target %q", i+1, line)
			}
			l.Targets[m[1]] = target{File: m[2], SHA256: m[3]}
		default:
			return l, fmt.Errorf("line %d: unknown section %q", i+1, section)
		}
	}
	if l.Version == "" || !strings.HasPrefix(l.BaseURL, "https://") || len(l.Targets) == 0 {
		return l, errors.New("version, https base_url and targets are required")
	}
	return l, nil
}

func fetch(root string, l lock, name string, t target, archive string) (string, error) {
	var data []byte
	var err error
	if archive != "" {
		data, err = os.ReadFile(archive)
	} else {
		data, err = download(l.BaseURL + t.File)
	}
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != t.SHA256 {
		return "", fmt.Errorf("SHA-256 mismatch for %s: got %s, want %s", t.File, got, t.SHA256)
	}
	exe := "go2rtc"
	if strings.HasPrefix(name, "windows_") {
		exe = "go2rtc.exe"
	}
	bin, err := extract(t.File, data, exe)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "core", "third_party", "bin", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	out := filepath.Join(dir, exe)
	tmp, err := os.CreateTemp(dir, ".go2rtc-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Chmod(0o755); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), out); err != nil {
		return "", err
	}
	return out, nil
}

func download(url string) ([]byte, error) {
	c := &http.Client{Timeout: 5 * time.Minute}
	resp, err := c.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAsset+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAsset {
		return nil, fmt.Errorf("GET %s: asset larger than %d bytes", url, maxAsset)
	}
	return data, nil
}

// extract returns the go2rtc executable from a verified asset.
func extract(file string, data []byte, exe string) ([]byte, error) {
	switch {
	case strings.HasSuffix(file, ".zip"):
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if !isExe(f.Name) || f.FileInfo().IsDir() {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, maxAsset))
		}
	case strings.HasSuffix(file, ".tar.gz"):
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			if h.Typeflag == tar.TypeReg && isExe(h.Name) {
				return io.ReadAll(io.LimitReader(tr, maxAsset))
			}
		}
	default:
		// Linux assets are the bare executable.
		return data, nil
	}
	return nil, fmt.Errorf("%s not found in %s", exe, file)
}

// isExe matches the executable inside a release archive, which is named
// go2rtc_<os>_<arch>[.exe] (or plain go2rtc[.exe] in older releases).
func isExe(name string) bool {
	b := strings.TrimSuffix(path.Base(name), ".exe")
	return b == "go2rtc" || strings.HasPrefix(b, "go2rtc_")
}
