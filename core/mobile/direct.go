package vnvrmobile

// Direct devices: cameras and recorders the phone reaches itself, without a
// Hub (mobile MVP, "all-in-one" client). The vendor drivers, the Dahua P2P
// link and the playback speed proxy are the desktop core's own
// (internal/drivers, internal/link/dahuap2p, internal/rtspscale); only the
// media path differs: the desktop runs go2rtc as a sidecar process, which a
// phone cannot, so the RTSP client and the fMP4 muxer of go2rtc run in this
// process (see directmedia.go) and hand fragments to the same MediaSink as
// Hub tracks.
//
// Nothing is stored: the app keeps the device list and the logins (Keychain)
// and calls Add again at every launch.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	_ "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/onvif"
	rtsplink "github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link/dahuap2p"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
)

// Errors of direct devices. The messages are the desktop core's (app
// package), so the UI shows the same text for a Hub device and a direct one;
// ErrorCode maps them to codes.
var (
	ErrDeviceAuth      = errors.New("Wrong username or password")
	ErrDeviceLocked    = errors.New("Device account locked after failed logins")
	ErrUnreachable     = errors.New("Device not reachable")
	ErrUnsupported     = errors.New("Not supported by this device")
	ErrDeviceNotFound  = errors.New("Device not found")
	ErrChannelNotFound = errors.New("Channel not found")
	ErrTrackNotFound   = errors.New("Track not found")
	ErrP2PNotFound     = errors.New("The vendor cloud does not know this serial number, or the device is offline. Check the serial number and that P2P is on in the device.")
	ErrP2PRefused      = errors.New("The vendor cloud knows this device but does not let other apps connect to it. Add it by its IP address instead.")
	ErrP2PLogin        = errors.New("The camera did not answer. It checks the password before it connects: check the user name and password (the safety code on the label, unless you changed it), and that the camera is online.")
	ErrP2PSignIn       = errors.New("The device is not taking sign-ins through P2P at the moment. This does not mean that the password is wrong. Wait a minute, then try again.")
	ErrP2PNoPath       = errors.New("Could not connect to the device through P2P. Try again, or from another network.")
	ErrTalkOwn         = errors.New("The recorder does not pass sound on to this camera. Add the camera by its own IP address to talk.")
	// ErrInvalid prefixes every "Invalid …" message.
	ErrInvalid = errors.New("Invalid")
)

func invalidf(what string) error { return fmt.Errorf("%w %s", ErrInvalid, what) }

// Link values accepted by Direct.Add.
const (
	LinkP2P     = "p2p"     // Dahua/KBVision by serial number (Dahua P2P, relay fallback automatic)
	LinkAddress = "address" // host (IP, domain, DDNS) and port
)

const (
	probeTimeout    = 8 * time.Second
	probeTimeoutP2P = 20 * time.Second
	maxSearchSpan   = 8 * 24 * time.Hour
	ptzDeadman      = 500 * time.Millisecond
	ptzCallTimeout  = 3 * time.Second
)

// directInput is what Direct.Add takes, as JSON.
type directInput struct {
	// ID is the app's stable id for the device (kept with the login in the
	// Keychain). Empty: Add makes one; keep the id of its answer.
	ID string `json:"id"`
	// Link is "p2p" or "address" ("" means address; "dahua-p2p" is p2p).
	Link string `json:"link"`
	// Vendor: "hikvision" (also "hilook"), "dahua" (also "kbvision",
	// "imou"), "onvif", "xmeye" (reached through ONVIF), or "" to try
	// Hikvision, Dahua then ONVIF. Ignored for p2p (always Dahua). "rtsp" is
	// a camera known only by its stream address (RTSPURL).
	Vendor string `json:"vendor"`
	Serial string `json:"serial,omitempty"`
	Host   string `json:"host,omitempty"`
	// Port is the device's HTTP (web/ONVIF) port; 0 means 80.
	Port int `json:"port,omitempty"`
	// RTSPPort is the RTSP port when it is not 554 (a DDNS port forward).
	RTSPPort int `json:"rtspPort,omitempty"`
	// RTSPURL is the stream address of vendor "rtsp" (rtsp:// or rtsps://);
	// Host and Port are then taken from it. A login in it is used when User
	// and Password are empty, and never kept in the address.
	RTSPURL  string `json:"rtspUrl,omitempty"`
	User     string `json:"user"`
	Password string `json:"password"`
	// Name shown in the app; empty means the model or the host.
	Name string `json:"name,omitempty"`
	// Cached is the device JSON an earlier Add returned. When given and the
	// device cannot be reached now (not a refused login), Add still
	// registers it from this copy, with "reachable": false, so a device
	// that is offline at launch stays in the list; its streams fail until
	// it is back (call Add again to refresh).
	Cached *model.Device `json:"cached,omitempty"`
}

// directDevice is one added device.
type directDevice struct {
	dev      model.Device
	creds    model.Credentials
	drv      drivers.Driver
	rtspPort int
	known    bool // the app has its details from before: it worked already

	// Of a recorder: the addresses of the cameras behind its channels, once
	// asked. Guarded by Direct.mu.
	hosts map[int]dahua.Behind
}

// Direct reaches devices without a Hub. One per app; safe for concurrent use.
type Direct struct {
	log *slog.Logger

	mu       sync.Mutex
	devices  map[string]*directDevice
	tracks   map[string]*directTrack
	talking  *directTalk
	sink     MediaSink
	listener Listener
	codecs   string
	p2p      *dahuap2p.Manager
	p2pFile  string // see RememberP2P
	speed    *rtspscale.Proxy
	closed   bool
	stopNet  chan struct{}

	ptz    sync.Map // ptzKey -> *ptzState
	snapMu sync.Map // device id -> *sync.Mutex

	ev eventLog // events of the devices (directevents.go)
}

// NewDirect returns an empty Direct.
func NewDirect() *Direct {
	return &Direct{
		log:     newLog(),
		devices: map[string]*directDevice{},
		tracks:  map[string]*directTrack{},
		codecs:  DefaultCodecs,
	}
}

// startNetWatch runs the network watcher once a P2P link exists.
// Call with d.mu held.
func (d *Direct) startNetWatch() {
	if d.stopNet == nil {
		d.stopNet = make(chan struct{})
		go d.p2p.WatchNetwork(d.stopNet)
	}
}

// SetMediaSink sets where media goes (native code only). Track ids are
// unique within this Direct.
func (d *Direct) SetMediaSink(s MediaSink) { d.mu.Lock(); d.sink = s; d.mu.Unlock() }

// SetListener sets where track ends and device events go (OnTrackClosed,
// and OnNotify "events.new"; OnState is not called).
func (d *Direct) SetListener(l Listener) { d.mu.Lock(); d.listener = l; d.mu.Unlock() }

// SetCodecs sets the codecs the native player decodes (comma-separated MSE
// codec strings, as for Client.SetCodecs).
func (d *Direct) SetCodecs(codecs string) { d.mu.Lock(); d.codecs = codecs; d.mu.Unlock() }

func vendorOf(s string) (model.Vendor, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return "", nil
	case "hikvision", "hilook", "hik":
		return model.VendorHikvision, nil
	case "dahua", "kbvision", "kbv", "imou":
		return model.VendorDahua, nil
	case "onvif", "xmeye", "icsee", "xiongmai":
		return model.VendorONVIF, nil
	case "rtsp":
		return model.VendorRTSP, nil
	}
	return "", invalidf("vendor")
}

// autoOrder: native APIs first (richer info), ONVIF last.
var autoOrder = []model.Vendor{model.VendorHikvision, model.VendorDahua, model.VendorONVIF}

// errRank orders probe failures: the most telling one is reported.
func errRank(err error) int {
	switch {
	case errors.Is(err, drivers.ErrLocked):
		return 4
	case errors.Is(err, drivers.ErrAuth):
		return 3
	case errors.Is(err, drivers.ErrUnsupported):
		return 2
	case errors.Is(err, drivers.ErrUnreachable):
		return 1
	}
	return 0
}

// directErr maps driver and link errors to this package's errors.
func directErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, drivers.ErrAuth):
		return ErrDeviceAuth
	case errors.Is(err, drivers.ErrLocked):
		return ErrDeviceLocked
	case errors.Is(err, drivers.ErrUnreachable), errors.Is(err, context.DeadlineExceeded):
		return ErrUnreachable
	case errors.Is(err, drivers.ErrUnsupported):
		return ErrUnsupported
	case errors.Is(err, drivers.ErrNoChannel):
		return ErrChannelNotFound
	}
	var re *rpc.Error
	if errors.As(err, &re) {
		return errors.New(re.Message)
	}
	return errors.New(rpc.Redact(err.Error()))
}

const idAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

func newID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return string(b)
}

func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// RememberP2P names the file that keeps how each P2P device wants to be asked
// (by a hash of its serial number; no login). Call it before the first Add.
// Without it a device is asked anew each time the app starts.
func (d *Direct) RememberP2P(path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.p2pFile = path
	if d.p2p != nil {
		d.p2p.RememberIn(path)
	}
}

func (d *Direct) p2pManager() (*dahuap2p.Manager, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil, errors.New("vnvr: closed")
	}
	if d.p2p == nil {
		d.p2p = dahuap2p.New(d.log)
		if d.p2pFile != "" {
			d.p2p.RememberIn(d.p2pFile)
		}
		d.startNetWatch()
	}
	return d.p2p, nil
}

// target is how the driver reaches the device now.
func (d *Direct) target(dd *directDevice) (drivers.Target, error) {
	if dd.dev.Link == model.LinkDahuaP2P {
		m, err := d.p2pManager()
		if err != nil {
			return drivers.Target{}, err
		}
		return m.Target(dd.dev.CloudSerial, dd.creds)
	}
	return drivers.Target{Host: dd.dev.Host, Port: dd.dev.Port, Creds: dd.creds, RTSPPort: dd.rtspPort, RTSPURL: dd.dev.RTSPURL}, nil
}

// normalize checks the add request and returns the device skeleton.
func normalize(in *directInput) (*directDevice, error) {
	dd := &directDevice{creds: model.Credentials{Username: in.User, Password: in.Password}}
	dd.known = in.Cached != nil && in.Cached.Info.Vendor != ""
	dd.dev.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(dd.dev.Name) > 100 || len(in.User) > 128 || len(in.Password) > 256 {
		return nil, invalidf("parameters")
	}
	if in.ID != "" && !validID(in.ID) {
		return nil, invalidf("id")
	}
	dd.dev.ID = in.ID
	switch strings.ToLower(in.Link) {
	case LinkP2P, string(model.LinkDahuaP2P):
		if v, err := vendorOf(in.Vendor); err != nil || (v != "" && v != model.VendorDahua) {
			return nil, invalidf("vendor: P2P by serial number is for Dahua and KBVision")
		}
		s := strings.ToUpper(strings.Join(strings.Fields(in.Serial), ""))
		if !dahuap2p.ValidSerial(s) {
			return nil, invalidf("serial number")
		}
		dd.dev.Link, dd.dev.CloudSerial = model.LinkDahuaP2P, s
		dd.dev.Info.Vendor = model.VendorDahua
		return dd, nil
	case "", LinkAddress:
	default:
		return nil, invalidf("link")
	}
	v, err := vendorOf(in.Vendor)
	if err != nil {
		return nil, err
	}
	dd.dev.Info.Vendor = v
	if v == model.VendorRTSP {
		return dd, streamAddress(dd, in.RTSPURL)
	}
	if in.RTSPURL != "" {
		return nil, invalidf("vendor: a stream address is for rtsp")
	}
	host := strings.TrimSpace(in.Host)
	if i := strings.Index(host, "://"); i >= 0 { // "http://my.ddns.net:8080/" typed in
		host = host[i+3:]
	}
	host = strings.TrimSuffix(host, "/")
	port := in.Port
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		if port == 0 {
			port, _ = strconv.Atoi(p)
		}
	}
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "/@ ") {
		return nil, invalidf("host")
	}
	if port < 0 || port > 65535 || in.RTSPPort < 0 || in.RTSPPort > 65535 {
		return nil, invalidf("port")
	}
	if port == 0 {
		port = 80
	}
	dd.dev.Host, dd.dev.Port, dd.rtspPort = host, port, in.RTSPPort
	return dd, nil
}

// streamAddress takes a camera's rtsp:// link: where it is, and the login in it.
func streamAddress(dd *directDevice, link string) error {
	u, err := rtsplink.Parse(link)
	if err != nil || len(link) > 2048 || len(u.Hostname()) > 253 {
		return invalidf("stream address") // never the link itself: it may hold a password
	}
	if u.User != nil {
		if dd.creds.Username == "" && dd.creds.Password == "" {
			dd.creds.Username = u.User.Username()
			dd.creds.Password, _ = u.User.Password()
		}
		u.User = nil
	}
	port := rtsplink.DefaultPort
	if u.Scheme == "rtsps" {
		port = 322
	}
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	dd.dev.RTSPURL, dd.dev.Host, dd.dev.Port, dd.rtspPort = u.String(), u.Hostname(), port, port
	return nil
}

// Add probes a device and registers it; it returns the device as JSON in
// the shape of a Hub's devices.list item (model.Device: id, name, info,
// channels, capabilities, link...), plus "reachable": false when it was
// registered from Cached. Adding an id again replaces that device (its
// open tracks are closed).
func (d *Direct) Add(deviceJSON string) (string, error) {
	var in directInput
	if err := json.Unmarshal([]byte(deviceJSON), &in); err != nil {
		return "", invalidf("parameters")
	}
	dd, err := normalize(&in)
	if err != nil {
		return "", err
	}
	if dd.dev.ID == "" {
		dd.dev.ID = newID(8)
	}
	err = d.probeOrCached(dd, in.Cached)
	reachable := true
	if err != nil {
		if in.Cached == nil || errors.Is(err, ErrDeviceAuth) || errors.Is(err, ErrDeviceLocked) || errors.Is(err, ErrInvalid) {
			if dd.dev.Link == model.LinkDahuaP2P && !d.hasSerial(dd.dev.CloudSerial, dd.dev.ID) {
				if m, e := d.p2pManager(); e == nil {
					m.Forget(dd.dev.CloudSerial)
				}
			}
			return "", err
		}
		// Offline now: keep the app's copy. A device whose video port still
		// answers is not offline: its web interface is only too slow (a camera
		// on a weak Wi-Fi) or busy.
		reachable = dd.dev.Link == model.LinkDirect && (errors.Is(err, errSlow) || errors.Is(err, ErrUnreachable) && in.Cached.Info.Vendor != "" && d.videoAnswers(dd))
		if reachable {
			d.log.Info("device slow, using its saved details", "device", dd.dev.ID)
		}
		c := *in.Cached
		dd.dev.Info, dd.dev.Channels = c.Info, c.Channels
		if dd.dev.Name == "" {
			dd.dev.Name = c.Name
		}
		drv, ok := drivers.Get(c.Info.Vendor)
		if !ok {
			return "", err
		}
		dd.drv = drv
	}
	if dd.dev.Name == "" {
		dd.dev.Name = dd.dev.Info.Model
		if dd.dev.Name == "" {
			dd.dev.Name = dd.dev.Host
		}
		if dd.dev.Name == "" {
			dd.dev.Name = dahuap2p.Mask(dd.dev.CloudSerial)
		}
	}
	if dd.dev.Info.Vendor == model.VendorRTSP && len(dd.dev.Channels) == 1 {
		// Its only camera goes by the device's name, as on the desktop.
		ch := dd.dev.Channels[0]
		ch.Name = dd.dev.Name
		dd.dev.Channels = []model.Channel{ch}
	}
	withCaps(dd)

	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return "", errors.New("vnvr: closed")
	}
	old := d.devices[dd.dev.ID]
	d.devices[dd.dev.ID] = dd
	d.mu.Unlock()
	d.watchEvents(dd)
	if reachable {
		go d.readCameras(dd) // so that Talk does not wait for it
	}
	if old != nil {
		d.closeDeviceTracks(dd.dev.ID)
		if old.dev.Link == model.LinkDahuaP2P && old.dev.CloudSerial != dd.dev.CloudSerial && !d.hasSerial(old.dev.CloudSerial, "") {
			if m, e := d.p2pManager(); e == nil {
				m.Forget(old.dev.CloudSerial)
			}
		}
	}
	return deviceJSONOf(dd.dev, reachable)
}

func deviceJSONOf(dev model.Device, reachable bool) (string, error) {
	if reachable {
		b, err := json.Marshal(dev)
		return string(b), err
	}
	b, err := json.Marshal(struct {
		model.Device
		Reachable bool `json:"reachable"`
	}{dev, false})
	return string(b), err
}

// hasSerial: another device (not id) uses this P2P serial.
func (d *Direct) hasSerial(serial, id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, o := range d.devices {
		if k != id && o.dev.Link == model.LinkDahuaP2P && strings.EqualFold(o.dev.CloudSerial, serial) {
			return true
		}
	}
	return false
}

type p2pChecker interface {
	Check(serial string, c model.Credentials) error
	Recheck(serial string, c model.Credentials) error
}

// checkP2P opens a tunnel to the device. The app adds its devices again at
// each start: those are asked in the order they worked with.
func checkP2P(m p2pChecker, dd *directDevice) error {
	check := m.Check
	if dd.known {
		check = m.Recheck
	}
	err := check(dd.dev.CloudSerial, dd.creds)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, drivers.ErrAuth):
		return ErrDeviceAuth
	case errors.Is(err, drivers.ErrLocked):
		return ErrDeviceLocked
	case errors.Is(err, link.ErrNotFound):
		return ErrP2PNotFound
	case errors.Is(err, link.ErrRefused):
		return ErrP2PRefused
	case errors.Is(err, link.ErrLogin):
		return ErrP2PLogin
	case errors.Is(err, link.ErrSignIn):
		return ErrP2PSignIn
	}
	return ErrP2PNoPath
}

// probe reaches the device, identifies it and lists its channels, the way
// the desktop's devices.add does.
func (d *Direct) probe(dd *directDevice) error {
	timeout := probeTimeout
	if dd.dev.Link == model.LinkDahuaP2P {
		timeout = probeTimeoutP2P
		m, err := d.p2pManager()
		if err != nil {
			return err
		}
		if err := checkP2P(m, dd); err != nil {
			return err
		}
	}
	t, err := d.target(dd)
	if err != nil {
		return directErr(err)
	}
	candidates := []model.Vendor{dd.dev.Info.Vendor}
	if v := dd.dev.Info.Vendor; v == "" {
		candidates = autoOrder
	} else if dd.dev.Link == model.LinkDirect && (v == model.VendorHikvision || v == model.VendorDahua) {
		// Many firmwares disable their own HTTP API but keep ONVIF on.
		candidates = append(candidates, model.VendorONVIF)
	}
	var info *model.DeviceInfo
	var drv drivers.Driver
	var best error
	for _, v := range candidates {
		dr, ok := drivers.Get(v)
		if !ok {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		i, err := dr.Probe(ctx, t)
		cancel()
		if err == nil {
			info, drv = i, dr
			break
		}
		if best == nil || errRank(err) > errRank(best) {
			best = err
		}
		if errors.Is(err, drivers.ErrAuth) || errors.Is(err, drivers.ErrLocked) {
			break
		}
	}
	if info == nil {
		if best == nil {
			return ErrUnsupported
		}
		return directErr(best)
	}
	info.Vendor = drv.Vendor()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	channels, err := drv.Channels(ctx, t)
	cancel()
	if errors.Is(err, drivers.ErrUnsupported) {
		channels, err = defaultChannels(info.ChannelCount), nil
	}
	if err != nil {
		return directErr(err)
	}
	dd.dev.Info, dd.dev.Channels, dd.drv = *info, channels, drv
	return nil
}

// probePatience is how long a device the app already knows may take to say
// what it is before its saved details are used, if its video port answers.
const probePatience = 2500 * time.Millisecond

var errSlow = errors.New("vnvr: the device answers slowly")

// probeOrCached is probe, but gives up with errSlow on a known device that
// answers slowly (a camera on a weak Wi-Fi): its video need not wait.
func (d *Direct) probeOrCached(dd *directDevice, cached *model.Device) error {
	if cached == nil || cached.Info.Vendor == "" || len(cached.Channels) == 0 || dd.dev.Link != model.LinkDirect {
		return d.probe(dd)
	}
	trial := *dd // the probe may still be running when this returns
	done := make(chan error, 1)
	go func() { done <- d.probe(&trial) }()
	wait := time.NewTimer(probePatience)
	defer wait.Stop()
	select {
	case err := <-done:
		*dd = trial
		return err
	case <-wait.C:
	}
	if d.videoAnswers(dd) {
		return errSlow
	}
	err := <-done
	*dd = trial
	return err
}

// videoAnswers: the device's RTSP port takes a connection.
func (d *Direct) videoAnswers(dd *directDevice) bool {
	t, err := d.target(dd)
	if err != nil || t.Host == "" {
		return false
	}
	port := t.RTSPPort
	if port == 0 {
		port = 554
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(t.Host, strconv.Itoa(port)), probeTimeout)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func defaultChannels(n int) []model.Channel {
	n = max(n, 1)
	out := make([]model.Channel, n)
	for i := range out {
		out[i] = model.Channel{Index: i + 1, Name: fmt.Sprintf("Channel %d", i+1), Online: true}
	}
	return out
}

func withCaps(dd *directDevice) {
	dd.dev.Capabilities = []string{}
	if _, ok := dd.drv.(drivers.Playback); ok {
		// rtspscale plays every driver's RTSP playback faster.
		dd.dev.Capabilities = append(dd.dev.Capabilities, model.CapPlayback, model.CapSpeed)
	}
	if _, ok := dd.drv.(drivers.PTZ); ok {
		dd.dev.Capabilities = append(dd.dev.Capabilities, model.CapPTZ)
	}
}

// Remove forgets a device and closes its tracks. Unknown ids are ignored.
func (d *Direct) Remove(id string) {
	d.mu.Lock()
	dd := d.devices[id]
	delete(d.devices, id)
	d.mu.Unlock()
	if dd == nil {
		return
	}
	d.closeDeviceTracks(id)
	d.snapMu.Delete(id)
	d.ev.forget(id)
	if dd.dev.Link == model.LinkDahuaP2P && !d.hasSerial(dd.dev.CloudSerial, "") {
		if m, err := d.p2pManager(); err == nil {
			m.Forget(dd.dev.CloudSerial)
		}
	}
}

// List is {"devices":[...]} like a Hub's devices.list.
func (d *Direct) List() string {
	d.mu.Lock()
	list := make([]model.Device, 0, len(d.devices))
	for _, dd := range d.devices {
		list = append(list, dd.dev)
	}
	d.mu.Unlock()
	b, _ := json.Marshal(rpc.DevicesListResult{Devices: list})
	return string(b)
}

func (d *Direct) device(id string) (*directDevice, error) {
	if id == "" {
		return nil, invalidf("parameters")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	dd := d.devices[id]
	if dd == nil {
		return nil, ErrDeviceNotFound
	}
	return dd, nil
}

func findChannel(dev *model.Device, ch int) (*model.Channel, error) {
	if ch < 1 {
		return nil, invalidf("parameters")
	}
	for i := range dev.Channels {
		if dev.Channels[i].Index == ch {
			return &dev.Channels[i], nil
		}
	}
	if len(dev.Channels) == 0 && ch <= max(dev.Info.ChannelCount, 1) {
		return nil, nil
	}
	return nil, ErrChannelNotFound
}

// Call runs a device method with params and result as JSON, with the Hub
// protocol's shapes: devices.list, recordings.search, ptz.move, ptz.stop,
// ptz.preset.goto, snapshot.get, events.list (what was heard since the app
// started; directevents.go).
func (d *Direct) Call(method, paramsJSON string) (string, error) {
	raw := json.RawMessage(paramsJSON)
	var res any
	var err error
	switch method {
	case "devices.list":
		return d.List(), nil
	case rpc.MethodRecordingsFind:
		res, err = d.recordingsSearch(raw)
	case rpc.MethodTalkOpen:
		res, err = d.talkOpen(raw)
	case methodTalkWhere:
		res, err = d.talkWhere(raw)
	case rpc.MethodTalkData:
		res, err = d.talkData(raw)
	case rpc.MethodTalkClose:
		res, err = d.talkClose(raw)
	case rpc.MethodPTZMove:
		res, err = d.ptzMove(raw)
	case rpc.MethodPTZStop:
		res, err = d.ptzStop(raw)
	case rpc.MethodPTZPresetGoto:
		res, err = d.ptzPresetGoto(raw)
	case rpc.MethodSnapshotGet:
		res, err = d.snapshotGet(raw)
	case rpc.MethodEventsList:
		res, err = d.eventsList(raw)
	case methodCheck:
		res, err = d.fieldCheck(raw)
	case methodDiagnose:
		res, err = d.fieldDiagnose(raw)
	case methodAudit:
		res, err = d.fieldAudit(raw)
	default:
		return "", fmt.Errorf("%w method: %s", ErrInvalid, method)
	}
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(res)
	return string(b), err
}

func decode(raw json.RawMessage, v any) error {
	if err := rpc.DecodeParams(raw, v); err != nil {
		return invalidf("parameters")
	}
	return nil
}

func (d *Direct) recordingsSearch(raw json.RawMessage) (any, error) {
	var p rpc.RecordingsSearchParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	if p.From.IsZero() || !p.To.After(p.From) || p.To.Sub(p.From) > maxSearchSpan {
		return nil, invalidf("parameters")
	}
	_, pb, t, err := d.playbackDriver(p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	recs, err := pb.Recordings(ctx, t, p.Channel, p.From, p.To)
	if err != nil {
		return nil, directErr(err)
	}
	if recs == nil {
		recs = []model.Recording{}
	}
	return rpc.RecordingsSearchResult{Recordings: recs}, nil
}

func (d *Direct) playbackDriver(id string, channel int) (*directDevice, drivers.Playback, drivers.Target, error) {
	dd, err := d.device(id)
	if err != nil {
		return nil, nil, drivers.Target{}, err
	}
	if _, err := findChannel(&dd.dev, channel); err != nil {
		return nil, nil, drivers.Target{}, err
	}
	pb, ok := dd.drv.(drivers.Playback)
	if !ok {
		return nil, nil, drivers.Target{}, ErrUnsupported
	}
	t, err := d.target(dd)
	if err != nil {
		return nil, nil, drivers.Target{}, directErr(err)
	}
	return dd, pb, t, nil
}

func (d *Direct) snapshotGet(raw json.RawMessage) (any, error) {
	var p rpc.SnapshotParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	dd, err := d.device(p.DeviceID)
	if err != nil {
		return nil, err
	}
	if _, err := findChannel(&dd.dev, p.Channel); err != nil {
		return nil, err
	}
	t, err := d.target(dd)
	if err != nil {
		return nil, directErr(err)
	}
	// Many recorders serve one snapshot at a time.
	m, _ := d.snapMu.LoadOrStore(dd.dev.ID, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	img, err := dd.drv.Snapshot(ctx, t, p.Channel)
	if errors.Is(err, drivers.ErrUnreachable) && ctx.Err() == nil {
		img, err = dd.drv.Snapshot(ctx, t, p.Channel) // a busy recorder may drop one
	}
	if err != nil {
		return nil, directErr(err)
	}
	mime := "image/jpeg"
	if len(img) > 4 && string(img[1:4]) == "PNG" {
		mime = "image/png"
	}
	return rpc.SnapshotResult{Mime: mime, Data: img}, nil
}

// ---- PTZ (same dead-man as the desktop core: a head stops by itself when
// no new move or stop arrives within 500 ms) ----

type ptzKey struct {
	device  string
	channel int
}

type ptzState struct {
	mu     sync.Mutex
	moving bool
	last   drivers.Move
	timer  *time.Timer
	gen    int
}

func (d *Direct) ptzDriver(id string, channel int) (drivers.PTZ, drivers.Target, *ptzState, error) {
	dd, err := d.device(id)
	if err != nil {
		return nil, drivers.Target{}, nil, err
	}
	if _, err := findChannel(&dd.dev, channel); err != nil {
		return nil, drivers.Target{}, nil, err
	}
	p, ok := dd.drv.(drivers.PTZ)
	if !ok {
		return nil, drivers.Target{}, nil, ErrUnsupported
	}
	t, err := d.target(dd)
	if err != nil {
		return nil, drivers.Target{}, nil, directErr(err)
	}
	v, _ := d.ptz.LoadOrStore(ptzKey{id, channel}, &ptzState{})
	return p, t, v.(*ptzState), nil
}

func validSpeed(f float64) bool { return !math.IsNaN(f) && f >= -1 && f <= 1 }

func (d *Direct) ptzMove(raw json.RawMessage) (any, error) {
	var p rpc.PTZParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	if !validSpeed(p.Pan) || !validSpeed(p.Tilt) || !validSpeed(p.Zoom) {
		return nil, invalidf("parameters")
	}
	drv, t, st, err := d.ptzDriver(p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	m := drivers.Move{Pan: p.Pan, Tilt: p.Tilt, Zoom: p.Zoom}
	st.mu.Lock()
	defer st.mu.Unlock()
	if m.IsZero() {
		return struct{}{}, ptzStopLocked(st, drv, t, p.Channel)
	}
	if !st.moving || st.last != m {
		ctx, cancel := context.WithTimeout(context.Background(), ptzCallTimeout)
		err := drv.PTZMove(ctx, t, p.Channel, m)
		cancel()
		if err != nil {
			return nil, directErr(err)
		}
		st.moving, st.last = true, m
	}
	st.gen++
	gen := st.gen
	if st.timer != nil {
		st.timer.Stop()
	}
	ch := p.Channel
	st.timer = time.AfterFunc(ptzDeadman, func() {
		st.mu.Lock()
		defer st.mu.Unlock()
		if st.gen == gen && st.moving {
			_ = ptzStopLocked(st, drv, t, ch)
		}
	})
	return struct{}{}, nil
}

func ptzStopLocked(st *ptzState, drv drivers.PTZ, t drivers.Target, channel int) error {
	st.gen++
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	last := st.last
	st.moving, st.last = false, drivers.Move{}
	ctx, cancel := context.WithTimeout(context.Background(), ptzCallTimeout)
	defer cancel()
	return directErr(drv.PTZStop(ctx, t, channel, last))
}

func (d *Direct) ptzStop(raw json.RawMessage) (any, error) {
	var p rpc.PTZChannelParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	drv, t, st, err := d.ptzDriver(p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if err := ptzStopLocked(st, drv, t, p.Channel); err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func (d *Direct) ptzPresetGoto(raw json.RawMessage) (any, error) {
	var p rpc.PTZPresetParams
	if err := decode(raw, &p); err != nil {
		return nil, err
	}
	if p.Preset < 1 || p.Preset > 255 {
		return nil, invalidf("parameters")
	}
	drv, t, _, err := d.ptzDriver(p.DeviceID, p.Channel)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), ptzCallTimeout)
	defer cancel()
	if err := drv.PTZGotoPreset(ctx, t, p.Channel, p.Preset); err != nil {
		return nil, directErr(err)
	}
	return struct{}{}, nil
}

// Close ends every track and P2P tunnel and forgets every device.
func (d *Direct) Close() {
	d.endTalk("", "")
	d.mu.Lock()
	d.closed = true
	tr := d.tracks
	d.tracks = map[string]*directTrack{}
	d.devices = map[string]*directDevice{}
	p2p, speed := d.p2p, d.speed
	d.p2p, d.speed = nil, nil
	if d.stopNet != nil {
		close(d.stopNet)
		d.stopNet = nil
	}
	d.mu.Unlock()
	for _, t := range tr {
		t.cancel()
	}
	d.ev.stopAll()
	if speed != nil {
		speed.Close()
	}
	if p2p != nil {
		p2p.Close()
	}
}
