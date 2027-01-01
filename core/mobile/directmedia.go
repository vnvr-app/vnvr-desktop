package vnvrmobile

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/mp4"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"github.com/AlexxIT/go2rtc/pkg/rtsp"
	"github.com/AlexxIT/go2rtc/pkg/transcode"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
)

// rtspTimeout bounds the RTSP handshake and a stall of the media.
const rtspTimeout = 15 * time.Second

type directTrack struct {
	device string
	cancel context.CancelFunc
}

func newTrackID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "d" + hex.EncodeToString(b)
}

// LiveOpen opens a live track of a direct device (stream "main" or "sub")
// and returns its id at once; the media follows on the MediaSink (mime,
// init segment, fragments) or KindError if the stream cannot be opened.
func (d *Direct) LiveOpen(deviceID string, channel int, stream string) (string, error) {
	kind := model.StreamKind(stream)
	if kind != model.StreamMain && kind != model.StreamSub {
		return "", invalidf("parameters")
	}
	dd, err := d.device(deviceID)
	if err != nil {
		return "", err
	}
	if _, err := findChannel(&dd.dev, channel); err != nil {
		return "", err
	}
	t, err := d.target(dd)
	if err != nil {
		return "", directErr(err)
	}
	src, err := dd.drv.LiveSource(t, channel, kind)
	if err != nil {
		return "", directErr(err)
	}
	return d.start(dd, withRTSPPort(src, t), "")
}

// PlaybackOpen replays recordings of a direct device; params as for the
// Hub's playback.open ({deviceId, channel, start (RFC 3339), stream,
// speed 1|2|4|8}). A seek is a new PlaybackOpen; close with CloseTrack.
func (d *Direct) PlaybackOpen(paramsJSON string) (string, error) {
	var p rpc.PlaybackOpenParams
	if err := decode(json.RawMessage(paramsJSON), &p); err != nil {
		return "", err
	}
	if p.Stream == "" {
		p.Stream = model.StreamMain
	}
	if p.Speed == 0 {
		p.Speed = 1
	}
	if p.Start.IsZero() || (p.Stream != model.StreamMain && p.Stream != model.StreamSub) ||
		(p.Speed != 1 && p.Speed != 2 && p.Speed != 4 && p.Speed != 8) {
		return "", invalidf("parameters")
	}
	dd, pb, t, err := d.playbackDriver(p.DeviceID, p.Channel)
	if err != nil {
		return "", err
	}
	timeout := probeTimeout
	if dd.dev.Link == model.LinkDahuaP2P {
		timeout = probeTimeoutP2P
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	src, err := pb.PlaybackSource(ctx, t, p.Channel, p.Start, p.Stream)
	cancel()
	if err != nil {
		return "", directErr(err)
	}
	src = withRTSPPort(src, t)
	if p.Speed == 1 {
		return d.start(dd, src, "")
	}
	// The proxy adds Scale to PLAY and retimes the RTP, as on the desktop.
	proxy, err := d.speedProxy()
	if err != nil {
		return "", err
	}
	name := "p" + newID(12)
	local, err := proxy.Register(name, src, rtspscale.Options{Speed: p.Speed, Retime: true})
	if err != nil {
		return "", directErr(err)
	}
	id, err := d.start(dd, local, name)
	if err != nil {
		proxy.Drop(name)
	}
	return id, err
}

func (d *Direct) speedProxy() (*rtspscale.Proxy, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, errors.New("vnvr: closed")
	}
	if d.speed == nil {
		d.speed = rtspscale.New(d.log)
	}
	return d.speed, nil
}

// CloseTrack stops a direct track (live or playback). OnTrackClosed follows
// with reason "".
func (d *Direct) CloseTrack(trackID string) error {
	d.mu.Lock()
	t := d.tracks[trackID]
	d.mu.Unlock()
	if t == nil {
		return ErrTrackNotFound
	}
	t.cancel()
	return nil
}

func (d *Direct) closeDeviceTracks(deviceID string) {
	d.endTalk(deviceID, "")
	d.mu.Lock()
	var cancels []context.CancelFunc
	for _, t := range d.tracks {
		if t.device == deviceID {
			cancels = append(cancels, t.cancel)
		}
	}
	d.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

func (d *Direct) start(dd *directDevice, src, speedName string) (string, error) {
	ctx, cancel := context.WithCancel(context.Background())
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		cancel()
		return "", errors.New("vnvr: closed")
	}
	id := newTrackID()
	d.tracks[id] = &directTrack{device: dd.dev.ID, cancel: cancel}
	codecs := d.codecs
	d.mu.Unlock()
	go d.pump(ctx, id, src, codecs, speedName)
	return id, nil
}

func (d *Direct) emit(id string, kind int32, b []byte) {
	d.mu.Lock()
	sink := d.sink
	d.mu.Unlock()
	if sink != nil {
		sink.OnMedia(id, kind, b)
	}
}

func (d *Direct) pump(ctx context.Context, id, src, codecs, speedName string) {
	began := time.Now()
	reason := ""
	defer func() {
		d.mu.Lock()
		delete(d.tracks, id)
		l := d.listener
		proxy := d.speed
		d.mu.Unlock()
		if speedName != "" && proxy != nil {
			proxy.Drop(speedName)
		}
		if l != nil {
			l.OnTrackClosed(id, reason)
		}
	}()
	fail := func(err error) {
		if ctx.Err() != nil {
			return
		}
		reason = mediaReason(err)
		d.log.Info("stream ended", "track", id, "after", time.Since(began).Round(time.Millisecond), "reason", reason)
		d.emit(id, KindError, []byte(reason))
	}

	conn, err := openSource(ctx, src)
	if err != nil {
		fail(err)
		return
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Stop() })
	defer stop()
	defer conn.Stop()

	d.log.Info("stream offers", "track", id, "took", time.Since(began).Round(time.Millisecond), "medias", talk.Offers(conn.GetMedias()))
	var medias []*core.Media
	if codecs != "" {
		medias = mp4.ParseCodecs(codecs, true)
	}
	cons := mp4.NewConsumer(medias)
	if err := linkTracks(conn, cons); err != nil {
		fail(err)
		return
	}
	if ctx.Err() != nil {
		return
	}
	d.emit(id, KindMime, []byte(mp4.ContentType(cons.Codecs())))
	fw := &fragmentWriter{emit: func(b []byte) { d.emit(id, KindEnd, b) }}
	wrote := make(chan struct{})
	go func() {
		_, _ = cons.WriteTo(fw)
		close(wrote)
	}()
	err = conn.Start() // blocks while playing
	_ = cons.Stop()
	<-wrote
	if err == nil {
		err = errors.New("Stream ended")
	}
	fail(err)
}

// linkTracks connects the producer's tracks to the fMP4 consumer, as go2rtc's
// streams.addConsumer does for receive-only media.
func linkTracks(prod *rtsp.Conn, cons *mp4.Consumer) error {
	video := false
	for _, cm := range cons.GetMedias() {
		for _, pm := range prod.GetMedias() {
			if pm.Direction != core.DirectionRecvonly {
				continue
			}
			pc, cc := transcode.MatchMedia(pm, cm)
			if pc == nil {
				continue
			}
			track, err := prod.GetTrack(pm, pc)
			if err != nil {
				return err
			}
			if err := addVideo(cons, cm, cc, track); err != nil {
				continue // e.g. an audio codec MP4 cannot carry: play without it
			}
			if cm.Kind == core.KindVideo {
				video = true
			}
			break
		}
	}
	if !video {
		return errNoVideo
	}
	return nil
}

var errNoVideo = errors.New("The stream has no video this phone can play")

// openSource dials a driver's source and reads its SDP: an rtsp(s):// URL,
// or onvif:// (resolved with GetStreamUri, as go2rtc's onvif source does).
func openSource(ctx context.Context, src string) (*rtsp.Conn, error) {
	src, _, _ = strings.Cut(src, "#")
	if strings.HasPrefix(src, "onvif://") {
		uri, err := onvifStreamURI(ctx, src)
		if err != nil {
			return nil, err
		}
		src = uri
	}
	if !strings.HasPrefix(src, "rtsp://") && !strings.HasPrefix(src, "rtsps://") {
		return nil, drivers.ErrUnsupported
	}
	conn := rtsp.NewClient(src)
	conn.Backchannel = false
	conn.Timeout = rtspTimeout
	conn.UserAgent = "VNVR"
	// Cancelled while dialing (the user changed day or camera): go2rtc's Close panics
	// before Dial has set its connection, so close only a dialed one, and drop it
	// once Dial returns if the cancel came first.
	var mu sync.Mutex
	dialed, cancelled := false, false
	stop := context.AfterFunc(ctx, func() {
		mu.Lock()
		cancelled = true
		d := dialed
		mu.Unlock()
		if d {
			_ = conn.Close()
		}
	})
	defer stop()
	err := conn.Dial()
	mu.Lock()
	dialed = err == nil
	c := cancelled
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	if c {
		_ = conn.Close()
		return nil, ctx.Err()
	}
	if err := conn.Describe(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func onvifStreamURI(ctx context.Context, src string) (string, error) {
	type res struct {
		uri string
		err error
	}
	ch := make(chan res, 1)
	go func() {
		c, err := onvif.NewClient(src)
		if err != nil {
			ch <- res{"", err}
			return
		}
		u, err := c.GetURI()
		ch <- res{u, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return "", r.err
		}
		return talk.SameHost(r.uri, src), nil
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(rtspTimeout):
		return "", drivers.ErrUnreachable
	}
}

// withRTSPPort puts the RTSP port the user gave (a port forward that is not
// 554) into a driver's rtsp:// source for the device's own host: drivers
// other than Dahua always use 554. (A P2P target's RTSPPort is the tunnel's
// loopback port, which the Dahua driver already used: no change.)
func withRTSPPort(src string, t drivers.Target) string {
	if t.RTSPPort == 0 || !strings.HasPrefix(src, "rtsp://") {
		return src
	}
	u, err := url.Parse(src)
	if err != nil || !strings.EqualFold(u.Hostname(), t.Host) {
		return src
	}
	u.Host = net.JoinHostPort(u.Hostname(), strconv.Itoa(t.RTSPPort))
	return u.String()
}

// mediaReason is a short English reason without credentials.
func mediaReason(err error) string {
	if errors.Is(err, errNoVideo) {
		return err.Error()
	}
	e := directErr(err)
	if errors.Is(e, ErrUnreachable) || errors.Is(e, ErrUnsupported) || errors.Is(e, ErrDeviceAuth) {
		return e.Error()
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "401") || strings.Contains(s, "unauthorized"):
		return ErrDeviceAuth.Error()
	case strings.Contains(s, "timeout") || strings.Contains(s, "refused") || strings.Contains(s, "no route") ||
		strings.Contains(s, "no such host") || strings.Contains(s, "i/o"):
		return ErrUnreachable.Error()
	}
	return e.Error()
}

// fragmentWriter turns the muxer's byte stream into whole MSE segments: the
// init segment (ftyp+moov) once, then one moof+mdat per call, whatever the
// muxer's write boundaries.
type fragmentWriter struct {
	buf  []byte
	emit func([]byte)
}

func (w *fragmentWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	off, cut := 0, 0
	for len(w.buf)-off >= 8 {
		size := uint64(binary.BigEndian.Uint32(w.buf[off:]))
		typ := string(w.buf[off+4 : off+8])
		hdr := uint64(8)
		if size == 1 {
			if len(w.buf)-off < 16 {
				break
			}
			size, hdr = binary.BigEndian.Uint64(w.buf[off+8:]), 16
		}
		if size < hdr {
			return 0, errors.New("mp4: bad box")
		}
		if uint64(len(w.buf)-off) < size {
			break
		}
		off += int(size)
		if typ == "moov" || typ == "mdat" {
			w.emit(w.buf[cut:off])
			cut = off
		}
	}
	if cut > 0 {
		n := copy(w.buf, w.buf[cut:])
		w.buf = w.buf[:n]
	}
	return len(p), nil
}
