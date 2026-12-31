package vault

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestEnvelopeMigrationAndFailClosed(t *testing.T) {
	dir := t.TempDir()
	// Start with legacy plaintext vault.key and one stored secret.
	legacy, err := OpenFileVault(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Put("device/cam1", []byte("rtsp-secret-123")); err != nil {
		t.Fatal(err)
	}
	plainKeyPath := filepath.Join(dir, plainKeyFile)
	sealedKeyPath := filepath.Join(dir, sealedKeyFile)
	oldKey, err := os.ReadFile(plainKeyPath)
	if err != nil {
		t.Fatal(err)
	}

	// Migrate atomically to envelope-wrapped vault.key.sealed.
	pass := []byte("super-strong-vm-passphrase")
	envVault, err := OpenFileVault(Options{Dir: dir, Passphrase: pass, UseEnvelope: true})
	if err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	if _, err := os.Stat(plainKeyPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("plaintext vault.key must be removed after migration, got err=%v", err)
	}
	if _, err := os.Stat(sealedKeyPath); err != nil {
		t.Fatalf("vault.key.sealed missing: %v", err)
	}
	if got, err := envVault.Get("device/cam1"); err != nil || string(got) != "rtsp-secret-123" {
		t.Fatalf("secret lost after migration: %q %v", got, err)
	}

	// Missing or wrong passphrase MUST fail closed (never regenerate or downgrade).
	if _, err := OpenFileVault(Options{Dir: dir}); err == nil {
		t.Fatal("missing passphrase must fail closed")
	}
	if _, err := OpenFileVault(Options{Dir: dir, Passphrase: []byte("wrong-pass"), UseEnvelope: true}); err == nil {
		t.Fatal("wrong passphrase must fail closed")
	}

	// Simulate interrupted final unlink: plaintext vault.key left behind next to sealed envelope.
	if err := os.WriteFile(plainKeyPath, oldKey, 0o600); err != nil {
		t.Fatal(err)
	}
	recovered, err := OpenFileVault(Options{Dir: dir, Passphrase: pass, UseEnvelope: true})
	if err != nil {
		t.Fatalf("recovery failed: %v", err)
	}
	if _, err := os.Stat(plainKeyPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stale vault.key was not wiped on recovery, got err=%v", err)
	}
	if got, err := recovered.Get("device/cam1"); err != nil || !bytes.Equal(got, []byte("rtsp-secret-123")) {
		t.Fatalf("secret mismatch after recovery: %q %v", got, err)
	}
}

func TestEnvelopeFreshVaultAndPassphraseSources(t *testing.T) {
	dir := t.TempDir()
	pass := []byte("fresh-vm-pass")
	fv, err := OpenFileVault(Options{Dir: dir, Passphrase: pass, UseEnvelope: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, plainKeyFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("fresh envelope vault must never create plaintext vault.key")
	}
	if err := fv.Put("device/a", []byte("ok")); err != nil {
		t.Fatal(err)
	}

	// Passphrase source validation.
	credDir := t.TempDir()
	credPath := filepath.Join(credDir, "vault-passphrase")
	filePath := filepath.Join(t.TempDir(), "pass")
	_ = os.WriteFile(credPath, []byte("match-pass\n"), 0o600)
	_ = os.WriteFile(filePath, []byte("match-pass\r\n"), 0o600)
	got, err := ReadPassphraseSources(credDir, filePath)
	if err != nil || string(got) != "match-pass" {
		t.Fatalf("matching sources: %q %v", got, err)
	}
	_ = os.WriteFile(filePath, []byte("diff-pass\n"), 0o600)
	if _, err := ReadPassphraseSources(credDir, filePath); err == nil {
		t.Fatal("conflicting sources must fail")
	}
	if !isWindows {
		if err := os.WriteFile(filePath, []byte("open-perm\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filePath, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadPassphraseSources("", filePath); err == nil {
			t.Fatal("world-readable passphrase file must fail")
		}
		if err := os.Chmod(filePath, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filePath, []byte("\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPassphraseSources("", filePath); err == nil {
		t.Fatal("empty passphrase file must fail")
	}

	// Refuse generating new master key when orphaned .sec file exists.
	orphanDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(orphanDir, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphanDir, "secrets", "deadbeef.sec"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenFileVault(Options{Dir: orphanDir, Passphrase: pass, UseEnvelope: true}); err == nil {
		t.Fatal("must refuse generating new key when orphaned .sec exists")
	}
}
