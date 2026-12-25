package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseRepoLock(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "core", "third_party", "go2rtc.lock"))
	if err != nil {
		t.Fatal(err)
	}
	l, err := parseLock(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"windows_amd64", "darwin_arm64", "darwin_amd64", "linux_arm64"} {
		if _, ok := l.Targets[n]; !ok {
			t.Errorf("missing target %s", n)
		}
	}
}

func TestMismatchWritesNothing(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "core", "third_party"), 0o755); err != nil {
		t.Fatal(err)
	}
	lock := "version = \"v0\"\nbase_url = \"https://example.invalid/\"\n[targets]\nlinux_amd64 = { file = \"go2rtc_linux_amd64\", sha256 = \"" + strings.Repeat("0", 64) + "\" }\n"
	os.WriteFile(filepath.Join(root, "core", "third_party", "go2rtc.lock"), []byte(lock), 0o644)
	asset := filepath.Join(t.TempDir(), "asset")
	os.WriteFile(asset, []byte("not go2rtc"), 0o644)
	err := run(root, "linux_amd64", false, asset)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("want mismatch, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "core", "third_party", "bin")); !os.IsNotExist(err) {
		t.Fatalf("bin dir was created: %v", err)
	}
}
