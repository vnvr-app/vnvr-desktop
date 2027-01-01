// Package drivers defines what a vendor driver must do. Each vendor lives in its
// own sub-package (hikvision/, dahua/, onvif/, rtsp/) and registers itself in init.
// The v0.1 surface is live view only; playback, PTZ and events are added in v0.2
// as separate optional interfaces, so existing drivers keep compiling.
package drivers

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Target is how to reach one device. Drivers are stateless: every call gets a Target.
type Target struct {
	Host   string
	Port   int // HTTP port; 0 means the driver default
	HTTPS  bool
	Creds  model.Credentials
	Client *http.Client // nil means a default client with a 5 s timeout
	// RTSPURL is used by the rtsp driver only.
	RTSPURL string
	// Attached is the id of a camera of this computer, or of the paired phone
	// (webcam and phone drivers only).
	Attached string
	// RTSPPort overrides the vendor's default RTSP port (0 means the default).
	// Set when the device is reached through a tunnel, e.g. vendor P2P, where
	// RTSP is served on a loopback port. Only the dahua driver honours it so far.
	RTSPPort int
	// DahuaPort is where Dahua's own protocol (37777) is served behind a
	// tunnel; 0 means the device's own port.
	DahuaPort int
	// HTTPSPort is where the device's port 443 is served behind a tunnel; 0
	// means the tunnel does not carry it.
	HTTPSPort int
	// Timeout, when set, replaces the driver's own bound on one request (HTTP,
	// RTSP DESCRIBE, the wait for an event stream's headers). Set for a slow
	// path such as vendor P2P through the vendor's relay; the caller's context
	// still applies.
	Timeout time.Duration
}

// Driver is the v0.1 contract.
type Driver interface {
	Vendor() model.Vendor
	// Probe identifies the device and checks the credentials.
	Probe(ctx context.Context, t Target) (*model.DeviceInfo, error)
	// Channels lists channels with names, online state and stream codecs.
	Channels(ctx context.Context, t Target) ([]model.Channel, error)
	// LiveSource returns the go2rtc source for a channel stream, credentials included.
	// The result is secret: pass it to the stream manager only, never log it.
	LiveSource(t Target, channel int, kind model.StreamKind) (string, error)
	// Snapshot returns a JPEG of the channel.
	Snapshot(ctx context.Context, t Target, channel int) ([]byte, error)
}

// Tester is a driver whose Probe does not show that the camera gives a
// picture. Test does, before the camera is added.
type Tester interface {
	Test(ctx context.Context, t Target) error
}

// PortFinder is a driver that can ask a device which HTTP port its API is on,
// when the one the user typed leads nowhere.
type PortFinder interface {
	// FindPort returns a port other than t.Port, or 0.
	FindPort(ctx context.Context, t Target) int
}

// Errors every driver maps its failures to, so the UI can show the right message.
var (
	ErrAuth        = errors.New("wrong username or password")
	ErrLocked      = errors.New("account locked by the device after failed logins")
	ErrUnreachable = errors.New("device not reachable")
	ErrUnsupported = errors.New("not supported by this device")
	ErrNoChannel   = errors.New("no such channel")
	// ErrRefused: the device answered that the request itself was wrong, or
	// that it failed on it.
	ErrRefused = errors.New("request refused by the device")
	// ErrRTSPDigest: the camera accepts only SHA-256 sign-in for video, which
	// the video engine (go2rtc) does not speak. Not a wrong password.
	ErrRTSPDigest = errors.New("RTSP sign-in needs Digest SHA-256, which is not supported")
)

var (
	mu       sync.RWMutex
	registry = map[model.Vendor]Driver{}
)

// Register is called from a driver package's init.
func Register(d Driver) {
	mu.Lock()
	defer mu.Unlock()
	registry[d.Vendor()] = d
}

// Get returns the driver for a vendor.
func Get(v model.Vendor) (Driver, bool) {
	mu.RLock()
	defer mu.RUnlock()
	d, ok := registry[v]
	return d, ok
}

// Vendors lists registered vendors, sorted.
func Vendors() []model.Vendor {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]model.Vendor, 0, len(registry))
	for v := range registry {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Move is one continuous PTZ motion: pan, tilt and zoom speeds in -1..1, where
// positive pan is right, positive tilt is up and positive zoom is in (tele).
type Move struct {
	Pan, Tilt, Zoom float64
}

// IsZero reports whether the move has no motion on any axis.
func (m Move) IsZero() bool { return m.Pan == 0 && m.Tilt == 0 && m.Zoom == 0 }

// PTZ is the optional pan-tilt-zoom capability. A driver that implements it may
// still return ErrUnsupported for a channel without a PTZ head.
type PTZ interface {
	// PTZMove starts (or changes) a continuous move.
	PTZMove(ctx context.Context, t Target, channel int, m Move) error
	// PTZStop ends the move started with last.
	PTZStop(ctx context.Context, t Target, channel int, last Move) error
	// PTZGotoPreset moves to a stored preset (1-based).
	PTZGotoPreset(ctx context.Context, t Target, channel int, preset int) error
}

// Playback is the optional capability to search and replay recordings stored
// on the device. Times are real instants; drivers convert to the device clock.
type Playback interface {
	// Recordings lists recordings that overlap [from, to), oldest first.
	Recordings(ctx context.Context, t Target, channel int, from, to time.Time) ([]model.Recording, error)
	// PlaybackSource returns the go2rtc source that replays from start. It is
	// secret (credentials included): pass it to the stream manager only.
	PlaybackSource(ctx context.Context, t Target, channel int, start time.Time, kind model.StreamKind) (string, error)
}

// MergeRecordings sorts recordings, clips them to [from, to) and joins
// neighbours of the same kind that are at most 2 s apart.
func MergeRecordings(in []model.Recording, from, to time.Time) []model.Recording {
	sort.Slice(in, func(i, j int) bool { return in[i].Start.Before(in[j].Start) })
	var out []model.Recording
	for _, r := range in {
		if r.Start.Before(from) {
			r.Start = from.UTC()
		}
		if r.End.After(to) {
			r.End = to.UTC()
		}
		if !r.End.After(r.Start) {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Event == r.Event && !r.Start.After(out[n-1].End.Add(2*time.Second)) {
			if r.End.After(out[n-1].End) {
				out[n-1].End = r.End
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

// LiveResolver is a driver that has to ask the device for a live stream's
// address. LiveSource then gives a form the video engine does not take.
type LiveResolver interface {
	ResolveLive(ctx context.Context, t Target, channel int, kind model.StreamKind) (string, error)
}

// VideoSealer is a driver that can ask the device whether its stream
// encryption is on. known is false when the device does not say.
type VideoSealer interface {
	VideoSealed(ctx context.Context, t Target) (on, known bool)
}

// LiveAddress is the source to give the video engine for a live stream.
func LiveAddress(ctx context.Context, d Driver, t Target, channel int, kind model.StreamKind) (string, error) {
	if r, ok := d.(LiveResolver); ok {
		return r.ResolveLive(ctx, t, channel, kind)
	}
	return d.LiveSource(t, channel, kind)
}
