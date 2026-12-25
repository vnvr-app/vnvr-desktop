package registry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func newReg(t *testing.T, check Checker) *Registry {
	t.Helper()
	dir := t.TempDir()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(dir, "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &Registry{Dir: filepath.Join(dir, "ai"), Store: st, Check: check}
}

func okCheck(calls *[]string) Checker {
	return func(_ context.Context, flag, arg string) (CheckResult, error) {
		*calls = append(*calls, flag)
		if flag == "-check-pack" {
			if _, err := os.Stat(filepath.Join(arg, manifestName)); err != nil {
				return CheckResult{OK: false, Error: "no manifest"}, nil
			}
		}
		return CheckResult{OK: true, Ms: 12}, nil
	}
}

func writePack(t *testing.T, m Manifest, model []byte) string {
	t.Helper()
	dir := t.TempDir()
	if model != nil {
		if err := os.WriteFile(filepath.Join(dir, m.File), model, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(filepath.Join(dir, manifestName), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func helmet() Manifest {
	return Manifest{Schema: 1, ID: "helmet", Name: "Helmet detector", Version: "1.0.0", License: "AGPL-3.0", File: "model.onnx", Format: "yolov8",
		Input: Input{Width: 640, Height: 640}, Labels: []string{"person", "helmet", "no-helmet"}, Classes: map[string]string{"person": "person", "no-helmet": "no-helmet"}}
}

func msg(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Message
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestPackLifecycle(t *testing.T) {
	ctx := context.Background()
	var calls []string
	r := newReg(t, okCheck(&calls))
	model := []byte("onnx-bytes")
	sum := sha256.Sum256(model)
	m := helmet()
	m.SHA256 = hex.EncodeToString(sum[:])
	src := writePack(t, m, model)

	d, err := r.AddPack(ctx, filepath.Join(src, manifestName))
	if err != nil {
		t.Fatal(err)
	}
	if d.ID != "helmet" || d.Kind != KindPack || d.Bytes != int64(len(model)) || strings.Join(d.Classes, ",") != "no-helmet,person" {
		t.Fatalf("pack: %+v", d)
	}
	if len(calls) != 1 || calls[0] != "-check-pack" {
		t.Fatalf("checks: %v", calls)
	}
	if _, err := r.AddPack(ctx, src); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate: %v", err)
	}
	list, _ := r.List(ctx)
	if len(list) != 2 || list[0].ID != BuiltinID || list[1].ID != "helmet" {
		t.Fatalf("list: %+v", list)
	}
	if r.Active(ctx) != BuiltinID {
		t.Fatal("builtin must be active by default")
	}
	if args, rt := r.Args(ctx); args != nil || !rt {
		t.Fatalf("builtin args: %v %v", args, rt)
	}
	if err := r.Select(ctx, "helmet"); err != nil {
		t.Fatal(err)
	}
	args, rt := r.Args(ctx)
	if len(args) != 2 || args[0] != "-detector" || !rt {
		t.Fatalf("pack args: %v %v", args, rt)
	}
	b, _ := os.ReadFile(args[1])
	if !strings.Contains(string(b), `"type":"pack"`) {
		t.Fatalf("detector.json: %s", b)
	}
	if err := r.Remove(ctx, "helmet"); !errors.Is(err, ErrInUse) {
		t.Fatalf("remove in use: %v", err)
	}
	if err := r.Remove(ctx, BuiltinID); !errors.Is(err, ErrBuiltin) {
		t.Fatalf("remove builtin: %v", err)
	}
	_ = r.Select(ctx, BuiltinID)
	if err := r.Remove(ctx, "helmet"); err != nil {
		t.Fatal(err)
	}
	if list, _ := r.List(ctx); len(list) != 1 {
		t.Fatalf("after remove: %+v", list)
	}
}

func TestPackRejected(t *testing.T) {
	ctx := context.Background()
	var calls []string
	r := newReg(t, okCheck(&calls))
	cases := map[string]func(m *Manifest) ([]byte, string){
		"sha256":    func(m *Manifest) ([]byte, string) { m.SHA256 = strings.Repeat("0", 64); return []byte("x"), "sha256" },
		"traversal": func(m *Manifest) ([]byte, string) { m.File = "../model.onnx"; return nil, "file must be" },
		"format":    func(m *Manifest) ([]byte, string) { m.Format = "detr"; return []byte("x"), "format" },
		"size":      func(m *Manifest) ([]byte, string) { m.Input.Width = 100; return []byte("x"), "divisible by 32" },
		"class": func(m *Manifest) ([]byte, string) {
			m.Classes = map[string]string{"helmet": "Hel met"}
			return []byte("x"), "Class names"
		},
		"label": func(m *Manifest) ([]byte, string) {
			m.Classes = map[string]string{"cat": "cat"}
			return []byte("x"), "does not have"
		},
		"builtin": func(m *Manifest) ([]byte, string) { m.ID = "builtin"; return []byte("x"), "id must" },
		"nofile":  func(m *Manifest) ([]byte, string) { return nil, "not in the folder" },
	}
	for name, f := range cases {
		m := helmet()
		model, want := f(&m)
		dir := writePack(t, m, model)
		if _, err := r.AddPack(ctx, dir); !strings.Contains(msg(err), want) {
			t.Errorf("%s: got %q, want %q", name, msg(err), want)
		}
	}
	if _, err := r.AddPack(ctx, "relative/dir"); err == nil {
		t.Error("relative path accepted")
	}
	// A pack the sidecar cannot load is not kept.
	r.Check = func(context.Context, string, string) (CheckResult, error) {
		return CheckResult{OK: false, Error: "output shape [1,84,8400] does not match 3 labels"}, nil
	}
	if _, err := r.AddPack(ctx, writePack(t, helmet(), []byte("x"))); !strings.Contains(msg(err), "did not load") {
		t.Fatalf("bad model: %v", err)
	}
	if list, _ := r.List(ctx); len(list) != 1 {
		t.Fatalf("failed pack kept: %+v", list)
	}
	ents, _ := os.ReadDir(r.packsDir())
	if len(ents) != 0 {
		t.Fatalf("temp folders left: %v", ents)
	}
}

func TestPlugins(t *testing.T) {
	ctx := context.Background()
	var calls []string
	r := newReg(t, okCheck(&calls))
	d, res, err := r.AddHTTP(ctx, Plugin{Name: "GPU box", URL: "http://192.168.1.50:32168/v1/vision/detection", Classes: map[string]string{"person": "person"}})
	if err != nil || !res.OK || d.ID != "gpu-box" || d.Kind != KindHTTP {
		t.Fatalf("add: %+v %+v %v", d, res, err)
	}
	d2, _, err := r.AddHTTP(ctx, Plugin{Name: "GPU box", URL: "http://127.0.0.1:5000/v1/vision/detection"})
	if err != nil || d2.ID != "gpu-box-2" {
		t.Fatalf("second: %+v %v", d2, err)
	}
	for _, u := range []string{"http://8.8.8.8/v1/vision/detection", "ftp://192.168.1.5/x", "http://user:pw@192.168.1.5/x", "http://[2001:4860::1]/x"} {
		if _, _, err := r.AddHTTP(ctx, Plugin{Name: "x", URL: u}); err == nil {
			t.Errorf("accepted %s", u)
		}
	}
	if _, _, err := r.AddHTTP(ctx, Plugin{Name: "x", URL: "http://192.168.1.5/x", TimeoutMs: 50}); err == nil {
		t.Error("timeout below 200 ms accepted")
	}
	if err := r.Select(ctx, "gpu-box"); err != nil {
		t.Fatal(err)
	}
	args, rt := r.Args(ctx)
	if len(args) != 2 || rt {
		t.Fatalf("http args: %v %v", args, rt)
	}
	if res, err := r.Test(ctx, "gpu-box"); err != nil || !res.OK {
		t.Fatalf("test: %+v %v", res, err)
	}
	if err := r.Remove(ctx, "gpu-box-2"); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remove missing: %v", err)
	}
}
