package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Without this key a restored installer's site book cannot be read.
func TestBackupSecretsHoldSiteKey(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(ctx, filepath.Join(t.TempDir(), "core.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	v, err := vault.OpenFileVault(vault.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	v.Put(backup.SiteVaultKey, []byte("0123456789abcdef0123456789abcdef"))
	got, err := backupSecrets(st, v)(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if string(got[backup.SiteVaultKey]) != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("secrets: %v", got)
	}
}
