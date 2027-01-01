package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
)

// maxSearchSpan bounds one recordings.search (the timeline asks for a day).
const maxSearchSpan = 8 * 24 * time.Hour

func (a *App) playbackDriver(ctx context.Context, id string, channel int) (*model.Device, *model.Channel, drivers.Playback, drivers.Target, error) {
	d, drv, t, err := a.loadDevice(ctx, id)
	if err != nil {
		return nil, nil, nil, t, err
	}
	ch, err := findChannel(d, channel)
	if err != nil {
		return nil, nil, nil, t, err
	}
	if p, ok := drv.(drivers.Playback); ok {
		return d, ch, p, t, nil
	}
	if p, rt, ok := a.streamPlayback(ctx, d, t); ok {
		return d, ch, p, rt, nil
	}
	return nil, nil, nil, t, errUnsupported
}

// streamDriver finds how to play back a camera added by a Dahua stream address
// (an analog input of a recorder has no other): its recordings are asked from
// the device the address points at, for the channel it names.
func (a *App) streamDriver(d *model.Device, t drivers.Target) (drivers.Playback, drivers.Target, bool) {
	if d.Info.Vendor != model.VendorRTSP {
		return nil, t, false
	}
	rt, channel, ok := dahua.FromStreamURL(t)
	if !ok {
		return nil, t, false
	}
	drv, _ := a.d.Drivers.Get(model.VendorDahua)
	p, ok := drv.(drivers.Playback)
	if !ok {
		return nil, t, false
	}
	return onChannel{p, channel}, rt, true
}

// streamPlayback is streamDriver with the HTTP port, which the address does
// not tell: the recorder itself is often added too, and knows it.
func (a *App) streamPlayback(ctx context.Context, d *model.Device, t drivers.Target) (drivers.Playback, drivers.Target, bool) {
	p, rt, ok := a.streamDriver(d, t)
	if !ok {
		return nil, t, false
	}
	if list, err := a.d.Store.ListDevices(ctx); err == nil {
		for _, e := range list {
			if e.Info.Vendor == model.VendorDahua && e.Link == model.LinkDirect && strings.EqualFold(e.Host, rt.Host) && e.Port > 0 {
				rt.Port = e.Port
				break
			}
		}
	}
	return p, rt, true
}

// onChannel is one channel of a recorder, as the only channel of a device.
type onChannel struct {
	drivers.Playback
	channel int
}

// streamLogin is a login known from RTSP only: the device may refuse it for
// its recordings.
type streamLogin struct {
	host  string
	port  int
	creds model.Credentials
}

var streamLogins drivers.LoginGate[streamLogin]

func (c onChannel) Recordings(ctx context.Context, t drivers.Target, _ int, from, to time.Time) (out []model.Recording, err error) {
	refused := func(err error) bool { return errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) }
	err = streamLogins.Do(ctx, streamLogin{t.Host, t.Port, t.Creds}, refused, func() (err error) {
		out, err = c.Playback.Recordings(ctx, t, c.channel, from, to)
		return err
	})
	return out, err
}

func (c onChannel) PlaybackSource(ctx context.Context, t drivers.Target, _ int, start time.Time, kind model.StreamKind) (string, error) {
	if err := streamLogins.Refused(streamLogin{t.Host, t.Port, t.Creds}); err != nil {
		return "", err
	}
	return c.Playback.PlaybackSource(ctx, t, c.channel, start, kind)
}

func (a *App) recordingsSearch(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.RecordingsSearchParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.From.IsZero() || !p.To.After(p.From) || p.To.Sub(p.From) > maxSearchSpan {
		return nil, invalid("Invalid parameters")
	}
	switch p.Source {
	case "", rpc.SourceRecorder:
	case rpc.SourceComputer:
		return a.computerRecordings(ctx, p)
	default:
		return nil, invalid("Invalid parameters")
	}
	_, _, drv, t, err := a.playbackDriver(ctx, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	recs, err := drv.Recordings(cctx, t, p.Channel, p.From, p.To)
	if err != nil {
		a.log.Warn("recordings search failed", "device", p.DeviceID, "channel", p.Channel, "err", noCredentials(err))
		return nil, playbackErr(err)
	}
	if recs == nil {
		recs = []model.Recording{}
	}
	return rpc.RecordingsSearchResult{Recordings: recs}, nil
}

// playbackErr is mapErr with what a refusal means for recordings.
func playbackErr(err error) error {
	if errors.Is(err, drivers.ErrRefused) {
		return errRefused
	}
	return mapErr(err)
}

func validPlaybackSpeed(n int) bool { return n == 1 || n == 2 || n == 4 || n == 8 }

// retimeSpeed: the proxy divides RTP timestamps by the speed. A Dahua NVR
// at Scale 4 sends 4 s of video per second but keeps the recording's own
// timestamps, so without this the browser would still play at 1x.
const retimeSpeed = true

// removeStream removes a stream from go2rtc and its speed proxy, if any.
func (a *App) removeStream(ctx context.Context, name string) error {
	a.removeStreamProxy(name)
	return a.d.Streams.Remove(ctx, name)
}

func (a *App) removeStreamProxy(name string) {
	if a.d.Speed != nil {
		a.d.Speed.Drop(name)
	}
}

// playbackOpen adds a one-off go2rtc stream for the replay and issues a
// ticket for it like live.open. Every playback gets its own stream (a seek is
// a new stream); the old one idles out after live.close.
func (a *App) playbackOpen(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.PlaybackOpenParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Stream == "" {
		p.Stream = model.StreamMain
	}
	if p.Speed == 0 {
		p.Speed = 1
	}
	if p.Start.IsZero() || (p.Stream != model.StreamMain && p.Stream != model.StreamSub) || !validPlaybackSpeed(p.Speed) {
		return nil, invalid("Invalid parameters")
	}
	switch p.Source {
	case "", rpc.SourceRecorder:
	case rpc.SourceComputer:
		return a.computerPlayback(ctx, s, p)
	default:
		return nil, invalid("Invalid parameters")
	}
	if p.Speed > 1 && a.d.Speed == nil {
		return nil, errUnsupported
	}
	d, ch, drv, t, err := a.playbackDriver(ctx, p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	sctx, cancel := context.WithTimeout(ctx, a.d.ProbeTimeout)
	src, err := drv.PlaybackSource(sctx, t, p.Channel, p.Start, p.Stream)
	cancel()
	if err != nil {
		a.log.Warn("playback refused", "device", d.ID, "channel", p.Channel, "stream", p.Stream, "err", noCredentials(err))
		return nil, playbackErr(err)
	}
	if p.Check || d.Info.VideoLock.Shut() {
		if l := a.lookAtRecording(ctx, d, t, src); l.Shut() {
			return nil, lockErr(l)
		}
	}
	var rnd [6]byte
	_, _ = rand.Read(rnd[:])
	// Same "d<id>c" prefix as live streams, so removing the device ends it too.
	name := StreamName(d.ID, p.Channel, p.Stream) + "p" + hex.EncodeToString(rnd[:])

	a.streamMu.Lock()
	if a.closed {
		a.streamMu.Unlock()
		return nil, rpc.ErrInternal
	}
	if p.Speed > 1 || (t.Creds.VideoKey != "" && a.opens(d)) {
		// go2rtc gets a local URL without credentials; the proxy adds
		// Scale to PLAY and retimes the RTP (see rtspscale).
		local, err := a.d.Speed.Register(name, src, rtspscale.Options{Speed: p.Speed, Retime: retimeSpeed, Key: t.Creds.VideoKey})
		if err != nil {
			a.streamMu.Unlock()
			return nil, err
		}
		src = local
	}
	if err := a.d.Streams.Ensure(ctx, name, src); err != nil {
		a.log.Warn("playback stream not added", "device", d.ID, "channel", p.Channel, "err", noCredentials(err))
		a.removeStreamProxy(name)
		a.streamMu.Unlock()
		return nil, err
	}
	ref := &streamRef{}
	a.streams[name] = ref
	ticket, converted, compat, err := a.issue(name, p.Transcode, p.Repair, p.Compat)
	if err != nil {
		a.scheduleIdleLocked(name, ref)
		a.streamMu.Unlock()
		return nil, err
	}
	ref.refs++
	a.tracks[ticket.TrackID] = &track{id: ticket.TrackID, stream: name, device: d.ID, channel: p.Channel, session: s, playback: true}
	a.ownTracksLocked(s)
	a.streamMu.Unlock()

	// The codec on record is used, not a probe: probing made go2rtc open the
	// recording just to answer (up to 3 s) and the player then opened it a
	// second time. The player reads the real codec from the stream itself
	// (MSE), so a recorder that replays its main stream whatever we ask still
	// plays; this value is informational.
	codec := ch.Main.Codec
	if p.Stream == model.StreamSub {
		codec = ch.Sub.Codec
	}
	a.log.Info("playback opened", "track", ticket.TrackID, "stream", name)
	return rpc.LiveOpenResult{Ticket: ticket, Codec: codec, Converted: converted, Compat: compat}, nil
}

// userInfo is the "user:password@" of an address, plain or percent-encoded.
var userInfo = regexp.MustCompile(`(//|%2F%2F)[^/\s"]*?(@|%40)`)

// noCredentials is err as text that is safe to log.
func noCredentials(err error) string { return userInfo.ReplaceAllString(err.Error(), "${1}***${2}") }
