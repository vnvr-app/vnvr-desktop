// Package hub is remote access (docs/reference/hub-protocol.md): the role of this
// machine, the Hub identity, pairing, paired clients, the relay connection,
// remote sessions and the "connect to another Hub" client. Service ties them
// together and serves the local hub.* RPC methods for the UI.
package hub

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/cfturn"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/identity"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// DefaultCloudRelay is VNVR Cloud's relay. Only official builds set it
// (-ldflags "-X .../internal/hub.DefaultCloudRelay=wss://..."): a build from
// source starts in LAN-only mode and takes the owner's own relay.
var DefaultCloudRelay = ""

// Settings keys (settings.set cannot write hub.*).
const (
	keyRole   = "hub.role"
	keyRelay  = "hub.relay"
	keyName   = "hub.name"
	keyRemote = "hub.remote"
	// keyDiscoverable is "false" when the Hub must not answer LAN discovery.
	keyDiscoverable = "hub.discoverable"
	// keyDirectPort is the direct signaling port, chosen once.
	keyDirectPort = "hub.direct.port"
)

// Store is what the service needs from the database.
type Store interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	store.HubClients
}

// Viewers reports whether somebody is watching video from outside the local
// network now.
func (s *Service) Viewers() bool {
	if s.o.Sessions == nil {
		return false
	}
	for _, x := range s.o.Sessions.List() {
		if x.Path != "lan" && len(x.Tracks) > 0 {
			return true
		}
	}
	return false
}

// Sessions is the Hub side of remote sessions (package peer implements it).
type Sessions interface {
	// Start and Stop the relay connection and session handling. An empty
	// relayURL takes sessions from the Hub's own signaling port only.
	Start(key ed25519.PrivateKey, relayURL, licence string)
	Stop(reason string)
	RelayState() (state, errMsg string)
	List() []rpc.HubSession
	Close(id, reason string) bool
	CloseClient(clientID, reason string)
	// UpdateClient applies a changed role or channel list to open sessions.
	UpdateClient(c store.HubClient)
	Online(clientID string) bool
	// Usage is the relay's last report of plan and TURN usage, and the last
	// limit it applied (docs/reference/relay-licence.md); AskUsage asks for a fresh one.
	Usage() (*proto.RelayUsage, string, time.Time)
	AskUsage()
}

// Announcer makes the Hub findable on the local network (package
// hub/announce). Start may be called again with the same key to refresh
// the announcement.
type Announcer interface {
	Start(key ed25519.PrivateKey, info func() proto.DiscoverInfo)
	Stop()
}

// Direct is the Hub's own signaling port on the local network (package
// hub/direct). Start with the same key again is a no-op.
type Direct interface {
	Start(key ed25519.PrivateKey, port int)
	Stop()
	Port() int
	Addrs() []string
}

// Remote is the client role: this machine connected to another Hub.
type Remote interface {
	Start(ctx context.Context, link RemoteLink)
	Stop()
	Status() *rpc.RemoteHub
}

// RemoteLink is a paired Hub as stored on the client (setting hub.remote).
type RemoteLink struct {
	HubID   string `json:"hubId"`
	HubPub  string `json:"hubPub"`
	HubName string `json:"hubName"`
	Relay   string `json:"relay"`
	// Direct are the Hub's last known direct signaling addresses.
	Direct []string     `json:"direct,omitempty"`
	Role   proto.Role   `json:"role"`
	Chans  []proto.Chan `json:"channels,omitempty"`
	// Handover is set when this computer became the owner in a handover.
	Handover *rpc.RemoteHandover `json:"handover,omitempty"`
}

// Options configures a Service.
type Options struct {
	Vault  vault.Vault
	Store  Store
	Logger *slog.Logger
	// Notify sends a local notification to the UI.
	Notify func(method string, params any)
	// SetRole updates the role hello reports.
	SetRole func(role string)
	// Sessions (Hub side) and Remote (client side); nil disables that role.
	Sessions Sessions
	Remote   Remote
	// Announcer answers LAN discovery while this machine is a Hub. Optional.
	Announcer Announcer
	// Direct accepts sessions on the local network without a relay. Optional.
	Direct Direct
	// PairAddrs overrides the pairing addresses (tests).
	Pairing pairing.Options
	// Audit records an entry in the audit log. Optional.
	Audit func(ctx context.Context, a rpc.Actor, kind, target string, detail map[string]any)
	// InstallerMode reports whether installer mode is on: clients paired
	// meanwhile are the installer's. Optional.
	InstallerMode func() bool
	// OnHandedOver is called once a handover made ownerName the owner
	// (installer mode ends). Optional.
	OnHandedOver func(ownerName string)
	// Account is VNVR Cloud's accounts and free licences; nil in builds that
	// have no VNVR Cloud.
	Account Account
	// LoginPoll is how often a waiting sign-in is checked (tests).
	LoginPoll time.Duration
	// TURN makes credentials with the owner's own Cloudflare key (tests).
	TURN *cfturn.Client
	Now  func() time.Time
}

// Service is remote access on this machine.
type Service struct {
	o   Options
	log *slog.Logger
	ctx context.Context

	mu      sync.Mutex
	role    string
	relay   rpc.RelayConfig
	name    string
	remote  *RemoteLink
	hubKey  ed25519.PrivateKey
	licence string // VNVR Cloud licence key (vault keyLicence)
	free    string // free licence from registration (vault keyFreeLicence)
	email   string // the account signed in (vault keyAccount)
	// login is the sign-in waiting for the browser; stopLogin ends the wait.
	login     *rpc.CloudLogin
	stopLogin context.CancelFunc
	// registering is set while a registration runs; registerAt is when the
	// next one may start.
	registering bool
	registerAt  time.Time
	sentLicence string // the licence Sessions was last started with
	pair        *pairing.Server
	started     bool
	// discoverable is the setting hub.discoverable (default true).
	discoverable bool
	directPort   int // saved port, 0 until chosen
	// turn is the owner's own TURN key (nil: none), turnState how its last
	// use went, turnRetry when it is tried again after a failure.
	turn      *ownTURN
	turnState string
	turnRetry time.Time
}

// New loads the saved configuration; call Start to act on it.
func New(ctx context.Context, o Options) (*Service, error) {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Notify == nil {
		o.Notify = func(string, any) {}
	}
	s := &Service{o: o, log: o.Logger.With("component", "hub"), ctx: ctx, role: rpc.RoleStandalone,
		relay: rpc.RelayConfig{Mode: rpc.RelayCloud, URL: DefaultCloudRelay}, discoverable: true}
	if DefaultCloudRelay == "" {
		s.relay = rpc.RelayConfig{Mode: rpc.RelayLAN}
	}
	if v, err := o.Store.GetSetting(ctx, keyDiscoverable); err == nil && v == "false" {
		s.discoverable = false
	}
	if v, err := o.Store.GetSetting(ctx, keyDirectPort); err == nil {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 1<<16 {
			s.directPort = n
		}
	}
	if v, err := o.Store.GetSetting(ctx, keyRole); err == nil && validRole(v) {
		s.role = v
	}
	if v, err := o.Store.GetSetting(ctx, keyRelay); err == nil {
		var rc rpc.RelayConfig
		if json.Unmarshal([]byte(v), &rc) == nil && checkRelay(&rc) == nil {
			s.relay = rc
		}
	}
	if v, err := o.Store.GetSetting(ctx, keyName); err == nil && v != "" {
		s.name = v
	} else {
		s.name = defaultName()
	}
	if v, err := o.Store.GetSetting(ctx, keyRemote); err == nil && v != "" {
		var rl RemoteLink
		if json.Unmarshal([]byte(v), &rl) == nil && rl.HubID != "" {
			s.remote = &rl
		}
	}
	if s.role == rpc.RoleClient && s.remote == nil {
		s.role = rpc.RoleStandalone
	}
	// A Hub key that already exists is loaded now; a new one is made only
	// when this machine becomes a Hub.
	if k, err := identity.Peek(o.Vault, identity.HubKey); err == nil {
		s.hubKey = k
	}
	if b, err := o.Vault.Get(keyLicence); err == nil {
		s.licence = string(b)
	}
	if b, err := o.Vault.Get(keyFreeLicence); err == nil {
		s.free = string(b)
	}
	if b, err := o.Vault.Get(keyAccount); err == nil {
		s.email = string(b)
	}
	if s.o.TURN == nil {
		s.o.TURN = &cfturn.Client{}
	}
	s.loadOwnTURN()
	return s, nil
}

func validRole(r string) bool {
	return r == rpc.RoleStandalone || r == rpc.RoleHub || r == rpc.RoleClient
}

func defaultName() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "VNVR Hub"
	}
	h = strings.TrimSuffix(h, ".local")
	if len(h) > 48 {
		h = h[:48]
	}
	return h
}

var errRelayURL = rpc.NewError(rpc.CodeInvalid, "Relay address must start with wss://")

// vnvrRelayHost is VNVR Cloud's relay, which is for signed-in VNVR Cloud
// users only: it cannot be entered as one's own relay.
const vnvrRelayHost = "relay.vnvr.app"

var errVNVRRelay = rpc.NewError(rpc.CodeInvalid, "That is VNVR Cloud's relay. Choose VNVR Cloud and sign in")

// isCloudRelay says raw names VNVR Cloud's relay, however it is written.
func isCloudRelay(raw string) bool {
	host := func(v string) string {
		u, err := url.Parse(strings.TrimSpace(v))
		if err != nil {
			return ""
		}
		return strings.TrimRight(strings.ToLower(u.Hostname()), ".")
	}
	h := host(raw)
	return h != "" && (h == vnvrRelayHost || h == host(DefaultCloudRelay))
}

var errNoCloud = rpc.NewError(rpc.CodeInvalid, "This build has no VNVR Cloud. Use your own relay or LAN only")

// checkRelay validates and normalises a relay choice.
func checkRelay(rc *rpc.RelayConfig) error {
	switch rc.Mode {
	case rpc.RelayCloud:
		if DefaultCloudRelay == "" {
			return errNoCloud
		}
		rc.URL = DefaultCloudRelay
		return nil
	case rpc.RelayLAN:
		rc.URL = ""
		return nil
	case rpc.RelaySelf:
	default:
		return rpc.NewError(rpc.CodeInvalid, "Invalid parameters")
	}
	u, err := url.Parse(strings.TrimSpace(rc.URL))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errRelayURL
	}
	host := u.Hostname()
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "wss" && !(u.Scheme == "ws" && local) {
		return errRelayURL
	}
	if isCloudRelay(rc.URL) {
		return errVNVRRelay
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	rc.URL = u.String()
	return nil
}

// Start acts on the saved role (relay connection or remote Hub).
func (s *Service) Start() {
	s.mu.Lock()
	s.started = true
	s.mu.Unlock()
	s.apply()
	if s.o.SetRole != nil {
		s.o.SetRole(s.Role())
	}
	go s.sweepLoop()
}

// Close stops everything.
func (s *Service) Close() {
	s.mu.Lock()
	p := s.pair
	s.mu.Unlock()
	if p != nil {
		p.Cancel()
	}
	if s.o.Direct != nil {
		s.o.Direct.Stop()
	}
	if s.o.Sessions != nil {
		s.o.Sessions.Stop(proto.ReasonDisabled)
	}
	if s.o.Remote != nil {
		s.o.Remote.Stop()
	}
	if s.o.Announcer != nil {
		s.o.Announcer.Stop()
	}
}

// Role is the current role.
func (s *Service) Role() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.role
}

// HubName is how this Hub appears on paired devices.
func (s *Service) HubName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name
}

// RelayURL is the relay of this Hub ("" in LAN-only mode).
func (s *Service) RelayURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.relay.URL
}

// apply starts or stops the relay connection and the remote client to match
// the role. Safe to call repeatedly.
func (s *Service) apply() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	role, relay, key, remote, lic := s.role, s.relay, s.hubKey, s.remote, s.licence
	p, disc, port := s.pair, s.discoverable, s.directPort
	signedOut := s.signedOutLocked(relay.Mode)
	s.mu.Unlock()

	if s.o.Sessions != nil {
		if role == rpc.RoleHub && key != nil {
			url := relay.URL
			if relay.Mode == rpc.RelayCloud {
				lic = s.cloudLicence(lic)
				s.register()
			}
			// A setting saved before this rule may still name it.
			if relay.Mode == rpc.RelaySelf && isCloudRelay(url) {
				url, lic = "", ""
			}
			if signedOut {
				// Not to VNVR's relay: the local network only, until sign-in.
				url, lic = "", ""
			}
			s.mu.Lock()
			s.sentLicence = lic
			s.mu.Unlock()
			s.o.Sessions.Start(key, url, lic)
			if s.o.Direct != nil {
				s.o.Direct.Start(key, port)
			}
		} else {
			if s.o.Direct != nil {
				s.o.Direct.Stop()
			}
			s.o.Sessions.Stop(proto.ReasonDisabled)
		}
	}

	// Findable on the LAN whenever this machine is a Hub, LAN-only included.
	if s.o.Announcer != nil {
		if role == rpc.RoleHub && key != nil && disc {
			s.o.Announcer.Start(key, s.discoverInfo)
		} else {
			s.o.Announcer.Stop()
		}
	}

	if role != rpc.RoleHub && p != nil {
		p.Cancel()
	}
	if s.o.Remote != nil {
		if role == rpc.RoleClient && remote != nil {
			s.o.Remote.Start(s.ctx, *remote)
		} else {
			s.o.Remote.Stop()
		}
	}
}

// discoverInfo is what the Hub tells in LAN discovery.
func (s *Service) discoverInfo() proto.DiscoverInfo {
	info := proto.DiscoverInfo{Name: s.HubName()}
	if s.o.Direct != nil {
		info.Port = s.o.Direct.Port()
	}
	return info
}

func (s *Service) directAddrs() []string {
	if s.o.Direct == nil {
		return nil
	}
	return s.o.Direct.Addrs()
}

// DirectPort saves the port the direct signaling server chose and announces
// it (called by that server).
func (s *Service) DirectPort(port int) {
	s.mu.Lock()
	s.directPort = port
	key, announce := s.hubKey, s.started && s.role == rpc.RoleHub && s.discoverable && s.hubKey != nil
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.o.Store.SetSetting(ctx, keyDirectPort, strconv.Itoa(port)); err != nil {
		s.log.Warn("cannot save the direct port", "err", err)
	}
	if announce && s.o.Announcer != nil {
		s.o.Announcer.Start(key, s.discoverInfo)
	}
}

// RemoteDirect saves where the paired Hub can be reached on the local
// network (called by Remote after each connection).
func (s *Service) RemoteDirect(hubID string, addrs []string) {
	s.mu.Lock()
	if s.remote == nil || s.remote.HubID != hubID || slices.Equal(s.remote.Direct, addrs) {
		s.mu.Unlock()
		return
	}
	rl := *s.remote
	rl.Direct = addrs
	s.remote = &rl
	b, _ := json.Marshal(rl)
	// Saved under the lock, so it cannot overwrite a newer pairing.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := s.o.Store.SetSetting(ctx, keyRemote, string(b))
	s.mu.Unlock()
	if err != nil {
		s.log.Warn("cannot save the Hub's addresses", "err", err)
	}
}

// Changed notifies the UI of a new status (also called by Sessions/Remote).
func (s *Service) Changed() {
	s.o.Notify(rpc.NotifyHubChanged, s.status())
}

// SessionsChanged notifies the UI of the session list.
func (s *Service) SessionsChanged() {
	if s.o.Sessions == nil {
		return
	}
	s.o.Notify(rpc.NotifyHubSessions, rpc.HubSessionsResult{Sessions: nonNil(s.o.Sessions.List())})
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func (s *Service) status() rpc.HubStatus {
	s.mu.Lock()
	st := rpc.HubStatus{Role: s.role, Name: s.name, Relay: s.relay, RelayState: "off", Discoverable: s.discoverable, OwnTURN: s.ownTURNLocked()}
	if s.hubKey != nil {
		st.HubID = proto.ID(s.hubKey.Public().(ed25519.PublicKey))
	}
	p, paired := s.pair, s.remote
	s.mu.Unlock()
	if st.Role == rpc.RoleHub && s.o.Sessions != nil && st.Relay.URL != "" {
		st.RelayState, st.RelayError = s.o.Sessions.RelayState()
	}
	if p != nil && st.Role == rpc.RoleHub {
		if ps := p.State(); ps != nil {
			st.Pairing = pairingState(ps)
		}
	}
	if st.Role == rpc.RoleClient && s.o.Remote != nil {
		st.Remote = s.o.Remote.Status()
		if st.Remote != nil && paired != nil {
			st.Remote.Handover = paired.Handover
		}
	} else if paired != nil {
		// Paired but not viewing it now: the UI offers to switch back.
		st.Remote = &rpc.RemoteHub{HubID: paired.HubID, Name: paired.HubName, State: "off", Role: string(paired.Role), Handover: paired.Handover}
	}
	return st
}

func pairingState(ps *pairing.State) *rpc.PairingState {
	out := &rpc.PairingState{Link: ps.Link, QR: ps.QR, QRSize: ps.QRSize, ExpiresAt: ps.ExpiresAt, Role: string(ps.Role)}
	for _, c := range ps.Channels {
		out.Channels = append(out.Channels, rpc.HubChan{DeviceID: c.DeviceID, Channel: c.Channel})
	}
	if ps.Request != nil {
		out.Request = &rpc.PairAsk{Name: ps.Request.Name, Platform: ps.Request.Platform, SAS: ps.Request.SAS}
	}
	if ps.Done != nil {
		c := clientInfo(*ps.Done, false)
		out.Done = &c
	}
	if ps.Handover != nil {
		h := &rpc.HandoverState{MaintenanceDays: ps.Handover.MaintenanceDays, Installer: ps.Handover.Installer}
		h.MaintenanceAllowed = ps.Handover.Allowed
		if r := ps.Handover.Result; r != nil {
			h.Done = true
			h.Removed = r.Removed
			if r.MaintenanceUntil > 0 {
				h.MaintenanceUntil = time.Unix(r.MaintenanceUntil, 0)
			}
		}
		out.Handover = h
	}
	return out
}

func clientInfo(c store.HubClient, online bool) rpc.HubClient {
	out := rpc.HubClient{ID: c.ID, Name: c.Name, Platform: c.Platform, Role: c.Role, PairedAt: c.PairedAt, LastSeen: c.LastSeen, Online: online,
		Access: c.Access, ExpiresAt: c.ExpiresAt}
	for _, ch := range c.Channels {
		out.Channels = append(out.Channels, rpc.HubChan{DeviceID: ch.DeviceID, Channel: ch.Channel})
	}
	return out
}

// Register installs the hub.* handlers.
func (s *Service) Register(srv *rpc.Server) {
	srv.Handle(rpc.MethodHubStatus, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return s.status(), nil
	})
	srv.Handle(rpc.MethodHubConfigSet, s.configSet)
	srv.Handle(rpc.MethodHubPairStart, s.pairStart)
	srv.Handle(rpc.MethodHubPairConfirm, s.pairConfirm)
	srv.Handle(rpc.MethodHubPairCancel, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		s.mu.Lock()
		p := s.pair
		s.mu.Unlock()
		if p != nil {
			p.Cancel()
		}
		return struct{}{}, nil
	})
	srv.Handle(rpc.MethodHubClientsList, s.clientsList)
	srv.Handle(rpc.MethodHubClientsUpdate, s.clientsUpdate)
	srv.Handle(rpc.MethodHubClientsRevoke, s.clientsRevoke)
	srv.Handle(rpc.MethodHubSessionsList, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		var list []rpc.HubSession
		if s.o.Sessions != nil {
			list = s.o.Sessions.List()
		}
		return rpc.HubSessionsResult{Sessions: nonNil(list)}, nil
	})
	srv.Handle(rpc.MethodHubSessionsClose, func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.HubIDParams
		if err := rpc.DecodeParams(raw, &p); err != nil {
			return nil, err
		}
		if s.o.Sessions == nil || !s.o.Sessions.Close(p.ID, proto.ReasonClosed) {
			return nil, rpc.NewError(rpc.CodeNotFound, "Session not found")
		}
		return struct{}{}, nil
	})
	srv.Handle(rpc.MethodHubTURNSet, s.turnSet)
	s.registerConnect(srv)
	s.registerCloud(srv)
	s.registerHandover(srv)
}

var errInvalid = rpc.NewError(rpc.CodeInvalid, "Invalid parameters")

func (s *Service) configSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubConfigSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	s.mu.Lock()
	role, relay, name, disc := s.role, s.relay, s.name, s.discoverable
	hasRemote := s.remote != nil
	s.mu.Unlock()
	if p.Role != nil {
		if !validRole(*p.Role) {
			return nil, errInvalid
		}
		if *p.Role == rpc.RoleClient && !hasRemote {
			return nil, rpc.NewError(rpc.CodeInvalid, "Pair with a Hub first")
		}
		if *p.Role == rpc.RoleHub && s.o.Sessions == nil {
			return nil, rpc.NewError(rpc.CodeUnsupported, "Not supported by this device")
		}
		role = *p.Role
	}
	if p.RelayMode != nil {
		rc := rpc.RelayConfig{Mode: *p.RelayMode, URL: relay.URL}
		if p.RelayURL != nil {
			rc.URL = *p.RelayURL
		}
		if err := checkRelay(&rc); err != nil {
			return nil, err
		}
		relay = rc
	} else if p.RelayURL != nil {
		return nil, errInvalid
	}
	if p.Name != nil {
		n := strings.TrimSpace(*p.Name)
		if n == "" || len(n) > 64 {
			return nil, rpc.NewError(rpc.CodeInvalid, "Invalid name")
		}
		name = n
	}
	if p.Discoverable != nil {
		disc = *p.Discoverable
	}
	if role == rpc.RoleHub {
		k, err := identity.Load(s.o.Vault, identity.HubKey)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.hubKey = k
		s.mu.Unlock()
	}
	rj, _ := json.Marshal(relay)
	for _, kv := range [][2]string{{keyRole, role}, {keyRelay, string(rj)}, {keyName, name}, {keyDiscoverable, strconv.FormatBool(disc)}} {
		if err := s.o.Store.SetSetting(ctx, kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	s.role, s.relay, s.name, s.discoverable = role, relay, name, disc
	s.mu.Unlock()
	s.log.Info("remote access configured", "role", role, "relay", relay.Mode)
	s.apply()
	if s.o.SetRole != nil {
		s.o.SetRole(role)
	}
	s.Changed()
	return s.status(), nil
}

func (s *Service) pairServer() *pairing.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pair == nil && s.hubKey != nil {
		o := s.o.Pairing
		o.Key = s.hubKey
		o.Clients = s.o.Store
		o.HubName = s.HubNameLocked
		o.Relay = s.RelayURLLocked
		o.Direct = s.directAddrs
		o.OnChange = func() {
			s.Changed()
			s.clientsChanged()
		}
		o.Logger = s.o.Logger
		o.Decorate = s.decorate
		o.OnHandover = s.handover
		o.OnPaired = func(c store.HubClient) { s.paired(&c) }
		s.pair = pairing.New(o)
	}
	return s.pair
}

// HubNameLocked and RelayURLLocked are the pairing callbacks; they take the lock.
func (s *Service) HubNameLocked() string  { return s.HubName() }
func (s *Service) RelayURLLocked() string { return s.RelayURL() }

func (s *Service) pairStart(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubPairStartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	role := proto.Role(p.Role)
	if !role.Valid() || len(p.Channels) > 256 {
		return nil, errInvalid
	}
	if s.Role() != rpc.RoleHub {
		return nil, rpc.NewError(rpc.CodeInvalid, "This computer is not a Hub")
	}
	ps := s.pairServer()
	if ps == nil {
		return nil, rpc.ErrInternal
	}
	var chans []proto.Chan
	for _, c := range p.Channels {
		if c.DeviceID == "" || c.Channel < 1 {
			return nil, errInvalid
		}
		chans = append(chans, proto.Chan{DeviceID: c.DeviceID, Channel: c.Channel})
	}
	st, err := ps.Start(role, chans)
	if errors.Is(err, pairing.ErrNoAddress) {
		return nil, rpc.NewError(rpc.CodeUnreachable, "This computer is not connected to a local network")
	}
	if err != nil {
		return nil, err
	}
	return pairingState(st), nil
}

func (s *Service) pairConfirm(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubPairConfirmParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	s.mu.Lock()
	ps := s.pair
	s.mu.Unlock()
	if ps == nil || ps.Confirm(p.Accept) != nil {
		return nil, rpc.NewError(rpc.CodeNotFound, "No device is waiting")
	}
	return struct{}{}, nil
}

func (s *Service) listClients(ctx context.Context) ([]rpc.HubClient, error) {
	list, err := s.o.Store.ListHubClients(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]rpc.HubClient, 0, len(list))
	for _, c := range list {
		online := s.o.Sessions != nil && s.o.Sessions.Online(c.ID)
		out = append(out, clientInfo(c, online))
	}
	return out, nil
}

func (s *Service) clientsChanged() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if list, err := s.listClients(ctx); err == nil {
		s.o.Notify(rpc.NotifyHubClients, rpc.HubClientsResult{Clients: list})
	}
}

// ClientsChanged is called by Sessions when a client goes online or offline.
func (s *Service) ClientsChanged() { s.clientsChanged() }

func (s *Service) clientsList(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	list, err := s.listClients(ctx)
	if err != nil {
		return nil, err
	}
	return rpc.HubClientsResult{Clients: list}, nil
}

var errClientNotFound = rpc.NewError(rpc.CodeNotFound, "Device not found")

func (s *Service) clientsUpdate(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubClientUpdateParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !proto.Role(p.Role).Valid() || len(p.Channels) > 256 {
		return nil, errInvalid
	}
	c, err := s.o.Store.GetHubClient(ctx, p.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errClientNotFound
	}
	if err != nil {
		return nil, err
	}
	c.Role = p.Role
	c.Channels = nil
	for _, ch := range p.Channels {
		if ch.DeviceID == "" || ch.Channel < 1 {
			return nil, errInvalid
		}
		hc := store.HubChan{DeviceID: ch.DeviceID, Channel: ch.Channel}
		if !slices.Contains(c.Channels, hc) {
			c.Channels = append(c.Channels, hc)
		}
	}
	if err := s.o.Store.PutHubClient(ctx, c); err != nil {
		return nil, err
	}
	if s.o.Sessions != nil {
		s.o.Sessions.UpdateClient(c)
	}
	s.log.Info("paired device changed", "client", c.ID, "role", c.Role, "channels", len(c.Channels))
	s.clientsChanged()
	return struct{}{}, nil
}

func (s *Service) clientsRevoke(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	err := s.o.Store.DeleteHubClient(ctx, p.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, errClientNotFound
	}
	if err != nil {
		return nil, err
	}
	// Sessions check the store on every new connect; open ones end now.
	if s.o.Sessions != nil {
		s.o.Sessions.CloseClient(p.ID, proto.ReasonRevoked)
	}
	s.log.Info("paired device revoked", "client", p.ID)
	s.clientsChanged()
	s.SessionsChanged()
	return struct{}{}, nil
}
