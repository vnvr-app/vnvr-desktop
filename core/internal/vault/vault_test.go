package vault

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// conformance runs the same checks against every backend.
func conformance(t *testing.T, v Vault) {
	t.Helper()
	key := fmt.Sprintf("test/%d", time.Now().UnixNano())
	t.Cleanup(func() { _ = v.Delete(key); _ = v.Delete(key + "-empty") })

	if _, err := v.Get(key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing: got %v, want ErrNotFound", err)
	}
	if err := v.Put(key, []byte("s3cret")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := v.Get(key)
	if err != nil || string(got) != "s3cret" {
		t.Fatalf("Get: %q %v", got, err)
	}
	if err := v.Put(key, []byte("second")); err != nil {
		t.Fatalf("Put overwrite: %v", err)
	}
	if got, _ := v.Get(key); string(got) != "second" {
		t.Fatalf("overwrite: got %q", got)
	}
	if err := v.Put(key+"-empty", nil); err != nil {
		t.Fatalf("Put empty: %v", err)
	}
	if got, err := v.Get(key + "-empty"); err != nil || len(got) != 0 {
		t.Fatalf("Get empty: %q %v", got, err)
	}
	if err := v.Delete(key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := v.Delete(key); err != nil {
		t.Fatalf("Delete twice: %v", err)
	}
	if _, err := v.Get(key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get after delete: %v", err)
	}
	if err := v.Put("", []byte("x")); err == nil {
		t.Fatal("empty key accepted")
	}
}

func TestNative(t *testing.T) {
	if os.Getenv("VNVR_SKIP_NATIVE_VAULT") != "" {
		t.Skip("VNVR_SKIP_NATIVE_VAULT set")
	}
	// On macOS every new test binary is a new program to the Keychain, so
	// this test made macOS ask for the login password ("vault.test wants to
	// use your confidential information") on each run. Opt in there.
	if runtime.GOOS == "darwin" && os.Getenv("VNVR_TEST_KEYCHAIN") == "" {
		t.Skip("macOS Keychain test is opt-in: set VNVR_TEST_KEYCHAIN=1")
	}
	v, err := Open(Options{Dir: t.TempDir(), Service: "app.vnvr.core.test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("native backend: %s", Native)
	conformance(t, v)
}

func TestFileVaultKeyFile(t *testing.T) {
	dir := t.TempDir()
	v, err := OpenFileVault(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	conformance(t, v)

	// Reopen with the same key file: secrets survive.
	if err := v.Put("device/abc", []byte("pw")); err != nil {
		t.Fatal(err)
	}
	v2, err := OpenFileVault(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := v2.Get("device/abc"); err != nil || string(got) != "pw" {
		t.Fatalf("reopen: %q %v", got, err)
	}
	// The plaintext must not be on disk.
	if err := v2.Put("device/m", []byte("plaintext-marker")); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "secrets", "*"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if bytes.Contains(b, []byte("plaintext-marker")) {
			t.Fatalf("plaintext in %s", f)
		}
	}
}

func TestFileVaultPassphrase(t *testing.T) {
	dir := t.TempDir()
	v, err := OpenFileVault(Options{Dir: dir, Passphrase: []byte("correct horse")})
	if err != nil {
		t.Fatal(err)
	}
	conformance(t, v)
	if err := v.Put("device/x", []byte("hunter2")); err != nil {
		t.Fatal(err)
	}
	wrong, err := OpenFileVault(Options{Dir: dir, Passphrase: []byte("wrong")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrong.Get("device/x"); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong passphrase: %v", err)
	}
}

func TestFileVaultKeyBinding(t *testing.T) {
	dir := t.TempDir()
	v, err := OpenFileVault(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("device/a", []byte("one")); err != nil {
		t.Fatal(err)
	}
	pa, _ := v.path("device/a")
	pb, _ := v.path("device/b")
	b, _ := os.ReadFile(pa)
	if err := os.WriteFile(pb, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Get("device/b"); err == nil {
		t.Fatal("secret file renamed to another key still opened")
	}
}

func TestFileVaultPerms(t *testing.T) {
	if isWindows {
		t.Skip("unix permissions")
	}
	dir := t.TempDir()
	v, err := OpenFileVault(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("k", []byte("v")); err != nil {
		t.Fatal(err)
	}
	p, _ := v.path("k")
	for _, f := range []string{p, filepath.Join(dir, "vault.key")} {
		st, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v", f, st.Mode().Perm())
		}
	}
}

func TestMigratingVault(t *testing.T) {
	newFV := func() *FileVault {
		v, err := OpenFileVault(Options{Dir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	primary, legacy := newFV(), newFV()
	conformance(t, NewMigratingVault(newFV(), newFV()))

	if err := legacy.Put("device/old", []byte("pw")); err != nil {
		t.Fatal(err)
	}
	v := NewMigratingVault(primary, legacy)
	if got, err := v.Get("device/old"); err != nil || string(got) != "pw" {
		t.Fatalf("legacy read = %q, %v", got, err)
	}
	// Moved: now in primary, gone from legacy.
	if got, err := primary.Get("device/old"); err != nil || string(got) != "pw" {
		t.Fatalf("primary after move = %q, %v", got, err)
	}
	if _, err := legacy.Get("device/old"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy after move: %v, want ErrNotFound", err)
	}
	// A newer value in primary wins over a stale legacy one.
	legacy.Put("device/x", []byte("stale"))
	v.Put("device/x", []byte("new"))
	if got, _ := v.Get("device/x"); string(got) != "new" {
		t.Fatalf("got %q, want new", got)
	}
	// Delete removes both copies.
	if err := v.Delete("device/x"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Get("device/x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v, want ErrNotFound", err)
	}
}
