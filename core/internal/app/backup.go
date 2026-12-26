package app

// Scheduled backups.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// BackupHost is what main gives the backup handlers.
type BackupHost struct {
	Service *backup.Service
	// Restored is the restore applied at this start (nil: none).
	Restored *backup.Applied
	// Restart stops the core so its supervisor starts it again; a staged
	// restore is applied then.
	Restart func()
	// Locations finds the drive folders (tests replace it).
	Locations func() []backup.Location
}

// SetBackup attaches scheduled backups (nil: none on this core).
func (a *App) SetBackup(h *BackupHost) {
	if h != nil && h.Locations == nil {
		h.Locations = backup.Locations
	}
	a.backup.Store(h)
	if h != nil && h.Service != nil {
		h.Service.OnChange = func(backup.Status) {
			if info, err := a.backupInfo(context.Background(), h); err == nil {
				a.notify(rpc.NotifyBackup, info)
			}
		}
	}
}

var errNoBackup = rpc.NewError(rpc.CodeUnsupported, "Backups are not available on this computer")

func (a *App) registerBackup(s *rpc.Server) {
	s.Handle(rpc.MethodBackupGet, a.backupGet)
	s.Handle(rpc.MethodBackupSet, a.backupSet)
	s.Handle(rpc.MethodBackupRun, a.backupRun)
	s.Handle(rpc.MethodBackupInspect, a.backupInspect)
	s.Handle(rpc.MethodBackupRestore, a.backupRestore)
	a.registerBackupCloud(s)
}

func (a *App) backupInfo(ctx context.Context, h *BackupHost) (rpc.BackupInfo, error) {
	c, has := h.Service.Config(ctx)
	locs := h.Locations()
	if locs == nil {
		locs = []backup.Location{}
	}
	info := rpc.BackupInfo{Config: c, HasPassphrase: has, Status: h.Service.Status(ctx), Locations: locs,
		Kind: backup.KindOf(c.Folder, locs), Clouds: h.Service.Clouds(ctx), Restored: h.Restored, Machine: h.Service.Source.Machine, Files: []backup.BackupFile{}}
	if c.Folder != "" {
		if fs := backup.List(c.Folder, ""); fs != nil {
			if len(fs) > 20 {
				fs = fs[:20]
			}
			info.Files = fs
		}
	}
	if p, ok := backup.HasPending(h.Service.DataDir); ok {
		info.Pending = &p
	}
	return info, nil
}

func (a *App) backupGet(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	h := a.backup.Load()
	if h == nil {
		return nil, errNoBackup
	}
	return a.backupInfo(ctx, h)
}

func backupErr(err error) error {
	switch {
	case errors.Is(err, backup.ErrPassphrase):
		return invalid("The passphrase does not open this backup")
	case errors.Is(err, backup.ErrNotBackup):
		return invalid("This file is not a VNVR backup, or it is damaged")
	case errors.Is(err, backup.ErrNewer):
		return invalid("This backup was made by a newer VNVR. Update VNVR, then restore it")
	case errors.Is(err, backup.ErrFolder):
		return invalid("VNVR cannot write to this folder")
	case errors.Is(err, backup.ErrNoPassphrase):
		return invalid("Set a backup passphrase first")
	case errors.Is(err, backup.ErrBusy):
		return rpc.NewError(rpc.CodeInvalid, "A backup is already running")
	case errors.Is(err, os.ErrNotExist):
		return invalid("The file was not found")
	}
	return err
}

func (a *App) backupSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h := a.backup.Load()
	if h == nil {
		return nil, errNoBackup
	}
	var p rpc.BackupSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if _, err := h.Service.Set(ctx, p.Config, p.Passphrase); err != nil {
		if e := backupErr(err); e != err {
			return nil, e
		}
		if err.Error() == "passphrase" {
			return nil, invalid("The passphrase needs at least 8 characters")
		}
		return nil, invalid("Invalid parameters")
	}
	return a.backupInfo(ctx, h)
}

func (a *App) backupRun(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	h := a.backup.Load()
	if h == nil {
		return nil, errNoBackup
	}
	// A backup outlives the call that started it.
	ctx = context.WithoutCancel(ctx)
	if _, err := h.Service.RunNow(ctx); err != nil {
		return nil, backupErr(err)
	}
	// Sending may take long: the reply does not wait for it.
	go h.Service.Upload(ctx)
	return a.backupInfo(ctx, h)
}

func cleanBackupPath(p string) (string, error) {
	if p == "" || !filepath.IsAbs(p) || !strings.HasSuffix(strings.ToLower(p), backup.Ext) {
		return "", invalid("Pick a VNVR backup file (.vnvrbak)")
	}
	return filepath.Clean(p), nil
}

func (a *App) backupInspect(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h := a.backup.Load()
	if h == nil {
		return nil, errNoBackup
	}
	var p rpc.BackupFileParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	path, err := cleanBackupPath(p.Path)
	if err != nil {
		return nil, err
	}
	m, err := backup.Inspect(path, p.Passphrase)
	if err != nil && !errors.Is(err, backup.ErrNewer) {
		return nil, backupErr(err)
	}
	fi, _ := os.Stat(path)
	r := rpc.BackupInspectResult{Manifest: m, Newer: errors.Is(err, backup.ErrNewer) || m.Schema > store.LatestSchema()}
	if fi != nil {
		r.Size = fi.Size()
	}
	return r, nil
}

func (a *App) backupRestore(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h := a.backup.Load()
	if h == nil {
		return nil, errNoBackup
	}
	var p rpc.BackupFileParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	path, err := cleanBackupPath(p.Path)
	if err != nil {
		return nil, err
	}
	pend, err := h.Service.Stage(context.WithoutCancel(ctx), path, p.Passphrase, store.LatestSchema())
	if err != nil {
		return nil, backupErr(err)
	}
	if h.Restart != nil {
		// After the reply is on its way.
		time.AfterFunc(700*time.Millisecond, h.Restart)
	}
	return rpc.BackupRestoreResult{Pending: pend}, nil
}
