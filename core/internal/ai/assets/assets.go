// Package assets downloads what vnvr-ai needs and the installer does not
// ship: the YOLOX models and the ONNX Runtime library listed in
// manifest.json (a copy of models/manifest.json, kept equal by a test).
//
// Nothing is fetched until the user turns AI on for a camera. Every file is
// checked against its pinned SHA-256 before it is written, and written
// atomically, so a half-finished download is never used.
package assets

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed manifest.json
var manifestJSON []byte

// maxAsset bounds one download (the Windows runtime zip is ~70 MB).
const maxAsset = 200 << 20

type modelEntry struct {
	File   string `json:"file"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	// Shippable false marks a model used for tests on dev machines only
	// (scripts/fetch-ai fetches it); the app never downloads it.
	Shippable *bool `json:"shippable"`
}

type runtimeTarget struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Lib    string `json:"lib"`
	As     string `json:"as"`
}

type manifest struct {
	Models      []modelEntry `json:"models"`
	OnnxRuntime struct {
		Version string                   `json:"version"`
		Targets map[string]runtimeTarget `json:"targets"`
	} `json:"onnxruntime"`
}

func parseManifest() (*manifest, error) {
	var m manifest
	if err := json.Unmarshal(manifestJSON, &m); err != nil {
		return nil, err
	}
	ship := m.Models[:0]
	for _, e := range m.Models {
		if e.Shippable == nil || *e.Shippable {
			ship = append(ship, e)
		}
	}
	m.Models = ship
	return &m, nil
}

// Progress is the state of the download, for the UI.
type Progress struct {
	// State is "idle", "downloading", "done" or "failed".
	State    string `json:"state"`
	Received int64  `json:"received"`
	Total    int64  `json:"total"` // 0 until known
	Error    string `json:"error,omitempty"`
}

// Installer keeps the files in Dir (<data>/ai). Safe for concurrent use.
type Installer struct {
	Dir    string
	Target string       // <goos>_<goarch>; empty: this machine
	Client *http.Client // nil: a client with a 10-minute timeout
	// OnChange is called after every progress step and at the end.
	OnChange func(Progress)

	mu       sync.Mutex
	progress Progress
	running  bool
}

func (in *Installer) target() string {
	if in.Target != "" {
		return in.Target
	}
	return runtime.GOOS + "_" + runtime.GOARCH
}

func (in *Installer) modelDir() string { return filepath.Join(in.Dir, "models") }

func (in *Installer) libPath(t runtimeTarget) string { return filepath.Join(in.Dir, t.As) }

// Ready reports whether every file is in Dir (sizes and the runtime's
// archive stamp are checked; contents were checked when written).
func (in *Installer) Ready() bool {
	m, err := parseManifest()
	if err != nil {
		return false
	}
	for _, e := range m.Models {
		fi, err := os.Stat(filepath.Join(in.modelDir(), e.File))
		if err != nil || (e.Size > 0 && fi.Size() != e.Size) {
			return false
		}
	}
	t, ok := m.OnnxRuntime.Targets[in.target()]
	if !ok {
		return false
	}
	return in.libReady(t)
}

func (in *Installer) libReady(t runtimeTarget) bool {
	b, err := os.ReadFile(in.libPath(t) + ".sha256")
	if err != nil || strings.TrimSpace(string(b)) != t.SHA256 {
		return false
	}
	_, err = os.Stat(in.libPath(t))
	return err == nil
}

// Args are vnvr-ai's arguments for the files in Dir.
func (in *Installer) Args() []string {
	m, err := parseManifest()
	if err != nil {
		return nil
	}
	t, ok := m.OnnxRuntime.Targets[in.target()]
	if !ok {
		return nil
	}
	return []string{"-models", in.modelDir(), "-ort", in.libPath(t)}
}

// Remove deletes the downloaded models and ONNX Runtime library (the AI
// page's "Remove AI files"); they are fetched again on next use.
func (in *Installer) Remove() error {
	if err := os.RemoveAll(in.modelDir()); err != nil {
		return err
	}
	if m, err := parseManifest(); err == nil {
		if t, ok := m.OnnxRuntime.Targets[in.target()]; ok {
			if err := os.Remove(in.libPath(t)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	in.changed()
	return nil
}

// Dirs are the folders that may hold vnvr-ai's models and ONNX Runtime
// library in an installed app, given vnvr-ai's own folder: that folder, ai/
// inside it (Windows installer), or the bundle's Resources/ai (macOS, where
// Contents/MacOS holds only executables).
func Dirs(dir string) []string {
	return []string{dir, filepath.Join(dir, "ai"), filepath.Join(dir, "..", "Resources", "ai")}
}

// LibDirs are where the ONNX Runtime library may be: Dirs, then the macOS
// bundle's Frameworks (where it is signed with the app).
func LibDirs(dir string) []string {
	return append(Dirs(dir), filepath.Join(dir, "..", "Frameworks"))
}

// Bundled reports whether the app ships the models and the ONNX Runtime
// library with vnvr-ai (dir is its folder; see Dirs), as in development or
// a full installer, so nothing has to be downloaded.
func Bundled(dir string) bool {
	m, err := parseManifest()
	if err != nil {
		return false
	}
	t, ok := m.OnnxRuntime.Targets[runtime.GOOS+"_"+runtime.GOARCH]
	if !ok {
		return false
	}
	models := false
	for _, d := range Dirs(dir) {
		if hasModels(d, m.Models) {
			models = true
			break
		}
	}
	if !models {
		return false
	}
	for _, d := range LibDirs(dir) {
		if _, err := os.Stat(filepath.Join(d, t.As)); err == nil {
			return true
		}
	}
	return false
}

func hasModels(dir string, models []modelEntry) bool {
	for _, e := range models {
		if _, err := os.Stat(filepath.Join(dir, e.File)); err != nil {
			return false
		}
	}
	return true
}

// Supported reports whether a runtime is pinned for this machine.
func (in *Installer) Supported() bool {
	m, err := parseManifest()
	if err != nil {
		return false
	}
	_, ok := m.OnnxRuntime.Targets[in.target()]
	return ok
}

// Progress returns the current state.
func (in *Installer) Progress() Progress {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.progress.State == "" {
		if in.Ready() {
			return Progress{State: "done"}
		}
		return Progress{State: "idle"}
	}
	return in.progress
}

// Start downloads in the background unless a download is already running
// or the files are there. ctx ends it early.
func (in *Installer) Start(ctx context.Context) {
	in.mu.Lock()
	if in.running {
		in.mu.Unlock()
		return
	}
	if in.Ready() {
		in.progress = Progress{State: "done"}
		in.mu.Unlock()
		return
	}
	in.running = true
	in.progress = Progress{State: "downloading"}
	in.mu.Unlock()
	in.changed()
	go func() {
		err := in.Install(ctx)
		in.mu.Lock()
		in.running = false
		if err != nil {
			in.progress.State, in.progress.Error = "failed", err.Error()
		} else {
			in.progress = Progress{State: "done", Received: in.progress.Total, Total: in.progress.Total}
		}
		in.mu.Unlock()
		in.changed()
	}()
}

func (in *Installer) changed() {
	if in.OnChange != nil {
		in.OnChange(in.Progress())
	}
}

func (in *Installer) add(received, total int64) {
	in.mu.Lock()
	in.progress.Received += received
	in.progress.Total += total
	in.mu.Unlock()
}

// Install downloads what is missing and returns when done.
func (in *Installer) Install(ctx context.Context) error {
	m, err := parseManifest()
	if err != nil {
		return err
	}
	t, ok := m.OnnxRuntime.Targets[in.target()]
	if !ok {
		return fmt.Errorf("AI detection is not available for %s", in.target())
	}
	var todo []modelEntry
	for _, e := range m.Models {
		if ok, _ := matches(filepath.Join(in.modelDir(), e.File), e.SHA256); !ok {
			todo = append(todo, e)
			in.add(0, e.Size)
		}
	}
	needLib := !in.libReady(t)
	for _, e := range todo {
		b, err := in.download(ctx, e.URL, e.SHA256, e.Size > 0)
		if err != nil {
			return fmt.Errorf("%s: %w", e.File, err)
		}
		if err := writeFile(filepath.Join(in.modelDir(), e.File), b, 0o644); err != nil {
			return err
		}
	}
	if !needLib {
		return nil
	}
	archive, err := in.download(ctx, t.URL, t.SHA256, false)
	if err != nil {
		return fmt.Errorf("onnxruntime: %w", err)
	}
	lib, err := extract(archive, t.URL, t.Lib)
	if err != nil {
		return fmt.Errorf("onnxruntime: %w", err)
	}
	if err := writeFile(in.libPath(t), lib, 0o755); err != nil {
		return err
	}
	// The archive's digest is pinned, not the library's: remember which
	// archive the library came from.
	return writeFile(in.libPath(t)+".sha256", []byte(t.SHA256+"\n"), 0o644)
}

type counter struct {
	in *Installer
	n  int64
	at time.Time
}

func (c *counter) Write(p []byte) (int, error) {
	c.in.add(int64(len(p)), 0)
	c.n += int64(len(p))
	if time.Since(c.at) > 250*time.Millisecond {
		c.at = time.Now()
		c.in.changed()
	}
	return len(p), nil
}

// download fetches url and fails unless its SHA-256 is want. sized says the
// total was already counted from the manifest; otherwise Content-Length is.
func (in *Installer) download(ctx context.Context, url, want string, sized bool) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	c := in.Client
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Minute}
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	if !sized && resp.ContentLength > 0 {
		in.add(0, resp.ContentLength)
	}
	var buf bytes.Buffer
	n, err := io.Copy(io.MultiWriter(&buf, &counter{in: in}), io.LimitReader(resp.Body, maxAsset+1))
	if err != nil {
		return nil, err
	}
	if n > maxAsset {
		return nil, errors.New("download: larger than expected")
	}
	h := sha256.Sum256(buf.Bytes())
	if got := hex.EncodeToString(h[:]); got != want {
		return nil, errors.New("download: file does not match its pinned SHA-256")
	}
	return buf.Bytes(), nil
}

func matches(p, sum string) (bool, error) {
	f, err := os.Open(p)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == sum, nil
}

// extract returns one file from a .tgz or .zip archive.
func extract(archive []byte, url, name string) ([]byte, error) {
	switch {
	case strings.HasSuffix(url, ".zip"):
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if path.Clean(f.Name) != name {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, maxAsset))
		}
	case strings.HasSuffix(url, ".tgz"), strings.HasSuffix(url, ".tar.gz"):
		gz, err := gzip.NewReader(bytes.NewReader(archive))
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
			if path.Clean(h.Name) == name && h.Typeflag == tar.TypeReg {
				return io.ReadAll(io.LimitReader(tr, maxAsset))
			}
		}
	default:
		return nil, fmt.Errorf("unknown archive type: %s", url)
	}
	return nil, fmt.Errorf("%s not in archive", name)
}

// writeFile writes atomically (temp file, then rename).
func writeFile(p string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
