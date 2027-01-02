// Package fakes holds in-memory stand-ins for the drivers, discovery and stream
// packages, so the host (RPC, app handlers) runs and is tested before the real
// implementations land. vnvr-core --fake wires them too.
package fakes

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/devtools"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Registry is a driver registry not tied to the global one in package drivers.
type Registry struct {
	m map[model.Vendor]drivers.Driver
}

// NewRegistry returns a registry holding ds.
func NewRegistry(ds ...drivers.Driver) *Registry {
	r := &Registry{m: map[model.Vendor]drivers.Driver{}}
	for _, d := range ds {
		r.m[d.Vendor()] = d
	}
	return r
}

func (r *Registry) Get(v model.Vendor) (drivers.Driver, bool) { d, ok := r.m[v]; return d, ok }

func (r *Registry) Vendors() []model.Vendor {
	out := make([]model.Vendor, 0, len(r.m))
	for v := range r.m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Driver simulates one vendor. It accepts Username/Password (any username if
// Username is empty); hosts starting with "unreachable" or "10.255." fail with
// ErrUnreachable, and the password "locked" with ErrLocked.
type Driver struct {
	VendorName   model.Vendor
	Username     string
	Password     string
	ChannelCount int    // default 16 (1 for vendor rtsp)
	Codec        string // reported for main streams; sub is always h264
	// OnlyHosts, if set, limits the hosts this driver recognises; other hosts
	// fail with ErrUnreachable (to test vendor auto-detection).
	OnlyHosts []string

	ptzMu    sync.Mutex
	ptzCalls []string

	// ClockOffset is how far the fake device clock is ahead of the
	// computer's; SetDeviceTime resets it.
	ClockOffset time.Duration
	clockMu     sync.Mutex
	clockSets   int

	// EventEvery, if set, makes every event subscription emit a made-up
	// motion event on a random channel this often (vnvr-core --fake).
	EventEvery time.Duration
	evMu       sync.Mutex
	evSubs     map[int]func(model.Event)
	evNext     int

	// Device configuration (config.go), created on first use.
	cfgOnce sync.Once
	// cfg is read by every call (movedAway) while Config may create it.
	cfg atomic.Pointer[FakeConfig]
	// pwMu guards Password and OnlyHosts once the fake is in use
	// (ChangePassword, SetOnlyHosts).
	pwMu       sync.Mutex
	down       []int // SetDown
	stateReads atomic.Int32
	// NoSnapshot acts as a camera without still pictures (vendor P2P, RTSP).
	NoSnapshot bool
	// Picture, when set, is what Snapshot returns.
	Picture []byte
	// OnSnapshot, when set, runs while Snapshot is asked for a picture.
	OnSnapshot func()
}

func (d *Driver) Vendor() model.Vendor { return d.VendorName }

func (d *Driver) count() int {
	if d.VendorName == model.VendorRTSP {
		return 1
	}
	if d.ChannelCount > 0 {
		return d.ChannelCount
	}
	return 16
}

var _ drivers.StateReader = (*Driver)(nil)

// SetDown makes the cameras of channels lost; the others have a picture.
func (d *Driver) SetDown(channels ...int) {
	d.pwMu.Lock()
	d.down = channels
	d.pwMu.Unlock()
}

// StateReads counts calls of ChannelStates.
func (d *Driver) StateReads() int { return int(d.stateReads.Load()) }

// ChannelStates implements drivers.StateReader.
func (d *Driver) ChannelStates(_ context.Context, t drivers.Target) (drivers.ChannelStates, error) {
	d.stateReads.Add(1)
	out := drivers.ChannelStates{Known: map[int]drivers.ChannelState{}, Others: drivers.StateUp}
	if err := d.check(t); err != nil {
		return out, err
	}
	d.pwMu.Lock()
	defer d.pwMu.Unlock()
	for _, c := range d.down {
		out.Known[c] = drivers.StateDown
	}
	return out, nil
}

// Knock stands in for opening a device's ports.
func Knock(_ context.Context, d *model.Device, _ drivers.Target) bool {
	return !strings.HasPrefix(d.Host, "unreachable") && !strings.HasPrefix(d.Host, "10.255.")
}

// SetOnlyHosts changes OnlyHosts while the fake is in use.
func (d *Driver) SetOnlyHosts(hosts []string) {
	d.pwMu.Lock()
	d.OnlyHosts = hosts
	d.pwMu.Unlock()
}

func (d *Driver) check(t drivers.Target) error {
	host := t.Host
	if host == "" || strings.HasPrefix(host, "unreachable") || strings.HasPrefix(host, "10.255.") {
		return drivers.ErrUnreachable
	}
	d.pwMu.Lock()
	only := d.OnlyHosts
	d.pwMu.Unlock()
	if len(only) > 0 {
		found := false
		for _, h := range only {
			found = found || h == host
		}
		if !found {
			return drivers.ErrUnreachable
		}
	}
	if d.movedAway(t) {
		return drivers.ErrUnreachable
	}
	if t.Creds.Password == "locked" {
		return drivers.ErrLocked
	}
	d.pwMu.Lock()
	pw := d.Password
	d.pwMu.Unlock()
	if (d.Username != "" && t.Creds.Username != d.Username) || t.Creds.Password != pw {
		return drivers.ErrAuth
	}
	return nil
}

func (d *Driver) Probe(ctx context.Context, t drivers.Target) (*model.DeviceInfo, error) {
	if err := d.check(t); err != nil {
		return nil, err
	}
	return &model.DeviceInfo{Vendor: d.VendorName, Model: "FAKE-" + strings.ToUpper(string(d.VendorName)),
		Serial: "FAKE0001", Firmware: "V1.0.0", ChannelCount: d.count()}, nil
}

func (d *Driver) Channels(ctx context.Context, t drivers.Target) ([]model.Channel, error) {
	if err := d.check(t); err != nil {
		return nil, err
	}
	codec := d.Codec
	if codec == "" {
		codec = "h264"
	}
	out := make([]model.Channel, d.count())
	for i := range out {
		out[i] = model.Channel{Index: i + 1, Name: fmt.Sprintf("Camera %02d", i+1), Online: true,
			Main: model.StreamInfo{Codec: codec, Width: 2560, Height: 1440},
			Sub:  model.StreamInfo{Codec: "h264", Width: 640, Height: 360}}
	}
	return out, nil
}

// LiveSource returns an RTSP URL with the credentials in it, like real drivers.
func (d *Driver) LiveSource(t drivers.Target, channel int, kind model.StreamKind) (string, error) {
	if channel < 1 || channel > d.count() {
		return "", drivers.ErrNoChannel
	}
	if d.VendorName == model.VendorRTSP && t.RTSPURL != "" {
		return strings.Replace(t.RTSPURL, "rtsp://", "rtsp://"+t.Creds.Username+":"+t.Creds.Password+"@", 1), nil
	}
	sub := 1
	if kind == model.StreamSub {
		sub = 2
	}
	return fmt.Sprintf("rtsp://%s:%s@%s:554/Streaming/Channels/%d0%d", t.Creds.Username, t.Creds.Password, t.Host, channel, sub), nil
}

// Snapshot returns Picture, or a plain grey JPEG.
func (d *Driver) Snapshot(ctx context.Context, t drivers.Target, channel int) ([]byte, error) {
	if err := d.check(t); err != nil {
		return nil, err
	}
	if channel < 1 || channel > d.count() {
		return nil, drivers.ErrNoChannel
	}
	if d.NoSnapshot {
		return nil, drivers.ErrUnsupported
	}
	if d.OnSnapshot != nil {
		d.OnSnapshot()
	}
	if d.Picture != nil {
		return d.Picture, nil
	}
	return grey(), nil
}

// grey is a plain picture that decodes.
var grey = sync.OnceValue(func() []byte {
	img := image.NewGray(image.Rect(0, 0, 320, 180))
	for i := range img.Pix {
		img.Pix[i] = 128
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		panic(err)
	}
	return b.Bytes()
})

// DefaultRegistry is what vnvr-core --fake uses: Hikvision, Dahua and ONVIF
// fakes accepting admin/fake, and an RTSP fake.
func DefaultRegistry() *Registry {
	return NewRegistry(
		NewSecureDriver(&Driver{VendorName: model.VendorHikvision, Username: "admin", Password: "fake", Codec: "h265", EventEvery: 20 * time.Second},
			drivers.SecurityReport{
				P2P:        &drivers.Toggle{Service: "Hik-Connect", Enabled: true},
				UPnP:       &drivers.UPnPState{Enabled: true, Mappings: []drivers.PortMapping{{Service: "HTTP", Protocol: "TCP", Internal: 80, External: 8080, Active: true}}},
				Firmware:   "V5.5.0 build 200101",
				DeviceType: "ipc",
			}),
		&Driver{VendorName: model.VendorDahua, Username: "admin", Password: "fake", OnlyHosts: []string{"192.168.1.108"}, EventEvery: 45 * time.Second},
		&Driver{VendorName: model.VendorONVIF, Username: "admin", Password: "fake"},
		&Driver{VendorName: model.VendorRTSP, Password: "fake"},
	)
}

// Scan returns a fixed list of devices after a short delay (bounded by timeout).
func Scan(ctx context.Context, timeout time.Duration) ([]model.Found, error) {
	wait := min(timeout, 200*time.Millisecond)
	select {
	case <-time.After(wait):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	no := false
	return []model.Found{
		{Via: "sadp", Vendor: model.VendorHikvision, Host: "192.168.1.64", Port: 80, MAC: "00:00:5e:00:53:01", Model: "FAKE-HIKVISION", Interface: "en0"},
		{Via: "dhip", Vendor: model.VendorDahua, Host: "192.168.1.108", Port: 80, MAC: "00:00:5e:00:53:02", Model: "FAKE-DAHUA", Interface: "en0"},
		{Via: "sadp", Vendor: model.VendorHikvision, Host: "192.168.1.65", Port: 80, MAC: "00:00:5e:00:53:03", Interface: "en0", Activated: &no},
	}, nil
}

// ScanHosts is a fixed Tools scan: the cameras of Scan plus the other
// things a home LAN holds.
func ScanHosts(ctx context.Context, timeout time.Duration) ([]model.Host, error) {
	found, err := Scan(ctx, timeout)
	if err != nil {
		return nil, err
	}
	out := []model.Host{
		{IP: "192.168.1.1", MAC: "00:00:5e:00:53:a1", Kind: model.KindRouter, Ports: []int{53, 80, 443}, Server: "Linux UPnP/1.0 miniupnpd/2.2", Hostname: "router.lan", Via: []string{"ssdp", "tcp", "arp"}, Interface: "en0"},
		{IP: "192.168.1.20", MAC: "00:00:5e:00:53:a2", Kind: model.KindComputer, Via: []string{"self"}, Interface: "en0", Self: true},
		{IP: "192.168.1.35", MAC: "00:00:5e:00:53:a3", Kind: model.KindPrinter, Ports: []int{80, 9100}, Via: []string{"tcp", "arp"}, Interface: "en0"},
		{IP: "192.168.1.41", MAC: "52:00:5e:00:53:a4", Kind: model.KindPhone, Ports: []int{62078}, Via: []string{"tcp", "arp"}, Interface: "en0"},
		{IP: "192.168.1.77", MAC: "00:00:5e:00:53:a5", Kind: model.KindOther, Via: []string{"arp"}, Interface: "en0"},
	}
	for _, f := range found {
		kind := model.KindCamera
		if f.Vendor == model.VendorDahua {
			kind = model.KindRecorder
		}
		out = append(out, model.Host{IP: f.Host, MAC: f.MAC, Kind: kind, Vendor: f.Vendor, Model: f.Model, Port: f.Port, Ports: []int{80, 554}, Activated: f.Activated, Via: []string{f.Via, "tcp", "arp"}, Interface: f.Interface})
	}
	return out, nil
}

// Manager records streams instead of running go2rtc.
type Manager struct {
	mu      sync.Mutex
	streams map[string]string
	Started bool
	codecs  map[string]string
	ensures int
}

// Record implements stream.Recorder: it writes a small fake MP4 header, then
// a chunk every 20 ms until ctx ends.
func (m *Manager) Record(ctx context.Context, name string, w io.Writer) (int64, error) {
	m.mu.Lock()
	_, ok := m.streams[name]
	m.mu.Unlock()
	if !ok {
		return 0, fmt.Errorf("stream: record: HTTP 404")
	}
	var n int64
	k, err := w.Write([]byte("\x00\x00\x00\x18ftypiso5"))
	n += int64(k)
	for err == nil {
		select {
		case <-ctx.Done():
			return n, nil
		case <-time.After(20 * time.Millisecond):
		}
		k, err = w.Write(make([]byte, 64))
		n += int64(k)
	}
	return n, err
}

func NewManager() *Manager {
	return &Manager{streams: map[string]string{}, codecs: map[string]string{}}
}

// SetCodec sets what Codec reports for a stream (default "h264").
func (m *Manager) SetCodec(name, codec string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.codecs[name] = codec
}

// Ensures counts Ensure calls.
func (m *Manager) Ensures() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensures
}

func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Started = true
	return nil
}

func (m *Manager) Ensure(ctx context.Context, name, source string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.streams[name] = source
	m.ensures++
	return nil
}

func (m *Manager) Remove(ctx context.Context, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.streams, name)
	return nil
}

func (m *Manager) Codec(ctx context.Context, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.streams[name]; !ok {
		return "", fmt.Errorf("stream %s not found", name)
	}
	if c, ok := m.codecs[name]; ok {
		return c, nil
	}
	return "h264", nil
}

func (m *Manager) Stop() error { return nil }

// Has reports whether a stream is active.
// Sources returns a copy of every stream's source.
func (m *Manager) Sources() map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]string, len(m.streams))
	for k, v := range m.streams {
		out[k] = v
	}
	return out
}

func (m *Manager) Has(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.streams[name]
	return ok
}

// Names lists active streams.
func (m *Manager) Names() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.streams))
	for n := range m.streams {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Gateway issues tickets without serving media.
type Gateway struct {
	mu     sync.Mutex
	addr   string
	issued map[string]string // trackID -> stream name
	closed []string
	Files  []string // paths given to ServeFile
}

func NewGateway() *Gateway {
	return &Gateway{addr: "127.0.0.1:18555", issued: map[string]string{}}
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (g *Gateway) Issue(streamName string, ttl time.Duration) (stream.Ticket, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	id := "t" + randHex(6)
	g.issued[id] = streamName
	base := "http://" + g.addr
	return stream.Ticket{
		TrackID:   id,
		WebRTCURL: base + "/webrtc/" + id,
		MSEURL:    "ws://" + g.addr + "/mse/" + id,
		Token:     randHex(16),
		ExpiresAt: time.Now().Add(ttl).UTC(),
	}, nil
}

// ServeFile records the path and returns a fake URL.
func (g *Gateway) ServeFile(path string, ttl time.Duration) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.Files = append(g.Files, path)
	return "http://127.0.0.1:1/file/fake", nil
}

func (g *Gateway) Close(trackID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.issued, trackID)
	g.closed = append(g.closed, trackID)
}

func (g *Gateway) Addr() string { return g.addr }

// IssueSource records a remote track (fake mode cannot play it).
func (g *Gateway) IssueSource(_ stream.MSEOpener, ttl time.Duration) (stream.Ticket, error) {
	t, err := g.Issue("remote", ttl)
	t.WebRTCURL = ""
	return t, err
}

// Open lists tracks issued and not closed.
func (g *Gateway) Open() map[string]string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[string]string{}
	for k, v := range g.issued {
		out[k] = v
	}
	return out
}

// MemVault is an in-memory vault.Vault.
type MemVault struct {
	mu sync.Mutex
	m  map[string][]byte
}

func NewMemVault() *MemVault { return &MemVault{m: map[string][]byte{}} }

func (v *MemVault) Put(key string, secret []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.m[key] = append([]byte{}, secret...)
	return nil
}

func (v *MemVault) Get(key string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	b, ok := v.m[key]
	if !ok {
		return nil, vault.ErrNotFound
	}
	return append([]byte{}, b...), nil
}

func (v *MemVault) Delete(key string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.m, key)
	return nil
}

// Keys lists stored keys.
func (v *MemVault) Keys() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]string, 0, len(v.m))
	for k := range v.m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var (
	_ drivers.Driver = (*Driver)(nil)
	_ stream.Manager = (*Manager)(nil)
	_ stream.Gateway = (*Gateway)(nil)
	_ vault.Vault    = (*MemVault)(nil)
)

// PTZMove records the call (fake drivers support PTZ on every channel).
func (d *Driver) PTZMove(_ context.Context, _ drivers.Target, channel int, m drivers.Move) error {
	return d.recordPTZ(channel, fmt.Sprintf("move %d %.1f %.1f %.1f", channel, m.Pan, m.Tilt, m.Zoom))
}

// PTZStop records the call.
func (d *Driver) PTZStop(_ context.Context, _ drivers.Target, channel int, _ drivers.Move) error {
	return d.recordPTZ(channel, fmt.Sprintf("stop %d", channel))
}

// PTZGotoPreset records the call.
func (d *Driver) PTZGotoPreset(_ context.Context, _ drivers.Target, channel int, preset int) error {
	return d.recordPTZ(channel, fmt.Sprintf("preset %d %d", channel, preset))
}

func (d *Driver) recordPTZ(channel int, s string) error {
	if channel < 1 || channel > d.count() {
		return drivers.ErrNoChannel
	}
	d.ptzMu.Lock()
	defer d.ptzMu.Unlock()
	d.ptzCalls = append(d.ptzCalls, s)
	return nil
}

// PTZCalls returns the PTZ calls so far.
func (d *Driver) PTZCalls() []string {
	d.ptzMu.Lock()
	defer d.ptzMu.Unlock()
	return append([]string(nil), d.ptzCalls...)
}

var _ drivers.Clock = (*Driver)(nil)

// DeviceTime implements drivers.Clock.
func (d *Driver) DeviceTime(ctx context.Context, t drivers.Target) (drivers.DeviceTime, error) {
	if err := d.check(t); err != nil {
		return drivers.DeviceTime{}, err
	}
	d.clockMu.Lock()
	off := d.ClockOffset
	d.clockMu.Unlock()
	now := time.Now().Add(off)
	_, z := now.Zone()
	return drivers.DeviceTime{Wall: drivers.Wall(now), Offset: z, HasOffset: true}, nil
}

// SetDeviceTime implements drivers.Clock.
func (d *Driver) SetDeviceTime(ctx context.Context, t drivers.Target, now time.Time) error {
	if err := d.check(t); err != nil {
		return err
	}
	d.clockMu.Lock()
	d.ClockOffset = time.Until(now)
	d.clockSets++
	d.clockMu.Unlock()
	return nil
}

// ClockSets counts SetDeviceTime calls.
func (d *Driver) ClockSets() int {
	d.clockMu.Lock()
	defer d.clockMu.Unlock()
	return d.clockSets
}

// Activate stands in for devtools.Activate in fake mode: it checks the
// password rules and accepts 192.168.1.65, the factory-new unit in Scan.
func Activate(_ context.Context, s devtools.ActivateSpec) error {
	if p := devtools.ActivationProblem(s.Vendor, s.Password); p != "" {
		return &devtools.Invalid{Message: p}
	}
	if s.Host != "192.168.1.65" {
		return devtools.ErrAlreadyActive
	}
	return nil
}

// SetPassword changes the password the fake accepts while it is in use.
func (d *Driver) SetPassword(pw string) {
	d.pwMu.Lock()
	d.Password = pw
	d.pwMu.Unlock()
}

// SetClockOffset changes how far the fake device clock is ahead.
func (d *Driver) SetClockOffset(off time.Duration) {
	d.clockMu.Lock()
	d.ClockOffset = off
	d.clockMu.Unlock()
}
