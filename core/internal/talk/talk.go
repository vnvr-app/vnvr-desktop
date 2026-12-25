// Package talk sends a microphone's sound to a device's speaker (two-way
// audio), for the desktop core and the phone alike. It opens its own session
// next to the video: the RTSP backchannel (ONVIF, also Dahua and many
// cameras), or Hikvision's ISAPI two-way audio. Audio goes in as 16-bit
// little-endian mono PCM at SampleRate and leaves as G.711.
package talk

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/isapi"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"github.com/AlexxIT/go2rtc/pkg/pcm"
	"github.com/AlexxIT/go2rtc/pkg/rtsp"
	"github.com/pion/rtp"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// SampleRate of the PCM given to Write.
const SampleRate = 8000

// packetSamples is 20 ms per RTP packet.
const packetSamples = SampleRate / 50

// startGrace is how long Open waits for the device to refuse PLAY.
const startGrace = 700 * time.Millisecond

var (
	// ErrUnsupported: the device offers no way to play sound through it.
	ErrUnsupported = errors.New("talk: the device does not accept audio")
	// ErrClosed: the session has ended.
	ErrClosed = errors.New("talk: closed")
)

// Source says how to reach a channel's speaker.
type Source struct {
	// URL is the channel's live source: rtsp(s):// or onvif://.
	URL string
	// Plain is tried when URL offers no speaker ("" = nothing more to try).
	Plain string
	// Sub is the channel's second stream, asked when URL's speaker takes only
	// AAC: a device names the speaker's codec per stream, and AAC is known to
	// stay silent on some ("" = do not ask).
	Sub string
	// ISAPI is an isapi://user:pass@host:port fallback. Give it only for a
	// device with one channel: ISAPI talks through the device's own speaker,
	// which on a recorder is not the camera on screen.
	ISAPI string
	// Dahua is Dahua's own protocol, tried last (nil = not to be tried).
	Dahua *Dahua

	step *atomic.Value
}

// SourceFor is where a channel's speaker is: the live source's RTSP
// backchannel, and Hikvision's ISAPI only for a single camera.
func SourceFor(vendor model.Vendor, channels, channel int, t drivers.Target, live, second string) Source {
	src := Source{URL: live}
	// Dahua (also Imou, KBVision) lists the speaker's track only for ONVIF
	// clients, which it knows by these two parameters.
	if u, ok := asONVIF(live); ok {
		src.URL, src.Plain = u, live
		src.Sub, _ = asONVIF(second)
	}
	if vendor == model.VendorHikvision && channels == 1 {
		port := t.Port
		if port == 0 {
			port = 80
		}
		u := url.URL{Scheme: "isapi", User: url.UserPassword(t.Creds.Username, t.Creds.Password), Host: net.JoinHostPort(t.Host, strconv.Itoa(port))}
		src.ISAPI = u.String()
	}
	// Behind a tunnel (a loopback host) only when the tunnel serves the port,
	// and only channels the device has listed: one it lacks can restart it.
	ip := net.ParseIP(t.Host)
	port := t.DahuaPort
	if port == 0 && t.Host != "" && t.Host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		port = DahuaPort
	}
	if vendor == model.VendorDahua && port != 0 && channel >= 1 && channel <= channels {
		src.Dahua = &Dahua{Addr: net.JoinHostPort(t.Host, strconv.Itoa(port)), Creds: t.Creds, Channel: channel - 1, Recorder: channels > 1}
		if t.DahuaPort != 0 {
			src.Dahua.Timeout = 12 * time.Second
		}
	}
	return src
}

func asONVIF(live string) (string, bool) {
	u, err := url.Parse(live)
	if err != nil || u.Path != "/cam/realmonitor" || u.Query().Has("proto") {
		return "", false
	}
	u.RawQuery += "&unicast=true&proto=Onvif"
	return u.String(), true
}

// Session is one open talk.
type Session struct {
	// Path says how the sound reaches the device ("rtsp PCMU/8000"), for logs.
	Path string
	// Offers is what the device's stream carries, for logs.
	Offers string
	// Silent: a recorder that cannot pass sound on to this camera took it on
	// its RTSP speaker all the same, as AAC. It was seen to drop it.
	Silent bool

	sent    int
	out     func(alaw []byte) // instead of track, for a path without RTP
	mu      sync.Mutex
	track   *core.Receiver
	encode  func(int16) byte
	pending []byte
	seq     uint16
	ts      uint32
	closed  bool
	stop    func()
	done    chan struct{}
}

// Done is closed when the session ends, by Close or by the device.
func (s *Session) Done() <-chan struct{} { return s.done }

// maxPending is the most sound kept waiting for the device (0.5 s); past it the
// oldest goes, so the delay does not grow.
const maxPending = SampleRate / 2 * 2

// Write queues PCM (16-bit little-endian mono at SampleRate).
func (s *Session) Write(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.done:
		return ErrClosed
	default:
	}
	if s.closed {
		return ErrClosed
	}
	s.pending = append(s.pending, data...)
	if n := len(s.pending) - maxPending; n > 0 {
		s.pending = s.pending[n+n%2:]
	}
	return nil
}

// pace sends one packet every 20 ms. A phone's microphone, or the network,
// gives sound in pieces of 100 ms and more; sent on at once, five packets
// together overrun the small buffer of many cameras.
func (s *Session) pace() {
	t := time.NewTicker(time.Second * packetSamples / SampleRate)
	defer t.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-t.C:
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		if len(s.pending) < packetSamples*2 {
			s.mu.Unlock()
			continue
		}
		payload := make([]byte, packetSamples)
		for i := range payload {
			payload[i] = s.encode(int16(binary.LittleEndian.Uint16(s.pending[i*2:])))
		}
		s.pending = s.pending[packetSamples*2:]
		p := &rtp.Packet{
			Header:  rtp.Header{Version: 2, SequenceNumber: s.seq, Timestamp: s.ts},
			Payload: payload,
		}
		s.seq++
		s.ts += packetSamples
		if s.out != nil {
			s.sent += len(payload)
		}
		s.mu.Unlock()
		if s.out != nil {
			s.out(payload)
			continue
		}
		s.track.WriteRTP(p)
	}
}

// Sent is how many bytes of sound went out to the device, known once Close has
// returned; for logs.
func (s *Session) Sent() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sent
}

// Close ends the session and frees the device's speaker.
func (s *Session) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()
	s.stop()
}

// dahuaExtra is what Open may take past ctx's deadline when the device has
// to be asked with Dahua's own protocol after RTSP: a camera on a weak Wi-Fi
// can use most of the time up on RTSP alone.
const dahuaExtra = 12 * time.Second

// Open starts talking to the device. ctx bounds the opening only.
func Open(ctx context.Context, src Source) (*Session, error) {
	if end, ok := ctx.Deadline(); ok && src.Dahua != nil {
		parent := ctx
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(context.WithoutCancel(parent), end.Add(dahuaExtra))
		defer cancel()
		// Given up by the caller is not the same as out of time.
		defer context.AfterFunc(parent, func() {
			if errors.Is(parent.Err(), context.Canceled) {
				cancel()
			}
		})()
	}
	var step atomic.Value // for the error of an opening that takes too long
	step.Store("rtsp")
	src.step = &step
	type result struct {
		s   *Session
		err error
	}
	ch := make(chan result, 1)
	go func() {
		s, err := open(ctx, src)
		ch <- result{s, err}
	}()
	select {
	case r := <-ch:
		return r.s, r.err
	case <-ctx.Done():
		// go2rtc cannot be cancelled mid-dial: close what arrives late.
		go func() {
			if r := <-ch; r.s != nil {
				r.s.Close()
			}
		}()
		return nil, fmt.Errorf("talk: at %v: %w", step.Load(), ctx.Err())
	}
}

func open(ctx context.Context, src Source) (*Session, error) {
	// Dahua recorders take the sound of their RTSP speaker and often drop it
	// without a word; their own protocol passes it to the camera. If it cannot
	// be opened, RTSP is what is left.
	if src.Dahua != nil && (src.Dahua.Recorder || src.Dahua.First) {
		s, err := openDahua(ctx, *src.Dahua, func(at string) { src.step.Store("dahua " + at) })
		if err == nil {
			return s, nil
		}
		if ctx.Err() != nil || errors.Is(err, errLogin) {
			return nil, err
		}
		src.Dahua = nil
		src.step.Store("rtsp")
		s, rerr := open(ctx, src)
		if rerr != nil {
			return nil, fmt.Errorf("%w; %w", rerr, err)
		}
		s.Offers = strings.TrimPrefix(s.Offers+", "+err.Error(), ", ")
		s.Silent = errors.Is(err, errNoWay) && strings.Contains(s.Path, core.CodecAAC)
		return s, nil
	}
	s, err := openRTSP(src.URL, src.Sub)
	if err == nil {
		return s, nil
	}
	// With Dahua's protocol to try, a stream that answered without a speaker
	// is not asked again: it says the same, and takes seconds.
	if src.Plain != "" && ctx.Err() == nil && !(src.Dahua != nil && errors.Is(err, ErrUnsupported)) {
		src.step.Store("plain rtsp")
		s, perr := openRTSP(src.Plain, "")
		if perr == nil {
			return s, nil
		}
		// A device that refuses the ONVIF form but answers the plain one
		// without a speaker has none to offer.
		if errors.Is(perr, ErrUnsupported) {
			err = perr
		}
	}
	if src.ISAPI != "" && ctx.Err() == nil {
		if s, ierr := openISAPI(src.ISAPI); ierr == nil {
			return s, nil
		}
	}
	// Only for a device that answered and has no speaker in its stream: a
	// refused login must not be tried again another way.
	if src.Dahua != nil && errors.Is(err, ErrUnsupported) && ctx.Err() == nil {
		s, derr := openDahua(ctx, *src.Dahua, func(at string) { src.step.Store("dahua " + at) })
		if derr == nil {
			return s, nil
		}
		err = fmt.Errorf("%w; %w", err, derr)
	}
	return nil, err
}

// g711 picks the backchannel media and the law to encode with. µ-law first:
// go2rtc regroups A-law into 128 ms packets, which adds delay.
func g711(medias []*core.Media) (*core.Media, *core.Codec, func(int16) byte) {
	for _, want := range []string{core.CodecPCMU, core.CodecPCMA} {
		for _, m := range medias {
			if m.Kind != core.KindAudio || m.Direction != core.DirectionSendonly {
				continue
			}
			for _, c := range m.Codecs {
				if c.Name == want && c.ClockRate == SampleRate {
					if want == core.CodecPCMU {
						return m, c, pcm.PCMtoPCMU
					}
					return m, c, pcm.PCMtoPCMA
				}
			}
		}
	}
	// Another rate, or plain PCM: go2rtc converts. AAC comes last, as it is
	// known to stay silent on some Dahua devices.
	for _, want := range []string{core.CodecPCMA, core.CodecPCMU, core.CodecPCM, core.CodecPCML} {
		for _, m := range medias {
			if m.Kind != core.KindAudio || m.Direction != core.DirectionSendonly {
				continue
			}
			for _, c := range m.Codecs {
				if c.Name == want {
					return m, c, pcm.PCMtoPCMA
				}
			}
		}
	}
	// Another codec: offer A-law and let go2rtc convert if it can.
	for _, m := range medias {
		if m.Kind == core.KindAudio && m.Direction == core.DirectionSendonly && len(m.Codecs) > 0 {
			return m, m.Codecs[0], pcm.PCMtoPCMA
		}
	}
	return nil, nil, nil
}

// Offers says what a device's stream carries, for logs: "video recvonly H265,
// audio sendonly PCMA/8000". It has no address and no login.
func Offers(medias []*core.Media) string {
	var out []string
	for _, m := range medias {
		var cs []string
		for _, c := range m.Codecs {
			cs = append(cs, format(c))
		}
		out = append(out, m.Kind+" "+m.Direction+" "+strings.Join(cs, "|"))
	}
	return strings.Join(out, ", ")
}

func format(c *core.Codec) string { return c.Name + "/" + strconv.Itoa(int(c.ClockRate)) }

func sourceCodec(dst *core.Codec) *core.Codec {
	if (dst.Name == core.CodecPCMU || dst.Name == core.CodecPCMA) && dst.ClockRate == SampleRate {
		return dst
	}
	return &core.Codec{Name: core.CodecPCMA, ClockRate: SampleRate}
}

// speaker is a connection to a device that offers one, not yet set up.
type speaker struct {
	conn   *rtsp.Conn
	media  *core.Media
	codec  *core.Codec
	encode func(int16) byte
}

func openRTSP(source, second string) (*Session, error) {
	sp, err := askSpeaker(source)
	if err != nil {
		return nil, err
	}
	if sp.codec.Name == core.CodecAAC && second != "" {
		if other, err := askSpeaker(second); err == nil {
			if other.codec.Name != core.CodecAAC {
				if s, err := other.start(); err == nil {
					_ = sp.conn.Close()
					return s, nil
				}
			} else {
				_ = other.conn.Close()
			}
		}
	}
	return sp.start()
}

func askSpeaker(source string) (*speaker, error) {
	source, _, _ = strings.Cut(source, "#")
	if strings.HasPrefix(source, "onvif://") {
		c, err := onvif.NewClient(source)
		if err != nil {
			return nil, err
		}
		uri, err := c.GetURI()
		if err != nil {
			return nil, err
		}
		source = SameHost(uri, source)
	}
	if !strings.HasPrefix(source, "rtsp://") && !strings.HasPrefix(source, "rtsps://") {
		return nil, ErrUnsupported
	}
	conn := rtsp.NewClient(source)
	conn.Backchannel = true
	conn.UserAgent = "VNVR"
	if err := conn.Dial(); err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	if err := conn.Describe(); err != nil {
		return nil, err
	}
	media, codec, encode := g711(conn.GetMedias())
	if media == nil {
		return nil, fmt.Errorf("%w (offers %s)", ErrUnsupported, Offers(conn.GetMedias()))
	}
	ok = true
	return &speaker{conn, media, codec, encode}, nil
}

// start sets the speaker up and plays; on an error the connection is closed.
func (sp *speaker) start() (*Session, error) {
	conn, codec := sp.conn, sp.codec
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	track := core.NewReceiver(sp.media, sourceCodec(codec))
	if err := conn.AddTrack(sp.media, codec, track); err != nil {
		return nil, err
	}
	s := &Session{Path: "rtsp " + format(codec), Offers: Offers(conn.GetMedias()), track: track, encode: sp.encode, done: make(chan struct{})}
	s.stop = func() {
		senders := conn.Senders
		_ = conn.Stop()
		track.Close()
		for _, snd := range senders {
			snd.Wait()
		}
		s.mu.Lock()
		s.sent = conn.Send
		s.mu.Unlock()
	}
	var startErr error
	go func() {
		startErr = conn.Start() // sends PLAY, then blocks while talking
		close(s.done)
	}()
	select {
	case <-s.done:
		if startErr == nil {
			startErr = ErrUnsupported
		}
		return nil, startErr
	case <-time.After(startGrace):
	}
	ok = true
	go s.pace()
	return s, nil
}

func openISAPI(source string) (*Session, error) {
	c, err := isapi.Dial(source)
	if err != nil {
		return nil, err
	}
	media, codec, encode := g711(c.GetMedias())
	if media == nil {
		return nil, ErrUnsupported
	}
	track := core.NewReceiver(media, codec)
	if err := c.AddTrack(media, codec, track); err != nil {
		return nil, err
	}
	s := &Session{Path: "isapi " + format(codec), track: track, encode: encode, done: make(chan struct{})}
	s.stop = func() {
		_ = c.Stop()
		track.Close()
	}
	var startErr error
	go func() {
		startErr = c.Start() // opens the channel, then blocks while talking
		close(s.done)
	}()
	select {
	case <-s.done:
		if startErr == nil {
			startErr = ErrUnsupported
		}
		s.Close()
		return nil, startErr
	case <-time.After(startGrace):
	}
	go s.pace()
	return s, nil
}

// SameHost: a camera behind a router (DDNS, port forward) reports the RTSP
// URL of its LAN address, which cannot be reached from outside. When the
// reported host is a private address other than the one the camera was reached
// at (via), use that one.
func SameHost(uri, via string) string {
	u, err := url.Parse(uri)
	if err != nil {
		return uri
	}
	v, err := url.Parse(via)
	if err != nil || strings.EqualFold(u.Hostname(), v.Hostname()) {
		return uri
	}
	a, err := netip.ParseAddr(u.Hostname())
	if err != nil || !(a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast()) {
		return uri
	}
	port := u.Port()
	if port == "" {
		port = "554"
	}
	u.Host = net.JoinHostPort(v.Hostname(), port)
	return u.String()
}
