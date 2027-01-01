package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
)

// Some devices encrypt the video they send with a password of its own. VNVR
// tells it from the video, whatever the brand (see rtspscale/unseal.go), asks
// for the password and opens the video on its way to the video engine.

const (
	maxVideoKey = 64
	// lookFor is how long a device that says nothing about encryption is
	// watched for: most send a key picture at once.
	lookFor = 3 * time.Second
	// lookLong is for a device that says its encryption is on.
	lookLong = 10 * time.Second
	// How long an answer holds before a failing tile asks again. A shut
	// device is asked again sooner: its encryption may have been turned off.
	lockShutFor = 15 * time.Second
	lockOpenFor = 2 * time.Minute
)

func lockErr(l model.VideoLock) error {
	switch l {
	case model.VideoLockNeeded:
		return errVideoKeyNeeded
	case model.VideoLockWrong:
		return errVideoKeyWrong
	case model.VideoLockForeign:
		return errVideoForeign
	}
	return nil
}

// videoLocks remembers the last look at each device, so that the sixteen
// tiles of a recorder ask once.
type videoLocks struct {
	mu sync.Mutex
	m  map[string]*videoLock
}

type videoLock struct {
	mu   sync.Mutex // held while looking
	lock model.VideoLock
	at   time.Time
}

func (v *videoLocks) of(id string) *videoLock {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.m == nil {
		v.m = map[string]*videoLock{}
	}
	if v.m[id] == nil {
		v.m[id] = &videoLock{}
	}
	return v.m[id]
}

func (v *videoLocks) forget(id string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.m, id)
}

// opens reports whether d is of a kind whose video may be encrypted this way.
// Dahua's own encryption is of its private protocol, not of the RTSP used here.
func (a *App) opens(d *model.Device) bool {
	switch d.Info.Vendor {
	case model.VendorHikvision, model.VendorONVIF, model.VendorRTSP:
		return a.d.Speed != nil
	}
	return false
}

// look watches a stream for up to wait. known is false when it did not tell.
func (a *App) look(ctx context.Context, d *model.Device, src, key string, wait time.Duration) (l model.VideoLock, known bool) {
	if !strings.HasPrefix(src, "rtsp://") {
		return model.VideoLockNone, false
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	s, err := a.d.Speed.Look(ctx, src, key)
	switch {
	case s.Foreign:
		l, known = model.VideoLockForeign, true
	case s.Video && key == "":
		l, known = model.VideoLockNeeded, true
	case s.Video && s.Key == rtspscale.KeyWrong:
		l, known = model.VideoLockWrong, true
	case s.Video:
		l, known = model.VideoLockOpen, true
	case s.Clear:
		known = true
	}
	why := ""
	if err != nil {
		why = noCredentials(err)
	}
	a.log.Info("video encryption", "device", d.ID, "lock", string(l), "known", known, "sound", s.Audio, "err", rpc.Redact(why))
	return l, known
}

// lookAtDevice tells whether a device being added or edited encrypts its
// video, and whether t's password opens it.
func (a *App) lookAtDevice(ctx context.Context, d *model.Device, drv drivers.Driver, t drivers.Target) model.VideoLock {
	if !a.opens(d) {
		return model.VideoLockNone
	}
	wait := lookFor
	if s, ok := drv.(drivers.VideoSealer); ok {
		sctx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
		on, known := s.VideoSealed(sctx, t)
		cancel()
		if known && !on && t.Creds.VideoKey == "" {
			return model.VideoLockNone
		}
		if on {
			wait = lookLong
		}
	}
	// A recorder may encrypt only what goes to its cloud: its word alone is
	// not enough, the video is looked at. Two cameras, as one may be broken.
	tried := 0
	for _, ch := range d.Channels {
		if !ch.Online {
			continue
		}
		if tried++; tried > 2 {
			break
		}
		sctx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
		src, err := drivers.LiveAddress(sctx, drv, t, ch.Index, model.StreamMain)
		cancel()
		if err != nil {
			continue
		}
		if l, known := a.look(ctx, d, src, t.Creds.VideoKey, wait); known {
			return l
		}
		if wait == lookFor {
			break // nothing speaks for encryption: do not hold the user up
		}
	}
	return model.VideoLockNone
}

// checkLock is asked when a live tile got no picture, or when the device is
// known to be shut. What it finds is kept with the device.
func (a *App) checkLock(ctx context.Context, d *model.Device, t drivers.Target, src string) model.VideoLock {
	if !a.opens(d) {
		return model.VideoLockNone
	}
	v := a.locks.of(d.ID)
	v.mu.Lock()
	defer v.mu.Unlock()
	keep := lockOpenFor
	if v.lock.Shut() {
		keep = lockShutFor
	}
	if !v.at.IsZero() && time.Since(v.at) < keep {
		return v.lock
	}
	l, known := a.look(ctx, d, src, t.Creds.VideoKey, lookFor)
	if ctx.Err() != nil {
		return model.VideoLockNone
	}
	if !known {
		// Nothing was seen. A device last seen shut still counts as shut, or
		// its tiles would go back to waiting for a picture that cannot come.
		l = d.Info.VideoLock
	}
	v.lock, v.at = l, time.Now()
	if known && l != d.Info.VideoLock {
		a.keepLock(ctx, d.ID, l)
	}
	return l
}

func (a *App) keepLock(ctx context.Context, id string, l model.VideoLock) {
	a.addMu.Lock()
	defer a.addMu.Unlock()
	d, err := a.d.Store.GetDevice(ctx, id)
	if err != nil || d.Info.VideoLock == l {
		return
	}
	d.Info.VideoLock = l
	if err := a.d.Store.PutDevice(ctx, *d); err != nil {
		a.log.Warn("video encryption not kept", "device", id, "err", rpc.Redact(err.Error()))
		return
	}
	a.notify(rpc.NotifyDevicesChanged, nil)
}

// lookAtRecording: a recording stays encrypted as it was made, also after the
// encryption is turned off, so this says nothing about the device.
func (a *App) lookAtRecording(ctx context.Context, d *model.Device, t drivers.Target, src string) model.VideoLock {
	if !a.opens(d) {
		return model.VideoLockNone
	}
	l, _ := a.look(ctx, d, src, t.Creds.VideoKey, lookFor)
	return l
}

// ensure adds a live stream to the video engine, through the proxy that opens
// it when the device has a video password.
func (a *App) ensure(ctx context.Context, name string, d *model.Device, t drivers.Target, src string) error {
	if t.Creds.VideoKey == "" || !a.opens(d) || !strings.HasPrefix(src, "rtsp://") {
		return a.d.Streams.Ensure(ctx, name, src)
	}
	local, err := a.d.Speed.Register(name, src, rtspscale.Options{Key: t.Creds.VideoKey})
	if err != nil {
		return errors.New("video proxy: " + noCredentials(err))
	}
	if err := a.d.Streams.Ensure(ctx, name, local); err != nil {
		a.removeStreamProxy(name)
		return err
	}
	return nil
}
