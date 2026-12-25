// Package vnvrmobile is the gomobile bridge of VNVR Mobile: a Hub client built from the
// same Go code as the desktop's "Connect to another Hub" role (hub/session,
// hub/pairclient, hub/proto), with a gomobile-friendly API (strings, byte
// slices, int, interfaces for callbacks).
//
// Nothing is stored here. The app keeps the 32-byte identity seed in the
// Keychain (iOS) / Keystore-backed storage (Android) and the grant JSON in
// its own storage, and passes them in.
//
// Media never crosses into JavaScript: MediaSink is implemented natively
// (Swift/Kotlin) and feeds the video module.
package vnvrmobile

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairclient"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/rtc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
)

// Media frame kinds given to MediaSink.OnMedia (docs/reference/hub-protocol.md).
const (
	KindMime  = int32(proto.MediaMimeByte) // 'm': MSE mime string, before any data
	KindChunk = int32(proto.MediaChunkByte)
	KindEnd   = int32(proto.MediaEndByte) // 'e': a whole fMP4 fragment (init segment first)
	KindError = int32(proto.MediaErrByte) // 'x': UTF-8 reason; the track is over
)

// Platforms accepted by Pair.
const (
	PlatformIOS     = proto.PlatformIOS
	PlatformAndroid = proto.PlatformAndroid
)

// DefaultCodecs is what the native players are assumed to decode.
const DefaultCodecs = "avc1.640029,avc1.64002A,avc1.640033,hvc1.1.6.L153.B0,mp4a.40.2,mp4a.40.5,flac,opus"

// MediaSink receives a track's media. It is called from a Go thread, one
// call at a time per track, in order. The bridge reassembles the 'c'/'e'
// chunks of the DataChannel, so OnMedia gets 'm' once, then one 'e' per
// whole fragment, and 'x' when the track ends with an error.
// payload must be copied if kept after the call returns.
type MediaSink interface {
	OnMedia(trackID string, kind int32, payload []byte)
}

// Listener receives control and state events (safe to forward to JS).
type Listener interface {
	// OnState: "connecting", "online", "offline", "revoked"; detail is a
	// short English reason or "".
	OnState(state, detail string)
	// OnNotify: a Hub notification (devices.changed, stream.state,
	// events.new) with its params as JSON.
	OnNotify(method, paramsJSON string)
	// OnTrackClosed: a track's media ended (reason "" when closed by the app).
	OnTrackClosed(trackID, reason string)
}

// GenerateIdentity returns a new 32-byte Ed25519 seed. Store it in the
// Keychain/Keystore; it is this phone's identity for every Hub.
func GenerateIdentity() ([]byte, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	return seed, nil
}

func keyOf(identity []byte) (ed25519.PrivateKey, error) {
	if len(identity) != ed25519.SeedSize {
		return nil, errors.New("vnvr: identity must be a 32-byte seed")
	}
	return ed25519.NewKeyFromSeed(identity), nil
}

// ClientID is the protocol ID of an identity (what the Hub lists).
func ClientID(identity []byte) (string, error) {
	k, err := keyOf(identity)
	if err != nil {
		return "", err
	}
	return proto.ID(k.Public().(ed25519.PublicKey)), nil
}

// Preview is a checked pairing link (docs/reference/hub-protocol.md).
type Preview struct {
	HubID, HubName, SAS string
	Handover            bool
	Installer           string
	MaintenanceDays     int
}

// PairPreview checks a vnvr://pair link (from a QR code) and computes the
// SAS code to show while pairing.
func PairPreview(link string, identity []byte) (*Preview, error) {
	k, err := keyOf(identity)
	if err != nil {
		return nil, err
	}
	l, err := proto.ParseLink(strings.TrimSpace(link))
	if err != nil {
		return nil, err
	}
	return &Preview{HubID: l.HubID, HubName: l.Name, SAS: proto.SAS(l.HubPub, k.Public().(ed25519.PublicKey), l.Token),
		Handover: l.Handover, Installer: l.Installer, MaintenanceDays: l.MaintenanceDays}, nil
}

// Pair sends the pairing request over the LAN and blocks until the owner
// confirms on the Hub (about 2 minutes at most). It returns the grant as
// JSON (docs/reference/hub-protocol.md), already verified against the link's key: keep
// it; Connect needs it. platform is "ios" or "android".
func Pair(link string, identity []byte, deviceName, platform string) (string, error) {
	return PairHandover(link, identity, deviceName, platform, false)
}

// PairHandover is Pair with the owner's answer to an installer handover's
// maintenance request (ignored for a plain link).
func PairHandover(link string, identity []byte, deviceName, platform string, allowMaintenance bool) (string, error) {
	if platform != PlatformIOS && platform != PlatformAndroid {
		return "", fmt.Errorf("vnvr: platform must be %q or %q", PlatformIOS, PlatformAndroid)
	}
	k, err := keyOf(identity)
	if err != nil {
		return "", err
	}
	l, err := proto.ParseLink(strings.TrimSpace(link))
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	g, err := pairclient.PairWith(ctx, l, k, deviceName, platform, &allowMaintenance)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(g)
	return string(b), err
}

// ErrorCode maps an error from this package to a stable code for the UI:
// "token", "rejected", "timeout", "busy", "no_hub", "pin", "not_paired",
// "clock", "unavailable", "relay", "forged", "disabled", "connect",
// "hub_busy", "not_local" (LAN-only Hub, phone elsewhere), "canceled"
// (replaced by a newer Connect or closed; not a failure); for direct devices "device_auth", "device_locked",
// "unreachable", "unsupported", "device_not_found", "channel_not_found",
// "track_not_found", "p2p_not_found", "p2p_no_path", "invalid"; or "".
func ErrorCode(msg string) string {
	for code, e := range errCodes {
		if msg == e.Error() || strings.HasPrefix(msg, e.Error()) {
			return code
		}
	}
	return ""
}

var errCodes = map[string]error{
	"token": pairclient.ErrToken, "rejected": pairclient.ErrRejected, "timeout": pairclient.ErrTimeout,
	"busy": pairclient.ErrBusy, "no_hub": pairclient.ErrNoHub, "pin": pairclient.ErrPin,
	"not_paired": session.ErrNotPaired, "clock": session.ErrClock, "unavailable": session.ErrUnavailable,
	"relay": session.ErrRelay, "forged": session.ErrForged, "disabled": session.ErrDisabled,
	"connect": session.ErrConnect, "hub_busy": session.ErrBusy,
	"not_local": session.ErrNotLocal, "canceled": ErrCanceled,
	// Direct devices.
	"device_auth": ErrDeviceAuth, "device_locked": ErrDeviceLocked, "unreachable": ErrUnreachable,
	"unsupported": ErrUnsupported, "device_not_found": ErrDeviceNotFound, "channel_not_found": ErrChannelNotFound,
	"track_not_found": ErrTrackNotFound, "p2p_not_found": ErrP2PNotFound, "p2p_no_path": ErrP2PNoPath, "p2p_refused": ErrP2PRefused, "talk_own": ErrTalkOwn,
	"invalid": ErrInvalid,
	// Installer tools (their check messages start with "Invalid" too).
	"store_unreadable": installer.ErrRead, "store_save": installer.ErrSave, "store_closed": installer.ErrNotOpen,
	"not_found": installer.ErrNotFound, "receive_code": handover.ErrLink, "newer_version": handover.ErrNewer,
	"code_expired": handover.ErrCodeExpired, "package_damaged": handover.ErrDamaged,
	"package_signature": handover.ErrSignature, "package_recipient": handover.ErrRecipient,
	"package_expired": handover.ErrExpired, "package_too_large": handover.ErrTooLarge,
	"receiver_unreachable": handover.ErrUnreachable, "receiver_busy": handover.ErrBusy,
	"backup_password": installer.ErrBackupPassword, "not_backup": installer.ErrNotBackup, "backup_newer": installer.ErrBackupNewer,
}

// Client is one session to one Hub. Use one Client per paired Hub.
type Client struct {
	key     ed25519.PrivateKey
	version string

	mu       sync.Mutex
	sess     *session.Session
	sink     MediaSink
	listener Listener
	codecs   string
	tracks   map[string]*track
	cancel   context.CancelFunc // of the open session, or of the Dial under way
	gen      int                // counts Connect and Close, to notice a stale Dial
}

type track struct {
	cancel context.CancelFunc
	closed bool
}

// NewClient makes a client for identity (the seed from the Keychain).
// version is e.g. "vnvr-mobile/0.1.0 ios".
func NewClient(identity []byte, version string) (*Client, error) {
	k, err := keyOf(identity)
	if err != nil {
		return nil, err
	}
	if version == "" {
		version = "vnvr-mobile"
	}
	return &Client{key: k, version: version, codecs: DefaultCodecs, tracks: map[string]*track{}}, nil
}

// SetMediaSink sets where media goes (native code only).
func (c *Client) SetMediaSink(s MediaSink) { c.mu.Lock(); c.sink = s; c.mu.Unlock() }

// SetListener sets where control/state events go.
func (c *Client) SetListener(l Listener) { c.mu.Lock(); c.listener = l; c.mu.Unlock() }

// SetCodecs sets the codecs list sent to the Hub on each media channel
// (comma-separated MSE codec strings).
func (c *Client) SetCodecs(codecs string) { c.mu.Lock(); c.codecs = codecs; c.mu.Unlock() }

func (c *Client) state(st, detail string) {
	c.mu.Lock()
	l := c.listener
	c.mu.Unlock()
	if l != nil {
		l.OnState(st, detail)
	}
}

// Connect opens the session to the Hub of grantJSON (from Pair), straight
// on the local network when the grant's "direct" addresses answer, else
// through its relay, and blocks until it is up (30 s at most). Those
// addresses may change: after connecting, the app replaces the grant's
// "direct" with the one in Hello, if any. It does not
// reconnect by itself: on OnState("offline") the app calls Connect again
// with its own backoff (the app knows about foreground/background).
func (c *Client) Connect(grantJSON string) error {
	var g proto.PairGrant
	if err := json.Unmarshal([]byte(grantJSON), &g); err != nil {
		return errors.New("vnvr: bad grant")
	}
	hubPub, err := proto.PublicKey(g.HubPub)
	if err != nil || proto.ID(hubPub) != g.HubID {
		return errors.New("vnvr: bad grant")
	}
	c.Close()
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	c.gen++
	gen := c.gen
	c.cancel = cancel // Close during the Dial stops it
	c.mu.Unlock()
	c.state("connecting", "")
	s, err := session.Dial(ctx, session.Options{Key: c.key, HubPub: hubPub, Relay: g.Relay, Direct: g.Direct, Client: c.version,
		API: rtc.NewAPIWith(mobileRTC())})
	c.mu.Lock()
	stale := c.gen != gen
	if err == nil && !stale {
		c.sess = s
	}
	c.mu.Unlock()
	if stale {
		// Closed or replaced meanwhile: leave no session behind and report
		// no state, which would be taken for the current connection's.
		cancel()
		if s != nil {
			s.Close()
		}
		return ErrCanceled
	}
	if err != nil {
		cancel()
		if errors.Is(err, session.ErrNotPaired) {
			c.state("revoked", err.Error())
		} else {
			c.state("offline", err.Error())
		}
		return err
	}
	path, _ := s.Path()
	c.state("online", path)
	// A Hub that stops answering right here must not hold Connect up (it has no other limit).
	sub, done := context.WithTimeout(ctx, 10*time.Second)
	_ = s.RPC.Call(sub, proto.MethodEventsSubscribe, struct{}{}, nil)
	done()
	go c.watch(ctx, s)
	return nil
}

func (c *Client) watch(ctx context.Context, s *session.Session) {
	for {
		select {
		case n, ok := <-s.Notifications():
			if !ok {
				c.ended(s)
				return
			}
			c.mu.Lock()
			l := c.listener
			c.mu.Unlock()
			if l != nil {
				b, _ := json.Marshal(n.Params)
				l.OnNotify(n.Method, string(b))
			}
		case <-s.Done():
			time.Sleep(50 * time.Millisecond) // let a queued session.closed be read
			c.ended(s)
			return
		case <-ctx.Done():
			return
		}
	}
}

func (c *Client) ended(s *session.Session) {
	c.mu.Lock()
	if c.sess != s {
		c.mu.Unlock()
		return
	}
	c.sess = nil
	c.mu.Unlock()
	switch s.Reason() {
	case proto.ReasonRevoked:
		c.state("revoked", "This phone was removed from the Hub; pair again")
	case proto.ReasonDisabled:
		c.state("offline", "Remote access is off on the Hub")
	default:
		c.state("offline", "Connection to the Hub lost")
	}
}

// Path is "lan", "p2p" or "relay" (or "" when not connected).
func (c *Client) Path() string {
	s := c.current()
	if s == nil {
		return ""
	}
	p, _ := s.Path()
	return p
}

// Hello is the Hub's hello result as JSON (hubId, hubName, role, perms...).
func (c *Client) Hello() string {
	s := c.current()
	if s == nil {
		return ""
	}
	b, _ := json.Marshal(s.Hello)
	return string(b)
}

func (c *Client) current() *session.Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sess
}

// ErrCanceled ends a Connect that Close or a newer Connect replaced.
var ErrCanceled = errors.New("vnvr: connecting was canceled")

var errOffline = errors.New("vnvr: not connected to the Hub")

// Call sends any remote method allowed by docs/reference/hub-protocol.md with params
// as JSON and returns the result as JSON (events.list, recordings.search,
// playback.open, ptz.*, snapshot.get...).
func (c *Client) Call(method, paramsJSON string) (string, error) {
	s := c.current()
	if s == nil {
		return "", errOffline
	}
	var params any = struct{}{}
	if paramsJSON != "" {
		params = json.RawMessage(paramsJSON)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var res json.RawMessage
	if err := s.RPC.Call(ctx, method, params, &res); err != nil {
		return "", err
	}
	return string(res), nil
}

// DevicesList is the Hub's devices.list result as JSON.
func (c *Client) DevicesList() (string, error) { return c.Call("devices.list", "") }

// LiveOpen opens a live track (stream "main" or "sub") and starts its
// media channel; frames go to the MediaSink. It returns the track id.
func (c *Client) LiveOpen(deviceID string, channel int, stream string) (string, error) {
	p, _ := json.Marshal(map[string]any{"deviceId": deviceID, "channel": channel, "stream": stream})
	return c.openTrack("live.open", string(p))
}

// PlaybackOpen is LiveOpen for playback.open (params as JSON).
func (c *Client) PlaybackOpen(paramsJSON string) (string, error) {
	return c.openTrack("playback.open", paramsJSON)
}

func (c *Client) openTrack(method, paramsJSON string) (string, error) {
	s := c.current()
	if s == nil {
		return "", errOffline
	}
	res, err := c.Call(method, paramsJSON)
	if err != nil {
		return "", err
	}
	var r struct {
		TrackID string `json:"trackId"`
	}
	if json.Unmarshal([]byte(res), &r) != nil || r.TrackID == "" {
		return "", errors.New("vnvr: no track in the Hub's answer")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	c.tracks[r.TrackID] = &track{cancel: cancel}
	codecs := c.codecs
	c.mu.Unlock()
	go c.pump(ctx, s, r.TrackID, codecs)
	return r.TrackID, nil
}

func (c *Client) emit(id string, kind int32, b []byte) {
	c.mu.Lock()
	sink := c.sink
	c.mu.Unlock()
	if sink != nil {
		sink.OnMedia(id, kind, b)
	}
}

func (c *Client) pump(ctx context.Context, s *session.Session, id, codecs string) {
	reason := ""
	defer func() {
		c.mu.Lock()
		delete(c.tracks, id)
		l := c.listener
		c.mu.Unlock()
		if l != nil {
			l.OnTrackClosed(id, reason)
		}
	}()
	octx, ocancel := context.WithTimeout(ctx, 15*time.Second)
	m, err := s.OpenMedia(octx, id, codecs)
	ocancel()
	if err != nil {
		if ctx.Err() == nil {
			reason = err.Error()
			c.emit(id, KindError, []byte(reason))
		}
		return
	}
	stop := context.AfterFunc(ctx, m.Close)
	defer stop()
	defer m.Close()
	c.emit(id, KindMime, []byte(m.Mime()))
	for {
		frag, err := m.Next()
		if err != nil {
			if ctx.Err() == nil {
				reason = err.Error()
				c.emit(id, KindError, []byte(reason))
			}
			return
		}
		c.emit(id, KindEnd, frag)
	}
}

// LiveClose stops a track (live or playback).
func (c *Client) LiveClose(trackID string) error {
	c.mu.Lock()
	t := c.tracks[trackID]
	c.mu.Unlock()
	if t != nil {
		t.cancel()
	}
	s := c.current()
	if s == nil {
		return nil
	}
	p, _ := json.Marshal(map[string]string{"trackId": trackID})
	_, err := c.Call("live.close", string(p))
	return err
}

// Close ends the session and every track.
func (c *Client) Close() {
	c.mu.Lock()
	s, cancel := c.sess, c.cancel
	c.sess, c.cancel = nil, nil
	c.gen++
	tr := c.tracks
	c.tracks = map[string]*track{}
	c.mu.Unlock()
	for _, t := range tr {
		t.cancel()
	}
	if cancel != nil {
		cancel()
	}
	if s != nil {
		s.Close()
	}
}
