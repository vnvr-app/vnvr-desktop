package app

// Backups sent to the user's own storage.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func (a *App) registerBackupCloud(s *rpc.Server) {
	s.Handle(rpc.MethodBackupConnect, a.backupConnect)
	s.Handle(rpc.MethodBackupDisconnect, a.backupDisconnect)
	s.Handle(rpc.MethodBackupFiles, a.backupRemoteFiles)
	s.Handle(rpc.MethodBackupFetch, a.backupFetch)
}

// driveErr says what a person can do about a storage error.
func driveErr(err error) error {
	switch {
	case errors.Is(err, remote.ErrReconnect):
		return invalid("Sign in to the drive again")
	case errors.Is(err, remote.ErrLogin):
		return invalid("The server refused the user name or key")
	case errors.Is(err, remote.ErrAddress):
		return invalid("Use an https address (http only for a server on your own network), and fill every field")
	case errors.Is(err, remote.ErrFull):
		return invalid("The drive is full")
	case errors.Is(err, remote.ErrMissing):
		return invalid("The folder or file was not found on the server")
	case errors.Is(err, remote.ErrNotSetUp):
		return rpc.NewError(rpc.CodeUnsupported, "This build of VNVR cannot connect to this drive")
	}
	return backupErr(err)
}

func driveParams[T any](a *App, raw json.RawMessage, kind func(*T) remote.Kind) (*BackupHost, T, error) {
	var p T
	h := a.backup.Load()
	if h == nil {
		return nil, p, errNoBackup
	}
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, p, err
	}
	if !slices.Contains(remote.Kinds, kind(&p)) {
		return nil, p, invalid("Invalid parameters")
	}
	return h, p, nil
}

func (a *App) backupConnect(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h, p, err := driveParams(a, raw, func(p *rpc.BackupConnectParams) remote.Kind { return p.Kind })
	if err != nil {
		return nil, err
	}
	var url string
	if remote.SignsIn(p.Kind) {
		url, err = h.Service.SignIn(ctx, p.Kind, p.Vietnamese)
	} else if err = h.Service.Connect(ctx, p.Kind, p.Params); err == nil {
		go h.Service.Upload(context.WithoutCancel(ctx))
	}
	if err != nil {
		return nil, driveErr(err)
	}
	if o := a.offsite.Load(); o != nil && url == "" {
		o.Reconnected()
	}
	info, err := a.backupInfo(ctx, h)
	if err != nil {
		return nil, err
	}
	return rpc.BackupConnectResult{URL: url, Info: info}, nil
}

func (a *App) backupDisconnect(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h, p, err := driveParams(a, raw, func(p *rpc.BackupRemoteParams) remote.Kind { return p.Kind })
	if err != nil {
		return nil, err
	}
	if err := h.Service.Disconnect(ctx, p.Kind); err != nil {
		return nil, driveErr(err)
	}
	if o := a.offsite.Load(); o != nil {
		o.Reconnected()
	}
	return a.backupInfo(ctx, h)
}

func (a *App) backupRemoteFiles(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h, p, err := driveParams(a, raw, func(p *rpc.BackupRemoteParams) remote.Kind { return p.Kind })
	if err != nil {
		return nil, err
	}
	files, err := h.Service.RemoteFiles(ctx, p.Kind)
	if err != nil {
		return nil, driveErr(err)
	}
	return rpc.BackupRemoteFiles{Files: files}, nil
}

func (a *App) backupFetch(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	h, p, err := driveParams(a, raw, func(p *rpc.BackupRemoteParams) remote.Kind { return p.Kind })
	if err != nil {
		return nil, err
	}
	path, err := h.Service.Fetch(ctx, p.Kind, p.ID)
	if err != nil {
		return nil, driveErr(err)
	}
	return rpc.BackupFetchResult{Path: path}, nil
}
