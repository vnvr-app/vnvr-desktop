package app

// Clips and recordings sent to the user's own storage.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/offsite"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// SetOffsite attaches the uploader (nil: none on this core).
func (a *App) SetOffsite(s *offsite.Service) { a.offsite.Store(s) }

// NotifyOffsite tells the app about a change of the uploader.
func (a *App) NotifyOffsite(st offsite.Status) { a.notify(rpc.NotifyOffsite, st) }

// OffsiteCameras names every channel, as the file names on the storage do.
func (a *App) OffsiteCameras(ctx context.Context) (map[offsite.Camera]string, error) {
	devs, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := map[offsite.Camera]string{}
	for _, d := range devs {
		for _, c := range d.Channels {
			name := d.Name
			if len(d.Channels) > 1 && c.Name != "" {
				name += " - " + c.Name
			}
			out[offsite.Camera{DeviceID: d.ID, Channel: c.Index}] = name
		}
	}
	return out, nil
}

func (a *App) registerOffsite(s *rpc.Server) {
	s.Handle(rpc.MethodOffsiteGet, offsiteCall(a, a.offsiteGet))
	s.Handle(rpc.MethodOffsiteSet, offsiteCall(a, a.offsiteSet))
	s.Handle(rpc.MethodOffsiteEstimate, offsiteCall(a, func(ctx context.Context, o *offsite.Service, p rpc.OffsiteEstimateParams) (any, error) {
		return o.Estimate(ctx, p.Config)
	}))
	s.Handle(rpc.MethodOffsiteRetry, offsiteCall(a, func(ctx context.Context, o *offsite.Service, _ struct{}) (any, error) {
		if err := o.Retry(ctx); err != nil {
			return nil, err
		}
		return a.offsiteInfo(ctx, o)
	}))
	s.Handle(rpc.MethodOffsiteFiles, offsiteCall(a, func(ctx context.Context, o *offsite.Service, p rpc.OffsiteFilesParams) (any, error) {
		l, err := o.Files(ctx, offsite.Query(p))
		return rpc.OffsiteFilesResult{Files: l}, err
	}))
	s.Handle(rpc.MethodOffsiteScan, offsiteCall(a, func(ctx context.Context, o *offsite.Service, _ struct{}) (any, error) {
		n, err := o.Scan(ctx)
		return rpc.OffsiteScanResult{Added: n}, err
	}))
	s.Handle(rpc.MethodOffsiteUnlock, offsiteCall(a, func(ctx context.Context, o *offsite.Service, p rpc.OffsiteUnlockParams) (any, error) {
		n, err := o.Unlock(ctx, p.Password)
		return rpc.OffsiteUnlockResult{Opened: n}, err
	}))
	s.Handle(rpc.MethodOffsiteOpen, offsiteCall(a, a.offsiteOpen))
	s.Handle(rpc.MethodOffsiteSave, offsiteCall(a, a.offsiteSave))
	s.Handle(rpc.MethodOffsiteDelete, offsiteCall(a, func(ctx context.Context, o *offsite.Service, p rpc.OffsiteDeleteParams) (any, error) {
		if len(p.IDs) == 0 || len(p.IDs) > 1000 {
			return nil, offsite.ErrConfig
		}
		n, err := o.Delete(ctx, p.IDs)
		return rpc.OffsiteDeleteResult{Deleted: n}, err
	}))
}

// offsiteCall decodes the parameters and words the errors.
func offsiteCall[T any](a *App, fn func(context.Context, *offsite.Service, T) (any, error)) rpc.Handler {
	return func(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		o := a.offsite.Load()
		if o == nil {
			return nil, errNoBackup
		}
		var p T
		if len(raw) > 0 {
			if err := rpc.DecodeParams(raw, &p); err != nil {
				return nil, err
			}
		}
		res, err := fn(ctx, o, p)
		if err != nil {
			return nil, offsiteErr(err)
		}
		return res, nil
	}
}

func offsiteErr(err error) error {
	var re *rpc.Error
	switch {
	case errors.As(err, &re):
		return err
	case errors.Is(err, offsite.ErrConfig):
		return invalid("Invalid parameters")
	case errors.Is(err, offsite.ErrNothing):
		return invalid("Choose what to send and when")
	case errors.Is(err, offsite.ErrNoPassword):
		return invalid("Set a password of at least 8 characters for the encryption")
	case errors.Is(err, offsite.ErrPassword):
		return invalid("This password does not open the files on this storage")
	case errors.Is(err, offsite.ErrLocked):
		return invalid("This file is encrypted. Enter the password of the computer that sent it.")
	case errors.Is(err, offsite.ErrNotOurs):
		return invalid("Another computer sent this file. Delete it there, or on the storage itself.")
	case errors.Is(err, sql.ErrNoRows):
		return rpc.NewError(rpc.CodeNotFound, "The file is no longer on the storage")
	}
	return driveErr(err)
}

func (a *App) offsiteInfo(ctx context.Context, o *offsite.Service) (rpc.OffsiteInfo, error) {
	info := rpc.OffsiteInfo{Config: o.Config(ctx), HasPassword: o.HasPassword(), Status: o.Status(ctx), Cameras: []rpc.OffsiteCamera{}}
	on := false
	if a.rec != nil {
		if c, err := a.rec.GetConfig(ctx); err == nil {
			on = c.Enabled
		}
	}
	names, err := a.OffsiteCameras(ctx)
	if err != nil {
		return info, err
	}
	devs, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return info, err
	}
	for _, d := range devs {
		for _, c := range d.Channels {
			x := rpc.OffsiteCamera{DeviceID: d.ID, Channel: c.Index, Name: names[offsite.Camera{DeviceID: d.ID, Channel: c.Index}]}
			if on {
				if cs, err := a.rec.GetChannel(ctx, d.ID, c.Index); err == nil {
					x.Recorded = cs.Enabled
				}
			}
			info.Cameras = append(info.Cameras, x)
		}
	}
	return info, nil
}

func (a *App) offsiteGet(ctx context.Context, o *offsite.Service, _ struct{}) (any, error) {
	return a.offsiteInfo(ctx, o)
}

func (a *App) offsiteSet(ctx context.Context, o *offsite.Service, p rpc.OffsiteSetParams) (any, error) {
	c, err := o.Set(ctx, p.Config, p.Password)
	if err != nil {
		return nil, err
	}
	a.log.Info("sending recordings changed", "enabled", c.Enabled, "drive", string(c.Drive), "everyday", c.Everyday, "encrypt", c.Encrypt)
	return a.offsiteInfo(ctx, o)
}

func (a *App) offsiteOpen(ctx context.Context, o *offsite.Service, p rpc.OffsiteIDParams) (any, error) {
	fs, ok := a.d.Gateway.(stream.FileServer)
	if !ok {
		return nil, errNoRecorder
	}
	path, _, err := o.Fetch(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	u, err := fs.ServeFile(path, time.Hour)
	if err != nil {
		return nil, err
	}
	return rpc.OffsiteOpenResult{URL: u, Mime: "video/mp4"}, nil
}

func (a *App) offsiteSave(ctx context.Context, o *offsite.Service, p rpc.OffsiteIDParams) (any, error) {
	path, f, err := o.Fetch(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	dir, err := a.mediaDir(false)
	if err != nil {
		return nil, err
	}
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < ' ' {
			return '-'
		}
		return r
	}, f.Camera)
	to := uniquePath(dir, strings.TrimLeft(name+"-"+f.Start.Local().Format("20060102-150405"), ".- "), ".mp4")
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(to)
		return nil, err
	}
	return rpc.OffsiteSaveResult{Path: to}, nil
}
