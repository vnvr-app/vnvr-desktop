// Package app implements every method of the local RPC (docs/reference/local-rpc.md)
// on top of the interfaces only: a driver registry, a discovery scan function,
// stream.Manager, stream.Gateway, vault.Vault and store.Store. The real
// packages and the fakes plug in the same way (see cmd/vnvr-core).
package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/lab"
	"log/slog"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/ask"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/gate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/registry"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/stats"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/violations"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/offsite"
	"github.com/vnvr-app/vnvr-desktop/core/internal/outage"
	"github.com/vnvr-app/vnvr-desktop/core/internal/phonecam"
	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
	"github.com/vnvr-app/vnvr-desktop/core/internal/pybox"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rtspscale"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
	"github.com/vnvr-app/vnvr-desktop/core/internal/webcam"
)

// ScanFunc runs a discovery scan for at most timeout. discovery.Scan is
// adapted to this type at the wiring point, so app does not depend on the
// options type of the discovery package.
type ScanFunc func(ctx context.Context, timeout time.Duration) ([]model.Found, error)

// Registry finds drivers by vendor.
type Registry interface {
	Get(v model.Vendor) (drivers.Driver, bool)
	Vendors() []model.Vendor
}

type globalRegistry struct{}

func (globalRegistry) Get(v model.Vendor) (drivers.Driver, bool) { return drivers.Get(v) }
func (globalRegistry) Vendors() []model.Vendor                   { return drivers.Vendors() }

// GlobalRegistry is the registry drivers register into from their init.
func GlobalRegistry() Registry { return globalRegistry{} }

// SpeedProxy puts a recorder's RTSP playback URL behind a local URL that
// plays it at a given speed (see package rtspscale).
type SpeedProxy interface {
	Register(name, upstream string, opt rtspscale.Options) (string, error)
	Drop(name string)
	// Look tells whether a stream is encrypted and whether key opens it.
	Look(ctx context.Context, upstream, key string) (rtspscale.Seal, error)
}

// Deps are the parts App is built from. All but Logger are required.
type Deps struct {
	// SiteDir holds the installer's site book (site.*); empty disables it.
	SiteDir string
	// CallDir keeps the certificate for calls that start a scenario, and for agents.
	CallDir string
	// Python runs the Python blocks of scenarios; nil: not available.
	Python  *pybox.Box
	Drivers Registry
	Scan    ScanFunc
	// Activate gives a factory-new device its password (Tools page); nil
	// uses devtools.Activate.
	Activate ActivateFunc
	// ScanHosts finds every device on the LAN for the Tools page.
	ScanHosts HostScanFunc
	// SpeedTester runs the Tools speed test; nil: Cloudflare (speedtest.Tester).
	SpeedTester SpeedTester
	Streams     stream.Manager
	Gateway     stream.Gateway
	Vault       vault.Vault
	Store       store.Store
	Logger      *slog.Logger
	// Version is the core's version, for the camera report.
	Version string
	// SetDebug switches the debug log level (diag.debug.set). Optional.
	SetDebug func(on bool)
	// Speed serves playback faster than real time (rtspscale.Proxy). Nil
	// means playback.open accepts only speed 1.
	Speed SpeedProxy
	// Links are the vendor P2P/cloud services devices can be reached
	// through (link/dahuap2p, …). Nil or empty: devices.add accepts only
	// host and port, and devices with a link are unreachable.
	Links *link.Registry
	// Webcams are the cameras of this computer; nil where unsupported.
	Webcams Webcams
	// Phones are the paired phones used as cameras; nil: not available.
	Phones *phonecam.Phones

	// IdleTimeout is how long a stream nobody watches stays in go2rtc (30 s).
	IdleTimeout time.Duration
	// TicketTTL is the life of a playback ticket before first use (60 s).
	TicketTTL time.Duration
	// ProbeTimeout bounds one driver call while adding a device (8 s).
	ProbeTimeout time.Duration
	// FollowEvery and FollowTimeout pace following a device to a new
	// address (3 s and 3 min when zero). LocalNets overrides this
	// computer's networks for the address check (tests).
	FollowEvery   time.Duration
	FollowTimeout time.Duration
	LocalNets     func() []netip.Prefix
	// EventBackoff is the first wait before an event subscription
	// reconnects (1 s); it doubles up to a minute.
	EventBackoff time.Duration
	// EventDir keeps one picture per event (<id>.jpg). Empty: no pictures.
	EventDir string
	// Pictures says where else pictures are kept, and where new ones go
	// (nil: only in EventDir and the like).
	Pictures *picdir.Folders
	// MediaDir is where clips and pictures are saved; empty means the
	// user's Movies/Videos and Pictures folders, each with a VNVR folder.
	MediaDir string
	// TelegramAPI is the Telegram Bot API base URL (notify.DefaultBotAPI
	// when empty); tests point it at an httptest server.
	TelegramAPI string
	// ZaloChat carries what Zalo Chat sends; nil means the network. Tests pass a stand-in.
	ZaloChat http.RoundTripper
	// Now is the clock of receiving a handover; nil means time.Now.
	Now func() time.Time
	// HandoverAddrs replaces this computer's local addresses to wait for a
	// handover package on (tests).
	HandoverAddrs func() []netip.Addr
	// Audit records actions the audit log keeps (devices.update, time
	// sync, installer mode). Optional.
	Audit AuditFunc
	// AlertPictureWait is how long an alert waits for the event's picture
	// (8 s; negative: never wait).
	AlertPictureWait time.Duration
	// SecurityEvery is how often every device's security is checked (24 h;
	// negative: never in the background). SecurityDelay is the wait after
	// Start before the first check (2 min).
	SecurityEvery time.Duration
	SecurityDelay time.Duration
	// SecurityAuditWait is how long security.audit waits before answering
	// with what is done (25 s; the rest follows as security.changed).
	SecurityAuditWait time.Duration
	// Knock replaces opening a device's ports to see whether it answers
	// (tests, --fake).
	Knock func(ctx context.Context, d *model.Device, t drivers.Target) bool
	// SecurityProbes replaces the port and ONVIF checks in tests.
	SecurityProbes SecurityProbes
}

// App holds the handlers' state.
type App struct {
	phones    phoneFeeds
	visitSent visitAlertState
	presence  appPresence
	// localClients counts apps connected on this computer; nil in tests.
	localClients func() int

	d   Deps
	log *slog.Logger
	srv *rpc.Server

	locks videoLocks // what is known of devices' stream encryption
	addMu sync.Mutex // serialises devices.add so duplicates are caught
	recv  receiver   // receiving an installer's handover
	site  siteBook

	// snapMu holds one lock per device: many recorders serve one snapshot
	// at a time and drop the connection of a second concurrent request.
	snapMu sync.Map // device id -> *sync.Mutex
	// ffmpeg takes a still from the video when a camera gives no snapshot.
	ffmpeg          string
	transcoder      *stream.Transcoder
	ptz             sync.Map // ptzKey -> *ptzState
	talk            talks
	aiAssets        AIAssets
	aiReg           *registry.Registry
	cloudAI         *ask.Runner
	adds            addState
	aiNotifyMu      sync.Mutex
	aiNotifyPending bool
	rec             Recorder                           // recording on this computer; nil when off
	scanner         Scanner                            // AI search of recordings; nil when off
	lab             *lab.Manager                       // AI video lab; nil when off
	stats           atomic.Pointer[stats.Store]        // AI objects and counts; nil when off
	violations      atomic.Pointer[violations.Store]   // AI rule findings; nil when off
	plates          atomic.Pointer[plate.Store]        // licence plates; nil when off
	gates           atomic.Pointer[gate.Store]         // vehicle log of gates; nil when off
	people          atomic.Pointer[peopleHost]         // enrolled people; nil when off
	flows           atomic.Pointer[flowHost]           // scenarios; nil until StartFlows
	mcp             atomic.Pointer[mcpHost]            // agents; nil until StartMCP
	raise           atomic.Pointer[func(store.Notice)] // notification centre
	outages         atomic.Pointer[outage.Monitor]     // what is lost; nil until StartOutages
	backup          atomic.Pointer[BackupHost]         // scheduled backups; nil when off
	offsite         atomic.Pointer[offsite.Service]    // recordings sent to the user's storage; nil when off
	storage         storageState                       // what pictures and recordings take
	recBg           Background
	recAwake        func() bool
	// repeats joins what a device reports again and again.
	repeats repeats
	// evSnapAt rate-limits event pictures: channel key -> time of last picture.
	evSnapAt sync.Map

	clipMu sync.Mutex
	clips  map[string]*clip
	boxes  boxCopies  // copies of clips with the AI's boxes
	scenes seenScenes // where the last objects were seen

	// streamMu serialises Ensure/Remove so idle removal never races a new open.
	streamMu sync.Mutex
	streams  map[string]*streamRef
	tracks   map[string]*track
	sessions map[uint64]bool // sessions with an OnClose hook installed
	closed   bool

	evSet    sync.Mutex   // one devices.events.set at a time
	evOff    sync.RWMutex // held to write EventsOff; read-held to add a picture to an event
	evMu     sync.Mutex
	evSubs   map[string]*eventSub // device id -> event subscription
	evPrune  *eventSub
	evClosed bool

	ai   AIControl // VNVR's own detection; nil when this core has none
	live liveWatches
	// scanMsgs: Playback scans that send a message when they end.
	scanMsgs scanNotify

	alerts *notify.Notifier // Telegram alerts

	sec  securityState  // security health check
	inst installerState // installer mode: shared login, bulk add

	// Device configuration: devices followed to a new address or through
	// a restart (devices_config.go).
	fol     followers
	folCtx  context.Context
	folStop context.CancelFunc
	folWG   sync.WaitGroup
	orderMu sync.Mutex // devices.order is read, changed and written back

	tools toolLogins // Tools page logins to devices not added (tools.go)
	speed speedRun   // the Tools page's internet speed test (tools_speed.go)
	diag  diagState  // camera report and debug mode (diagnostics.go)
}

type streamRef struct {
	refs  int
	timer *time.Timer
	gen   int
}

type track struct {
	id       string
	stream   string
	device   string
	channel  int
	session  *rpc.Session
	playback bool
	open     stream.MSEOpener // plays this computer's files; nil: a go2rtc stream
}

// TrackInfo describes an open track (remote access serves its media).
type TrackInfo struct {
	ID       string
	Stream   string // go2rtc stream name
	DeviceID string
	Channel  int
	Session  uint64 // rpc session that opened it
	Playback bool
	// Open gives the media of a track that is not a go2rtc stream.
	Open stream.MSEOpener
}

// Track returns an open track.
func (a *App) Track(id string) (TrackInfo, bool) {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	tr := a.tracks[id]
	if tr == nil {
		return TrackInfo{}, false
	}
	return TrackInfo{ID: tr.id, Stream: tr.stream, DeviceID: tr.device, Channel: tr.channel, Session: tr.session.ID, Playback: tr.playback, Open: tr.open}, true
}

// TracksOf lists the tracks a session has open.
func (a *App) TracksOf(session uint64) []TrackInfo {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	var out []TrackInfo
	for _, tr := range a.tracks {
		if tr.session.ID == session {
			out = append(out, TrackInfo{ID: tr.id, Stream: tr.stream, DeviceID: tr.device, Channel: tr.channel, Session: session, Playback: tr.playback, Open: tr.open})
		}
	}
	return out
}

// CloseTrack ends a track of a session (a remote media channel closed).
func (a *App) CloseTrack(id string, session uint64) {
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	if tr := a.tracks[id]; tr != nil && tr.session.ID == session {
		a.closeTrackLocked(tr)
	}
}

// SetLocalClients tells the App how to see whether an app is open.
func (a *App) SetLocalClients(f func() int) { a.localClients = f }

// New returns an App. Call Register to attach it to a server.
func New(d Deps) *App {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	if d.IdleTimeout <= 0 {
		d.IdleTimeout = 30 * time.Second
	}
	if d.TicketTTL <= 0 {
		d.TicketTTL = 60 * time.Second
	}
	if d.ProbeTimeout <= 0 {
		d.ProbeTimeout = 8 * time.Second
	}
	a := &App{
		d:        d,
		log:      d.Logger,
		streams:  map[string]*streamRef{},
		tracks:   map[string]*track{},
		clips:    map[string]*clip{},
		sessions: map[uint64]bool{},
		evSubs:   map[string]*eventSub{},
	}
	a.folCtx, a.folStop = context.WithCancel(context.Background())
	a.alerts = notify.New(notify.Options{
		Settings:    d.Store,
		Vault:       d.Vault,
		Devices:     d.Store,
		Picture:     a.eventPicture,
		BaseURL:     d.TelegramAPI,
		Logger:      d.Logger,
		PictureWait: d.AlertPictureWait,
		OverAfter:   func(k model.EventKind) time.Duration { return repeatsOf(k).gap + 5*time.Second },
		Live:        a.liveWants,
		ZaloChat:    d.ZaloChat,
		Changed:     a.identityChanged,
	})
	return a
}

// Register installs every method handler on s and keeps s for notifications.
func (a *App) Register(s *rpc.Server) {
	a.srv = s
	s.Handle(rpc.MethodDevicesList, a.devicesList)
	s.Handle(rpc.MethodDevicesAdd, a.devicesAdd)
	s.Handle(rpc.MethodWebcamsList, a.webcamsList)
	s.Handle(rpc.MethodPhonecamOpen, a.phonecamOpen)
	s.Handle(rpc.MethodPhonecamData, a.phonecamData)
	s.Handle(rpc.MethodPhonecamClose, a.phonecamClose)
	s.Handle(rpc.MethodDevicesRemove, a.devicesRemove)
	s.Handle(rpc.MethodDevicesRefresh, a.devicesRefresh)
	s.Handle(rpc.MethodDevicesChannelsSet, a.devicesChannelsSet)
	s.Handle(rpc.MethodDevicesEventsGet, a.devicesEventsGet)
	s.Handle(rpc.MethodDevicesEventsSet, a.devicesEventsSet)
	s.Handle(rpc.MethodDevicesExportQR, a.devicesExportQR)
	s.Handle(rpc.MethodDevicesOrderSet, a.devicesOrderSet)
	s.Handle(rpc.MethodDiscoveryScan, a.discoveryScan)
	s.Handle(rpc.MethodLiveOpen, a.liveOpen)
	s.Handle(rpc.MethodLiveClose, a.liveClose)
	s.Handle(rpc.MethodSnapshotGet, a.snapshotGet)
	s.Handle(rpc.MethodPTZMove, a.ptzMove)
	s.Handle(rpc.MethodPTZStop, a.ptzStop)
	s.Handle(rpc.MethodPTZPresetGoto, a.ptzPresetGoto)
	s.Handle(rpc.MethodTalkOpen, a.talkOpen)
	s.Handle(rpc.MethodTalkData, a.talkData)
	s.Handle(rpc.MethodTalkClose, a.talkClose)
	s.Handle(rpc.MethodRecordingsFind, a.recordingsSearch)
	s.Handle(rpc.MethodPlaybackOpen, a.playbackOpen)
	s.Handle(rpc.MethodClipStart, a.clipStart)
	s.Handle(rpc.MethodClipBoxesCancel, a.clipBoxesCancel)
	s.Handle(rpc.MethodClipStop, a.clipStop)
	s.Handle(rpc.MethodImageSave, a.imageSave)
	s.Handle(rpc.MethodSettingsGet, a.settingsGet)
	s.Handle(rpc.MethodSettingsSet, a.settingsSet)
	s.Handle(rpc.MethodEventsList, a.eventsList)
	s.Handle(rpc.MethodEventsSnapshot, a.eventsSnapshot)
	a.registerAI(s)
	a.registerFlows(s)
	a.registerMCP(s)
	a.registerScan(s)
	a.registerLab(s)
	a.registerStats(s)
	a.registerRules(s)
	a.registerPlates(s)
	a.registerGates(s)
	a.registerPeople(s)
	a.registerBackup(s)
	a.registerOffsite(s)
	a.registerRecording(s)
	a.registerStorage(s)
	a.registerNotify(s)
	a.registerOutages(s)
	a.registerSecurity(s)
	a.registerEdit(s)
	a.registerGroups(s)
	a.registerConfig(s)
	a.registerTools(s)
	a.registerToolsSpeed(s)
	a.registerInstaller(s)
	a.registerDiag(s)
	a.registerReceive(s)
	a.registerSite(s)
}

// Close stops event subscriptions, closes every track and removes every
// stream now.
func (a *App) Close() {
	a.closeReceive()
	a.boxes.close()
	a.endTalks("")
	a.folStop()
	a.folWG.Wait()
	a.closeEvents()
	a.stopSecurity()
	a.alerts.Close()
	a.streamMu.Lock()
	defer a.streamMu.Unlock()
	a.closed = true
	for id := range a.tracks {
		a.d.Gateway.Close(id)
	}
	a.tracks = map[string]*track{}
	for name, ref := range a.streams {
		if ref.timer != nil {
			ref.timer.Stop()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = a.removeStream(ctx, name)
		cancel()
	}
	a.streams = map[string]*streamRef{}
}

func (a *App) notify(method string, params any) {
	if a.srv != nil {
		a.srv.Notify(method, params)
	}
}

// ---- errors ----

var (
	errDeviceNotFound  = rpc.NewError(rpc.CodeNotFound, "Device not found")
	errChannelNotFound = rpc.NewError(rpc.CodeNotFound, "Channel not found")
	errTrackNotFound   = rpc.NewError(rpc.CodeNotFound, "Track not found")
	errCredsNotFound   = rpc.NewError(rpc.CodeNotFound, "Device credentials not found")
	errDeviceAuth      = rpc.NewError(rpc.CodeDeviceAuth, "Wrong username or password")
	errDeviceLocked    = rpc.NewError(rpc.CodeDeviceLocked, "Device account locked after failed logins")
	errUnreachable     = rpc.NewError(rpc.CodeUnreachable, "Device not reachable")
	errTalkBusy        = rpc.NewError(rpc.CodeUnsupported, "Someone is already talking to this device")
	errTalkFailed      = rpc.NewError(rpc.CodeUnsupported, "Could not open talk. Check the connection to the camera and try again.")
	errTalkClosed      = rpc.NewError(rpc.CodeNotFound, "Talk has ended")
	errUnsupported     = rpc.NewError(rpc.CodeUnsupported, "Not supported by this device")
	errRefused         = rpc.NewError(rpc.CodeUnsupported, "The recorder refused the request for recordings. Check that this account may play back recordings, then try again.")
	errVideoKeyNeeded  = rpc.NewError(rpc.CodeVideoKey, "This device encrypts its video. Enter the stream encryption password.")
	errVideoKeyWrong   = rpc.NewError(rpc.CodeVideoKey, "The stream encryption password is wrong.")
	errVideoForeign    = rpc.NewError(rpc.CodeUnsupported, "This device encrypts its video in a way VNVR cannot open. Turn that encryption off in the device's settings.")
	errRTSPDigest      = rpc.NewError(rpc.CodeUnsupported, "The camera only accepts SHA-256 sign-in for video, which VNVR cannot play yet. In the camera's settings, set RTSP authentication to MD5 (digest), then try again.")
	errDuplicate       = rpc.NewError(rpc.CodeInvalid, "Device already added")
	errCloudNotFound   = rpc.NewError(rpc.CodeUnreachable, "The vendor cloud does not know this serial number, or the device is offline. Check the serial number and that P2P is on in the device.")
	errCloudLogin      = rpc.NewError(rpc.CodeUnreachable, "The camera did not answer. It checks the password before it connects: check the user name and password (the safety code on the label, unless you changed it), and that the camera is online.")
	errCloudSignIn     = rpc.NewError(rpc.CodeUnreachable, "The device is not taking sign-ins through P2P at the moment. This does not mean that the password is wrong. Wait a minute, then try again.")
	errCloudNoPath     = rpc.NewError(rpc.CodeUnreachable, "Could not connect to the device through P2P. Try again, or from another network.")
)

func invalid(msg string) *rpc.Error { return rpc.NewError(rpc.CodeInvalid, msg) }

// mapErr turns package errors into RPC errors. Unknown errors pass through and
// the server logs them (redacted) as "Internal error".
func mapErr(err error) error {
	var re *rpc.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &re):
		return re
	case errors.Is(err, drivers.ErrAuth):
		return errDeviceAuth
	case errors.Is(err, drivers.ErrLocked):
		return errDeviceLocked
	case errors.Is(err, drivers.ErrRTSPDigest):
		return errRTSPDigest
	case errors.Is(err, drivers.ErrUnreachable), errors.Is(err, context.DeadlineExceeded):
		return errUnreachable
	case errors.Is(err, drivers.ErrUnsupported):
		return errUnsupported
	case errors.Is(err, phonecam.ErrAway):
		return errPhoneAway
	case errors.Is(err, webcam.ErrMissing):
		return errWebcamMissing
	case errors.Is(err, webcam.ErrDenied):
		return errWebcamDenied
	case errors.Is(err, webcam.ErrBusy):
		return errWebcamBusy
	case errors.Is(err, webcam.ErrFailed):
		return errWebcamFailed
	case errors.Is(err, drivers.ErrNoChannel):
		return errChannelNotFound
	case errors.Is(err, store.ErrNotFound):
		return errDeviceNotFound
	case errors.Is(err, vault.ErrNotFound):
		return errCredsNotFound
	}
	return err
}

// ---- device ids and credentials ----

// idAlphabet avoids look-alike characters; ids appear in stream names d<id>c<ch><m|s>.
const idAlphabet = "abcdefghijkmnpqrstuvwxyz23456789"

func newID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return string(b), nil
}

func vaultKey(id string) string { return "device/" + id }

// secret is what the vault holds for a device. The username sits with the
// password because the store has no column for either.
type secret struct {
	Username string `json:"u"`
	Password string `json:"p"`
	VideoKey string `json:"k,omitempty"`
}

func (a *App) creds(id string) (model.Credentials, error) {
	b, err := a.d.Vault.Get(vaultKey(id))
	if err != nil {
		return model.Credentials{}, err
	}
	var s secret
	if err := json.Unmarshal(b, &s); err != nil {
		return model.Credentials{}, fmt.Errorf("vault entry for device %s is corrupt", id)
	}
	return model.Credentials{Username: s.Username, Password: s.Password, VideoKey: s.VideoKey}, nil
}

func (a *App) putCreds(id string, c model.Credentials) error {
	b, err := json.Marshal(secret{Username: c.Username, Password: c.Password, VideoKey: c.VideoKey})
	if err != nil {
		return err
	}
	return a.d.Vault.Put(vaultKey(id), b)
}

// target is how a driver reaches d: by host and port, or through the
// device's link provider. If the provider is missing or fails, the target has
// no host and every driver call fails as unreachable.
func (a *App) target(d *model.Device, c model.Credentials) drivers.Target {
	if d.Link == model.LinkDirect {
		return drivers.Target{Host: d.Host, Port: d.Port, Creds: c, RTSPURL: d.RTSPURL, Attached: attachedID(d)}
	}
	p, ok := a.d.Links.Get(d.Link)
	if !ok {
		return drivers.Target{Creds: c}
	}
	t, err := p.Target(d.CloudSerial, c)
	if err != nil {
		a.log.Warn("link: no target", "id", d.ID, "link", string(d.Link), "err", rpc.Redact(err.Error()))
		return drivers.Target{Creds: c}
	}
	return t
}

// cloudProbeTimeout bounds one driver call to a device reached through a
// vendor cloud: through Dahua's relay one HTTP call opens several realms on
// a slow path (13 s measured for the identify call).
const cloudProbeTimeout = 30 * time.Second

// probeTimeout bounds one driver call to d while adding or refreshing it.
func (a *App) probeTimeout(d *model.Device) time.Duration {
	if d.Link != model.LinkDirect {
		return max(a.d.ProbeTimeout, cloudProbeTimeout)
	}
	return a.d.ProbeTimeout
}

func (a *App) driver(v model.Vendor) (drivers.Driver, error) {
	drv, ok := a.d.Drivers.Get(v)
	if !ok {
		return nil, errUnsupported
	}
	return drv, nil
}

// loadDevice returns a device, its driver and a target with credentials.
func (a *App) loadDevice(ctx context.Context, id string) (*model.Device, drivers.Driver, drivers.Target, error) {
	d, drv, t, err := a.loadDeviceAny(ctx, id)
	if err == nil && a.awaitsPassword(ctx, id, t.Creds) {
		return nil, nil, drivers.Target{}, errAwaitsPassword
	}
	return d, drv, t, err
}

// loadDeviceAny is loadDevice for editing: it also takes a device that still
// waits for its password.
func (a *App) loadDeviceAny(ctx context.Context, id string) (*model.Device, drivers.Driver, drivers.Target, error) {
	if id == "" {
		return nil, nil, drivers.Target{}, invalid("Invalid parameters")
	}
	d, err := a.d.Store.GetDevice(ctx, id)
	if err != nil {
		return nil, nil, drivers.Target{}, mapErr(err)
	}
	drv, err := a.driver(d.Info.Vendor)
	if err != nil {
		return nil, nil, drivers.Target{}, err
	}
	c, err := a.creds(id)
	if err != nil {
		return nil, nil, drivers.Target{}, mapErr(err)
	}
	return d, drv, a.target(d, c), nil
}

// findChannel checks that ch exists on d and returns it (nil if the device
// reports a count but no channel list).
func findChannel(d *model.Device, ch int) (*model.Channel, error) {
	if ch < 1 {
		return nil, invalid("Invalid parameters")
	}
	for i := range d.Channels {
		if d.Channels[i].Index == ch {
			return &d.Channels[i], nil
		}
	}
	if len(d.Channels) == 0 && ch <= max(d.Info.ChannelCount, 1) {
		return nil, nil
	}
	return nil, errChannelNotFound
}
