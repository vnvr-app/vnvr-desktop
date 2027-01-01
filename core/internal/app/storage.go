package app

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/audit"
	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
	"github.com/vnvr-app/vnvr-desktop/core/internal/pictures"
	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// storageFresh is how long a measurement is shown without measuring again.
const storageFresh = time.Minute

// storageState is the last measurement and what runs now. Both run on their
// own, one of each at a time: a year of pictures is hundreds of thousands of
// files.
type storageState struct {
	mu        sync.Mutex
	store     *pictures.Store
	measuring bool
	again     bool // pictures were cleared while measuring
	info      rpc.StorageInfo
}

// SetPictures attaches the pictures kept on this computer. Call it before the
// server starts serving.
func (a *App) SetPictures(s *pictures.Store) { a.storage.store = s }

func (a *App) registerStorage(s *rpc.Server) {
	s.Handle(rpc.MethodStorageGet, a.storageGet)
	s.Handle(rpc.MethodStoragePicturesClear, a.storagePicturesClear)
	s.Handle(rpc.MethodStorageFolderGet, a.storageFolderGet)
	s.Handle(rpc.MethodStorageFolderSet, a.storageFolderSet)
	s.Handle(rpc.MethodStorageFolderCheck, a.storageFolderCheck)
}

var errNoStorage = rpc.NewError(rpc.CodeUnsupported, "Storage is not available")

func (a *App) storageGet(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	st := &a.storage
	if st.store == nil {
		return nil, errNoStorage
	}
	var p rpc.StorageGetParams
	if len(raw) > 0 {
		if err := rpc.DecodeParams(raw, &p); err != nil {
			return nil, err
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if p.Refresh || time.Since(st.info.MeasuredAt) > storageFresh {
		a.measureStorageLocked()
	}
	return st.snapshotLocked(), nil
}

// snapshotLocked is a copy the caller may marshal after unlocking.
func (st *storageState) snapshotLocked() rpc.StorageInfo {
	out := st.info
	out.Measuring = st.measuring
	if c := st.info.Clearing; c != nil {
		x := *c
		out.Clearing = &x
	}
	if out.Pictures == nil {
		out.Pictures = []pictures.Usage{}
	}
	if out.Recordings == nil {
		out.Recordings = []rpc.StorageRecordings{}
	}
	return out
}

func (a *App) measureStorageLocked() {
	st := &a.storage
	if st.measuring || st.info.Clearing != nil || a.folCtx.Err() != nil {
		return
	}
	st.measuring = true
	a.folWG.Add(1)
	go func() {
		defer a.folWG.Done()
		got, err := a.measureStorage(a.folCtx)
		st.mu.Lock()
		defer st.mu.Unlock()
		st.measuring = false
		if st.again {
			st.again = false
			a.measureStorageLocked()
			return
		}
		if st.info.Clearing != nil {
			return // measured again when it ends
		}
		if err != nil {
			if a.folCtx.Err() == nil {
				a.log.Warn("storage: not measured", "err", rpc.Redact(err.Error()))
			}
			// Tried again when somebody asks after the usual wait.
			st.info.Error, st.info.MeasuredAt = "The folders could not be measured", time.Now().UTC()
			return
		}
		got.Cleared = st.info.Cleared
		st.info = got
	}()
}

func (a *App) measureStorage(ctx context.Context) (rpc.StorageInfo, error) {
	ps := a.storage.store
	info := rpc.StorageInfo{MeasuredAt: time.Now().UTC().Truncate(time.Millisecond)}
	var err error
	if info.Pictures, err = ps.Measure(ctx, info.MeasuredAt); err != nil {
		return info, err
	}
	rows, err := ps.DB.QueryContext(ctx, `SELECT trigger_kind, COUNT(*), COALESCE(SUM(size), 0) FROM recordings GROUP BY trigger_kind ORDER BY trigger_kind`)
	if err != nil {
		return info, err
	}
	defer rows.Close()
	for rows.Next() {
		var r rpc.StorageRecordings
		if err := rows.Scan(&r.Trigger, &r.Count, &r.Bytes); err != nil {
			return info, err
		}
		info.Recordings = append(info.Recordings, r)
	}
	if err := rows.Err(); err != nil {
		return info, err
	}
	rows.Close() // one connection: free it before the recorder's settings are read

	picsAt, picsNet := ps.EventDir, false
	if f := a.d.Pictures; f != nil {
		at := f.Status()
		picsAt, picsNet = at.InUse, at.Network
		info.Disk = rpc.StorageDisk{Free: at.Free, Total: at.Total, Network: at.Network}
	} else {
		info.Disk.Free, info.Disk.Total, _ = recorder.DiskFree(picsAt)
	}
	recDir := ""
	if a.rec != nil {
		if c, err := a.rec.GetConfig(ctx); err == nil {
			recDir = c.Dir
		}
	}
	if recDir != "" {
		// Through the recorder: a network folder that is gone would hang here.
		if d, err := a.rec.Disk(ctx); err == nil {
			inUse := recDir
			if d.Fallback != "" {
				inUse = d.Fallback
			}
			// Two folders of a NAS are the same disk when it says so of both.
			same := d.Network && picsNet && d.Free == info.Disk.Free && d.Total == info.Disk.Total
			if !d.Network && !picsNet {
				same = recorder.SameDisk(picsAt, inUse)
			}
			if !same {
				info.RecordingDisk = &rpc.StorageDisk{Free: d.Free, Total: d.Total, Network: d.Network}
			}
		}
	}
	info.Saved, err = a.savedMedia(ctx, recDir)
	return info, err
}

// savedMedia adds up the clips and pictures the user saved. Recordings may be
// in a folder beside them and are counted on their own.
func (a *App) savedMedia(ctx context.Context, recDir string) (pictures.Total, error) {
	var n pictures.Total
	dirs := []string{a.d.MediaDir}
	if a.d.MediaDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return n, nil
		}
		videos := "Videos"
		if runtime.GOOS == "darwin" {
			videos = "Movies"
		}
		dirs = []string{filepath.Join(home, videos, "VNVR"), filepath.Join(home, "Pictures", "VNVR")}
	}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case err != nil:
				return nil
			case d.IsDir():
				if p == recDir || p == filepath.Join(dir, "Recordings") || strings.HasPrefix(d.Name(), picdir.Prefix) {
					return filepath.SkipDir
				}
				return nil
			}
			switch strings.ToLower(filepath.Ext(p)) {
			case ".mp4", ".jpg", ".jpeg", ".png":
				if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() {
					n.Count++
					n.Bytes += fi.Size()
				}
			}
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func (a *App) storagePicturesClear(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	st := &a.storage
	if st.store == nil {
		return nil, errNoStorage
	}
	var p rpc.StoragePicturesClearParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Kinds) == 0 || p.Before.IsZero() || p.Before.After(time.Now().Add(time.Minute)) ||
		slices.ContainsFunc(p.Kinds, func(k pictures.Kind) bool { return !pictures.Valid(k) }) {
		return nil, invalid("Invalid parameters")
	}
	slices.Sort(p.Kinds)
	p.Kinds = slices.Compact(p.Kinds)

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.info.Clearing != nil {
		return nil, invalid("Pictures are being deleted already")
	}
	if a.folCtx.Err() != nil {
		return nil, errNoStorage
	}
	st.info.Clearing = &rpc.StorageClear{Kinds: p.Kinds, Before: p.Before}
	// The entry says what was deleted, so it is written at the end; who asked
	// is known only now.
	a.folWG.Add(1)
	go a.clearPictures(x.Actor(), p)
	return st.snapshotLocked(), nil
}

func (a *App) clearPictures(who rpc.Actor, p rpc.StoragePicturesClearParams) {
	defer a.folWG.Done()
	st := &a.storage
	a.scenes.forget()
	res, err := st.store.Clear(a.folCtx, p.Kinds, p.Before, func(r pictures.Result) {
		st.mu.Lock()
		st.info.Clearing.Result = r
		st.mu.Unlock()
	})
	done := &rpc.StorageClear{Kinds: p.Kinds, Before: p.Before, Result: res, EndedAt: time.Now().UTC()}
	d := map[string]any{"kinds": p.Kinds, "before": p.Before.UTC().Format(time.RFC3339), "count": res.Count, "bytes": res.Bytes}
	if res.Failed > 0 {
		d["failed"] = res.Failed
	}
	if err != nil {
		done.Error = "Not every picture was deleted"
		if errors.Is(err, context.Canceled) {
			d["stopped"] = true
		} else {
			d["error"] = rpc.Redact(err.Error())
			a.log.Warn("storage: pictures not cleared", "err", rpc.Redact(err.Error()))
		}
	}
	if a.d.Audit != nil {
		a.d.Audit(context.Background(), who, audit.KindPicturesClear, "", d)
	}
	a.log.Info("storage: pictures cleared", "kinds", p.Kinds, "before", p.Before, "count", res.Count, "bytes", res.Bytes, "failed", res.Failed)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.info.Clearing, st.info.Cleared = nil, done
	if st.measuring {
		st.again = true
		return
	}
	a.measureStorageLocked()
}
