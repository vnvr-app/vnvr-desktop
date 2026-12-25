package assets

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The embedded copy must equal the repository's models/manifest.json.
func TestManifestMatchesRepository(t *testing.T) {
	repo, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "models", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(repo, manifestJSON) {
		t.Fatal("core/internal/ai/assets/manifest.json differs from models/manifest.json: copy it again")
	}
	m, err := parseManifest()
	if err != nil || len(m.Models) == 0 || len(m.OnnxRuntime.Targets) == 0 {
		t.Fatalf("manifest: %v %+v", err, m)
	}
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func tgz(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func fakeManifest(t *testing.T, badModel bool) (requests *int) {
	t.Helper()
	model := bytes.Repeat([]byte("m"), 5000)
	lib := []byte("not really a library")
	archive := tgz(t, "rt/lib/libfake.so", lib)
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		switch r.URL.Path {
		case "/model.onnx":
			_, _ = w.Write(model)
		case "/rt.tgz":
			w.Header().Set("Content-Length", fmt.Sprint(len(archive)))
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	want := sum(model)
	if badModel {
		want = sum([]byte("something else"))
	}
	old := manifestJSON
	manifestJSON = fmt.Appendf(nil, `{"models":[{"file":"m.onnx","url":%q,"sha256":%q,"size":%d}],
		"onnxruntime":{"version":"0","targets":{"test_x":{"url":%q,"sha256":%q,"lib":"rt/lib/libfake.so","as":"libfake.so"}}}}`,
		srv.URL+"/model.onnx", want, len(model), srv.URL+"/rt.tgz", sum(archive))
	t.Cleanup(func() { manifestJSON = old })
	return &n
}

func TestInstall(t *testing.T) {
	reqs := fakeManifest(t, false)
	dir := t.TempDir()
	in := &Installer{Dir: dir, Target: "test_x"}
	if in.Ready() || in.Progress().State != "idle" || !in.Supported() {
		t.Fatal("ready before install")
	}
	done := make(chan Progress, 1)
	in.OnChange = func(p Progress) {
		if p.State == "done" || p.State == "failed" {
			select {
			case done <- p:
			default:
			}
		}
	}
	in.Start(context.Background())
	select {
	case p := <-done:
		if p.State != "done" || p.Received == 0 || p.Received != p.Total {
			t.Fatalf("progress %+v", p)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("install did not finish")
	}
	if !in.Ready() {
		t.Fatal("not ready after install")
	}
	args := in.Args()
	if len(args) != 4 || args[1] != filepath.Join(dir, "models") || args[3] != filepath.Join(dir, "libfake.so") {
		t.Fatalf("args %v", args)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "libfake.so")); err != nil || string(b) != "not really a library" {
		t.Fatalf("library %q %v", b, err)
	}
	// Already there: nothing is fetched again.
	before := *reqs
	in.Start(context.Background())
	if in.Progress().State != "done" || *reqs != before {
		t.Fatalf("second start fetched again (%d -> %d)", before, *reqs)
	}
}

func TestInstallRejectsWrongDigest(t *testing.T) {
	fakeManifest(t, true)
	dir := t.TempDir()
	in := &Installer{Dir: dir, Target: "test_x"}
	if err := in.Install(context.Background()); err == nil {
		t.Fatal("a file with the wrong SHA-256 was accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "models", "m.onnx")); err == nil {
		t.Fatal("a rejected file was written")
	}
	if in.Ready() {
		t.Fatal("ready after a failed install")
	}
}

func TestUnsupportedTarget(t *testing.T) {
	in := &Installer{Dir: t.TempDir(), Target: "plan9_mips"}
	if in.Supported() || in.Install(context.Background()) == nil {
		t.Fatal("an unknown target was accepted")
	}
}

// An installed app keeps the models and runtime next to vnvr-ai, in ai/
// beside it (Windows) or in the bundle's Resources/ai (macOS).
func TestBundledLooksInAppFolders(t *testing.T) {
	m, err := parseManifest()
	if err != nil {
		t.Fatal(err)
	}
	tg, ok := m.OnnxRuntime.Targets[runtime.GOOS+"_"+runtime.GOARCH]
	if !ok {
		t.Skip("no ONNX Runtime for this platform")
	}
	put := func(dir string) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, e := range m.Models {
			if err := os.WriteFile(filepath.Join(dir, e.File), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, tg.As), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// macOS: models in Resources/ai, the library in Frameworks.
	app := t.TempDir()
	exe := filepath.Join(app, "Contents", "MacOS")
	put(filepath.Join(exe, "..", "Resources", "ai"))
	if err := os.Remove(filepath.Join(exe, "..", "Resources", "ai", tg.As)); err != nil {
		t.Fatal(err)
	}
	if Bundled(exe) {
		t.Fatal("bundled without the library")
	}
	fw := filepath.Join(exe, "..", "Frameworks")
	if err := os.MkdirAll(fw, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fw, tg.As), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !Bundled(exe) {
		t.Fatal("library in Frameworks not found")
	}

	for _, rel := range []string{".", "ai", filepath.Join("..", "Resources", "ai")} {
		app := t.TempDir()
		exe := filepath.Join(app, "Contents", "MacOS")
		if err := os.MkdirAll(exe, 0o755); err != nil {
			t.Fatal(err)
		}
		if Bundled(exe) {
			t.Fatalf("%s: bundled before any file", rel)
		}
		put(filepath.Join(exe, rel))
		if !Bundled(exe) {
			t.Errorf("%s: not found", rel)
		}
	}
}

// Models marked "shippable": false (the plate OCR, whose weights licence is
// not settled) are never downloaded by the app; the plate detector trained
// in vnvr-models is.
func TestManifestSkipsUnshippable(t *testing.T) {
	m, err := parseManifest()
	if err != nil {
		t.Fatal(err)
	}
	det, ocr := false, false
	for _, e := range m.Models {
		if e.File == "cct_s_v2_global.onnx" {
			t.Fatalf("%s: OCR weights with an unwritten licence are back in the manifest", e.File)
		}
		if strings.Contains(e.File, "license-plates") {
			t.Fatalf("%s: the GPL-trained plate detector is back in the manifest", e.File)
		}
		det = det || e.File == "vnvr_plate_yolox_nano_416.onnx"
		ocr = ocr || e.File == "vnvr_plate_ocr_v1.onnx"
	}
	if !det || !ocr {
		t.Fatalf("plate models not downloaded: detector %v, OCR %v", det, ocr)
	}
}
