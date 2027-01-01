package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// StreamName is the go2rtc stream name of a channel: d<id>c<ch><m|s>.
func StreamName(deviceID string, channel int, kind model.StreamKind) string {
	k := "s"
	if kind == model.StreamMain {
		k = "m"
	}
	return fmt.Sprintf("d%sc%d%s", deviceID, channel, k)
}

func (a *App) liveOpen(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.LiveOpenParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Stream != model.StreamMain && p.Stream != model.StreamSub {
		return nil, invalid("Invalid parameters")
	}
	d, drv, t, err := a.loadDevice(ctx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	ch, err := findChannel(d, p.Channel)
	if err != nil {
		return nil, err
	}
	name := StreamName(d.ID, p.Channel, p.Stream)

	if p.Again != "" {
		why := p.Again
		if len(why) > 240 {
			why = why[:240]
		}
		a.log.Info("live opened again", "device", d.ID, "channel", p.Channel, "stream", p.Stream, "why", rpc.Redact(why))
	}

	// After a failed start, tell a refused login apart from a slow network.
	// Other probe errors are left to the stream, which reports them itself.
	if p.Check {
		pctx, cancel := context.WithTimeout(ctx, a.probeTimeout(d))
		_, err := drv.Probe(pctx, t)
		cancel()
		if errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) {
			a.log.Info("live open: login refused", "device", d.ID, "err", rpc.Redact(err.Error()))
			return nil, mapErr(err)
		}
	}

	// Outside the lock: some drivers ask the device for the address.
	sctx, scancel := context.WithTimeout(ctx, a.probeTimeout(d))
	src, srcErr := drivers.LiveAddress(sctx, drv, t, p.Channel, p.Stream)
	scancel()
	if srcErr == nil && (p.Check || d.Info.VideoLock.Shut()) {
		if l := a.checkLock(ctx, d, t, src); l.Shut() {
			return nil, lockErr(l)
		}
	}

	a.streamMu.Lock()
	if a.closed {
		a.streamMu.Unlock()
		return nil, rpc.ErrInternal
	}
	ref := a.streams[name]
	if ref == nil {
		// Not in go2rtc yet (or removed after idling): add it.
		if srcErr != nil {
			a.streamMu.Unlock()
			return nil, mapErr(srcErr)
		}
		if err := a.ensure(ctx, name, d, t, src); err != nil {
			a.streamMu.Unlock()
			return nil, err
		}
		ref = &streamRef{}
		a.streams[name] = ref
	}
	if ref.timer != nil {
		ref.timer.Stop()
		ref.timer = nil
		ref.gen++
	}
	ticket, converted, compat, err := a.issue(name, p.Transcode, p.Repair, p.Compat)
	if err != nil {
		if ref.refs == 0 {
			a.scheduleIdleLocked(name, ref)
		}
		a.streamMu.Unlock()
		return nil, err
	}
	ref.refs++
	a.tracks[ticket.TrackID] = &track{id: ticket.TrackID, stream: name, device: d.ID, channel: p.Channel, session: s}
	if !a.sessions[s.ID] {
		a.sessions[s.ID] = true
		sid := s.ID
		s.OnClose(func() { a.closeSessionTracks(sid) })
	}
	a.streamMu.Unlock()

	// The codec read when the device was added is used as is. Asking go2rtc
	// instead made it open the camera just to answer (up to 2 s), then close
	// it, so the player had to connect a second time: opening live took
	// seconds longer. Only a channel with no codec on record is probed.
	codec := ""
	if ch != nil {
		codec = ch.Main.Codec
		if p.Stream == model.StreamSub {
			codec = ch.Sub.Codec
		}
	}
	if codec == "" {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if c, err := a.d.Streams.Codec(cctx, name); err == nil {
			codec = c
		}
		cancel()
	}
	a.log.Debug("live opened", "track", ticket.TrackID, "stream", name, "converted", converted)
	return rpc.LiveOpenResult{Ticket: ticket, Codec: codec, Converted: converted, Compat: compat}, nil
}

// SetTranscoder turns H.265 into H.264 for a webview that cannot decode it.
func (a *App) SetTranscoder(t *stream.Transcoder) { a.transcoder = t }

// issue gives the ticket for a stream; converted says its H.265 will arrive as
// H.264, repair that damaged H.264 is put right, compat that pictures come
// instead (which wins). Where that cannot be done the plain ticket is given and
// the UI decides what to show.
func (a *App) issue(name string, transcode bool, repair int, compat bool) (stream.Ticket, bool, bool, error) {
	gw, _ := a.d.Gateway.(stream.SourceGateway)
	media, _ := a.d.Streams.(stream.MSESource)
	compat = compat && a.transcoder.CompatAvailable()
	convert := !compat && (transcode || repair > 0) && a.transcoder.Available()
	if (!convert && !compat) || gw == nil || media == nil {
		t, err := a.d.Gateway.Issue(name, a.d.TicketTTL)
		return t, false, false, err
	}
	open := func(ctx context.Context, codecs string) (stream.MSEStream, error) {
		return media.MSE(ctx, name, codecs)
	}
	t, err := gw.IssueSource(func(ctx context.Context, _ string) (stream.MSEStream, error) {
		if compat {
			return a.transcoder.OpenCompat(ctx, open)
		}
		return a.transcoder.Open(ctx, repair, open)
	}, a.d.TicketTTL)
	return t, transcode, compat, err
}

func (a *App) liveClose(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.LiveCloseParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	tr := a.tracks[p.TrackID]
	if tr == nil || tr.session.ID != s.ID {
		return nil, errTrackNotFound
	}
	a.closeTrackLocked(tr)
	return struct{}{}, nil
}

// closeTrackLocked ends one track; the stream idles out when it was the last.
func (a *App) closeTrackLocked(tr *track) {
	delete(a.tracks, tr.id)
	a.d.Gateway.Close(tr.id)
	ref := a.streams[tr.stream]
	if ref == nil {
		return
	}
	ref.refs--
	if ref.refs <= 0 {
		ref.refs = 0
		a.scheduleIdleLocked(tr.stream, ref)
	}
}

func (a *App) scheduleIdleLocked(name string, ref *streamRef) {
	if ref.timer != nil {
		ref.timer.Stop()
	}
	ref.gen++
	gen := ref.gen
	ref.timer = time.AfterFunc(a.d.IdleTimeout, func() {
		a.streamMu.Lock()
		defer a.streamMu.Unlock()
		cur := a.streams[name]
		if cur != ref || cur.gen != gen || cur.refs > 0 {
			return
		}
		delete(a.streams, name)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := a.removeStream(ctx, name); err != nil {
			a.log.Warn("idle stream not removed", "stream", name, "err", rpc.Redact(err.Error()))
		} else {
			a.log.Debug("idle stream removed", "stream", name)
		}
	})
}

// LiveStream reports whether a stream name is a live one (StreamName); a
// playback's name goes on after it and its video ends by itself.
func LiveStream(name string) bool {
	return liveStreamRE.MatchString(name)
}

var liveStreamRE = regexp.MustCompile(`^d.+c[0-9]+[ms]$`)

// StreamReplaced sends a stream's viewers to its new source after the old
// one went silent (stream.Sidecar.WatchStalls).
func (a *App) StreamReplaced(name string) {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	for _, tr := range a.tracks {
		if tr.stream == name && !tr.playback {
			_ = tr.session.Notify(rpc.NotifyStreamState, rpc.StreamStateNotice{TrackID: tr.id, State: "reconnecting"})
		}
	}
}

// closeSessionTracks runs when a client disconnects.
func (a *App) closeSessionTracks(sid uint64) {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	delete(a.sessions, sid)
	for _, tr := range a.tracks {
		if tr.session.ID == sid {
			a.closeTrackLocked(tr)
		}
	}
}

// closeDeviceStreams ends every track of a device, tells their clients, and
// removes the device's streams from go2rtc at once.
func (a *App) closeDeviceStreams(deviceID, reason string) {
	a.endTalks(deviceID)
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	for _, tr := range a.tracks {
		if tr.device != deviceID {
			continue
		}
		delete(a.tracks, tr.id)
		a.d.Gateway.Close(tr.id)
		_ = tr.session.Notify(rpc.NotifyStreamState, rpc.StreamStateNotice{TrackID: tr.id, State: "closed", Reason: reason})
	}
	prefix := "d" + deviceID + "c"
	for name, ref := range a.streams {
		if len(name) <= len(prefix) || name[:len(prefix)] != prefix {
			continue
		}
		if ref.timer != nil {
			ref.timer.Stop()
		}
		delete(a.streams, name)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.removeStream(ctx, name)
		cancel()
	}
}

func (a *App) snapshotGet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.SnapshotParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	img, err := a.cameraPicture(ctx, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	mime := http.DetectContentType(img)
	if mime == "application/octet-stream" {
		mime = "image/jpeg"
	}
	return rpc.SnapshotResult{Mime: mime, Data: img}, nil
}

// cameraPicture takes a picture of a channel now: from the device, or from
// its video. Errors are RPC errors.
func (a *App) cameraPicture(ctx context.Context, deviceID string, channel int) ([]byte, error) {
	d, drv, t, err := a.loadDevice(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	if _, err := findChannel(d, channel); err != nil {
		return nil, err
	}
	m, _ := a.snapMu.LoadOrStore(d.ID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	sctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	defer cancel()
	img, err := drv.Snapshot(sctx, t, channel)
	if errors.Is(err, drivers.ErrUnreachable) && sctx.Err() == nil {
		// A recorder busy with another client may drop the connection once.
		img, err = drv.Snapshot(sctx, t, channel)
	}
	// A refused login is not tried again another way: the device may lock
	// the account.
	if err != nil && !errors.Is(err, drivers.ErrAuth) && !errors.Is(err, drivers.ErrLocked) {
		frame, ferr := a.streamPicture(ctx, d.ID, channel)
		if ferr == nil {
			img, err = frame, nil
		} else {
			a.log.Debug("snapshot: no picture from the video either", "device", d.ID, "channel", channel, "err", ferr)
		}
	}
	if err != nil {
		return nil, mapErr(err)
	}
	return img, nil
}
