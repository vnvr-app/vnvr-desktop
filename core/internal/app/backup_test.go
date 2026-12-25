package app_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/backup"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func TestBackupRPC(t *testing.T) {
	e := newEnv(t, func(*app.Deps) {})
	c := e.connect()
	wantCode(t, call(c, rpc.MethodBackupGet, struct{}{}, nil), rpc.CodeUnsupported)
	data := e.cfg.DataDir
	drive := filepath.Join(data, "Google Drive")
	os.MkdirAll(drive, 0o700)
	e.vault.Put("device/d1", []byte("pw"))
	var restarted atomic.Bool
	svc := &backup.Service{Store: e.store, Vault: e.vault, DataDir: data, WorkFactor: 10, StartDelay: time.Hour,
		Source: backup.Source{DB: e.store.DB(), Schema: store.LatestSchema(), Version: "test", Machine: "may-test", TempDir: filepath.Join(data, "tmp")}}
	e.app.SetBackup(&app.BackupHost{Service: svc, Restart: func() { restarted.Store(true) },
		Locations: func() []backup.Location {
			return []backup.Location{{Kind: "google-drive", Name: "Google Drive", Root: drive, Path: filepath.Join(drive, backup.Subfolder)}}
		}})

	var info rpc.BackupInfo
	if err := call(c, rpc.MethodBackupGet, struct{}{}, &info); err != nil || info.HasPassphrase || info.Config.Keep != 14 || len(info.Locations) != 1 {
		t.Fatalf("get: %v %+v", err, info)
	}
	folder := filepath.Join(drive, backup.Subfolder)
	cfg := backup.Config{Enabled: true, Folder: folder, Schedule: "daily", Time: "02:30", Keep: 3}
	wantCode(t, call(c, rpc.MethodBackupSet, rpc.BackupSetParams{Config: cfg}, nil), rpc.CodeInvalid) // no passphrase yet
	short := "short"
	wantCode(t, call(c, rpc.MethodBackupSet, rpc.BackupSetParams{Config: cfg, Passphrase: &short}, nil), rpc.CodeInvalid)
	pass := "một mật khẩu dài"
	if err := call(c, rpc.MethodBackupSet, rpc.BackupSetParams{Config: cfg, Passphrase: &pass}, &info); err != nil || !info.HasPassphrase || info.Kind != "google-drive" || info.Status.NextAt.IsZero() {
		t.Fatalf("set: %v %+v", err, info)
	}
	// The setting is the service's own.
	wantCode(t, call(c, rpc.MethodSettingsSet, map[string]string{"key": backup.KeyConfig, "value": "{}"}, nil), rpc.CodeInvalid)

	if err := call(c, rpc.MethodBackupRun, struct{}{}, &info); err != nil || !info.Status.LastOK || len(info.Files) != 1 {
		t.Fatalf("run: %v %+v", err, info.Status)
	}
	file := info.Files[0].Path
	var ins rpc.BackupInspectResult
	wantCode(t, call(c, rpc.MethodBackupInspect, rpc.BackupFileParams{Path: file, Passphrase: "sai mật khẩu"}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodBackupInspect, rpc.BackupFileParams{Path: "relative" + backup.Ext, Passphrase: pass}, nil), rpc.CodeInvalid)
	if err := call(c, rpc.MethodBackupInspect, rpc.BackupFileParams{Path: file, Passphrase: pass}, &ins); err != nil || ins.Manifest.Machine != "may-test" || ins.Manifest.Secrets != 0 || ins.Newer {
		t.Fatalf("inspect: %v %+v", err, ins)
	}
	var rr rpc.BackupRestoreResult
	if err := call(c, rpc.MethodBackupRestore, rpc.BackupFileParams{Path: file, Passphrase: pass}, &rr); err != nil || rr.Pending.Safety == "" {
		t.Fatalf("restore: %v %+v", err, rr)
	}
	if err := call(c, rpc.MethodBackupGet, struct{}{}, &info); err != nil || info.Pending == nil {
		t.Fatalf("pending: %v %+v", err, info.Pending)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !restarted.Load() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !restarted.Load() {
		t.Fatal("core did not restart to apply the restore")
	}
	// Each action is in the audit log, without the passphrase.
	kinds := map[string]bool{}
	ents, _, _ := e.audit.List(context.Background(), audit.Query{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour), Limit: 100})
	for _, en := range ents {
		kinds[en.Kind] = true
		if b, _ := json.Marshal(en); strings.Contains(string(b), pass) {
			t.Fatalf("passphrase in audit: %s", b)
		}
	}
	for _, k := range []string{"backup.config", "backup.run", "backup.restore"} {
		if !kinds[k] {
			t.Fatalf("no audit entry %s: %v", k, kinds)
		}
	}
}
