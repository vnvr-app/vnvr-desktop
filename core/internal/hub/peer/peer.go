// Package peer is the Hub side of remote sessions (docs/reference/hub-protocol.md):
// it keeps the relay connection, checks sealed signaling packets against
// paired clients, answers with a Pion PeerConnection, serves the "rpc"
// DataChannel through the ACL into the local RPC handlers and streams fMP4
// on "media:<trackId>" channels.
package peer

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/pion/webrtc/v4"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/acl"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/relayclient"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/rtc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// Tracks is what peer needs from app.App.
type Tracks interface {
	Track(id string) (app.TrackInfo, bool)
	TracksOf(session uint64) []app.TrackInfo
	CloseTrack(id string, session uint64)
}

// Admin is the owner's remote management of paired devices.
type Admin interface {
	AccessList(ctx context.Context, caller string) (proto.AccessList, error)
	AccessRevoke(ctx context.Context, caller rpc.Actor, id string) error
}

// Store is what peer needs from the database.
type Store interface {
	store.HubClients
	GetEvent(ctx context.Context, id int64) (model.Event, error)
}

// Options configures a Manager.
type Options struct {
	RPC     *rpc.Server
	Tracks  Tracks
	Media   stream.MSESource // nil: media channels answer with an error
	Store   Store
	HubName func() string
	Version string
	Logger  *slog.Logger

	// Called without locks when the session list, the online state of
	// clients or the relay state change.
	OnSessions func()
	OnClients  func()
	OnRelay    func()
	// OnCloud is called when the relay reports plan and usage, or leaves
	// TURN out of a session (docs/reference/relay-licence.md).
	OnCloud func()
	// UsageEvery is how often usage is asked for while online (5 min).
	UsageEvery time.Duration

	// Direct sends to a client connected to the Hub's own signaling port
	// (package direct), whose messages come in through HandleDirect;
	// DirectAddrs lists that port's addresses for hello. Optional.
	Direct      func(ctx context.Context, m proto.RelayMsg) error
	DirectAddrs func() []string

	// ViolationChannel says which camera an AI rule violation belongs to,
	// so ai.violations.review/picture only reach granted channels. Nil:
	// refused.
	ViolationChannel func(ctx context.Context, id int64) (deviceID string, channel int, ok bool)
	// Admin serves access.* for owners (hub.Service). Nil: refused.
	Admin Admin
	// Audit records remote session start and end. Optional.
	Audit func(ctx context.Context, a rpc.Actor, kind, target string, detail map[string]any)

	// OwnTURN returns ICE servers from the owner's own TURN service for one
	// session, nil to use the relay's. Optional.
	OwnTURN func(ctx context.Context) []proto.ICEServer

	MaxSessions   int           // 8
	MaxPerClient  int           // 2
	ConnectWithin time.Duration // 20 s from connect to a connected PeerConnection
	Now           func() time.Time
}

// Manager implements hub.Sessions.
type Manager struct {
	o   Options
	log *slog.Logger
	api *webrtc.API

	mu       sync.Mutex
	key      ed25519.PrivateKey // nil: off
	url      string
	licence  string
	relay    *relayclient.Hub
	usage    *proto.RelayUsage
	limit    string
	limitAt  time.Time
	cancel   context.CancelFunc
	sessions map[string]*session
	seq      uint64
	replay   proto.Replay
}

type session struct {
	id       string
	seq      uint64 // order of arrival
	clientID string
	name     string
	conn     string // relay connection of the client
	pub      ed25519.PublicKey
	grant    acl.Grant
	since    time.Time

	ice      []webrtc.ICEServer
	ownTURN  bool // ice is the owner's own: the relay's servers and limit do not apply
	iceReady chan struct{}
	iceOnce  sync.Once
	// started is closed once the audit log has the start of the session.
	started   chan struct{}
	startOnce sync.Once

	pc         *webrtc.PeerConnection
	rpcSess    *rpc.Session
	subscribed bool
	// AI search (hub-remote-ai): the scans this session started and the
	// results it was sent, so it can only follow, cancel and see those.
	aiJobs    map[string]bool
	aiSeen    map[int64]bool
	connected bool
	path      string
	limit     string // the relay's limit for this session: relayed video at standard quality
	rtt       int
	closed    bool
	timer     *time.Timer
}

// New returns a Manager; Start connects it to a relay.
func New(o Options) *Manager {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.MaxSessions <= 0 {
		o.MaxSessions = 8
	}
	if o.MaxPerClient <= 0 {
		o.MaxPerClient = 2
	}
	if o.ConnectWithin <= 0 {
		o.ConnectWithin = 20 * time.Second
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.HubName == nil {
		o.HubName = func() string { return "" }
	}
	if o.UsageEvery <= 0 {
		o.UsageEvery = 5 * time.Minute
	}
	for _, f := range []*func(){&o.OnSessions, &o.OnClients, &o.OnRelay, &o.OnCloud} {
		if *f == nil {
			*f = func() {}
		}
	}
	return &Manager{o: o, log: o.Logger.With("component", "hub-peer"), api: NewAPI(), sessions: map[string]*session{}}
}

// NewAPI is the Pion API both sides use: detached DataChannels.
func NewAPI() *webrtc.API { return rtc.NewAPI() }

// Start connects to the relay with the Hub key and an optional VNVR Cloud
// licence (no-op if already so). A new licence alone reconnects to the relay
// and keeps the open sessions. An empty relayURL is "LAN only": sessions come
// through HandleDirect alone.
func (m *Manager) Start(key ed25519.PrivateKey, relayURL, licence string) {
	m.mu.Lock()
	if m.key != nil && m.url == relayURL && m.key.Equal(key) {
		h, changed := m.relay, m.licence != licence
		m.licence = licence
		m.mu.Unlock()
		if changed && h != nil {
			h.SetLicence(licence)
		}
		return
	}
	m.mu.Unlock()
	m.Stop(proto.ReasonDisabled)
	ctx, cancel := context.WithCancel(context.Background())
	var h *relayclient.Hub
	if relayURL != "" {
		h = &relayclient.Hub{URL: relayURL, Key: key, Logger: m.log, OnMsg: m.fromRelay, OnState: m.o.OnRelay,
			Licence: licence, OnUsage: m.gotUsage}
	}
	m.mu.Lock()
	m.key, m.url, m.licence, m.relay, m.cancel = key, relayURL, licence, h, cancel
	m.usage, m.limit, m.limitAt = nil, "", time.Time{}
	m.mu.Unlock()
	if h != nil {
		go h.Run(ctx)
		go m.usageLoop(ctx)
	}
	m.log.Info("remote access on", "hub", proto.ID(key.Public().(ed25519.PublicKey)), "relay", h != nil)
}

func (m *Manager) gotUsage(u proto.RelayUsage) {
	m.mu.Lock()
	m.usage = &u
	m.mu.Unlock()
	m.o.OnCloud()
}

func (m *Manager) usageLoop(ctx context.Context) {
	t := time.NewTicker(m.o.UsageEvery)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			m.AskUsage()
		case <-ctx.Done():
			return
		}
	}
}

// AskUsage asks the relay for fresh plan and usage (answer via OnCloud).
func (m *Manager) AskUsage() {
	m.mu.Lock()
	h := m.relay
	m.mu.Unlock()
	if h == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = h.AskUsage(ctx)
}

// Usage is the last plan and usage from the relay (nil before the first,
// or with a relay that does not report it) and the last time the relay
// reported the Hub over a TURN cap, with which.
func (m *Manager) Usage() (*proto.RelayUsage, string, time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.usage == nil {
		return nil, m.limit, m.limitAt
	}
	u := *m.usage
	return &u, m.limit, m.limitAt
}

// Stop closes the relay connection and every session.
func (m *Manager) Stop(reason string) {
	m.mu.Lock()
	cancel := m.cancel
	m.key, m.relay, m.cancel, m.url = nil, nil, nil, ""
	m.usage = nil
	var all []*session
	for _, s := range m.sessions {
		all = append(all, s)
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		m.log.Info("remote access off")
	}
	for _, s := range all {
		m.closeSession(s, reason)
	}
	if cancel != nil {
		m.o.OnRelay()
	}
}

// RelayState reports the relay connection.
func (m *Manager) RelayState() (string, string) {
	m.mu.Lock()
	h := m.relay
	m.mu.Unlock()
	if h == nil {
		return "off", ""
	}
	return h.State()
}

// List returns the open sessions.
func (m *Manager) List() []rpc.HubSession {
	m.mu.Lock()
	var list []*session
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()
	out := make([]rpc.HubSession, 0, len(list))
	for _, s := range list {
		m.mu.Lock()
		hs := rpc.HubSession{ID: s.id, ClientID: s.clientID, Name: s.name, Path: s.path, RTTMs: s.rtt, Since: s.since, Tracks: []rpc.HubSessionTrk{}}
		rs := s.rpcSess
		m.mu.Unlock()
		if rs != nil && m.o.Tracks != nil {
			for _, t := range m.o.Tracks.TracksOf(rs.ID) {
				kind := "live"
				if t.Playback {
					kind = "playback"
				}
				hs.Tracks = append(hs.Tracks, rpc.HubSessionTrk{DeviceID: t.DeviceID, Channel: t.Channel, Kind: kind})
			}
		}
		out = append(out, hs)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Since.Before(out[j].Since) })
	return out
}

// Close ends one session.
func (m *Manager) Close(id, reason string) bool {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil {
		return false
	}
	m.closeSession(s, reason)
	return true
}

// CloseClient ends every session of a client (revoked).
func (m *Manager) CloseClient(clientID, reason string) {
	m.mu.Lock()
	var list []*session
	for _, s := range m.sessions {
		if s.clientID == clientID {
			list = append(list, s)
		}
	}
	m.mu.Unlock()
	for _, s := range list {
		m.closeSession(s, reason)
	}
}

// UpdateClient applies a new role and channel list to open sessions and
// closes tracks the client may no longer watch.
func (m *Manager) UpdateClient(c store.HubClient) {
	g := grantOf(c)
	m.mu.Lock()
	var list []*session
	for _, s := range m.sessions {
		if s.clientID == c.ID {
			s.grant = g
			list = append(list, s)
		}
	}
	m.mu.Unlock()
	for _, s := range list {
		m.mu.Lock()
		rs := s.rpcSess
		m.mu.Unlock()
		if rs == nil {
			continue
		}
		// The client lists its cameras again and shows what it may do now.
		_ = rs.Notify(rpc.NotifyDevicesChanged, proto.AccessNow{Role: g.Role, Perms: g.Perms()})
		if m.o.Tracks == nil {
			continue
		}
		for _, t := range m.o.Tracks.TracksOf(rs.ID) {
			if !g.Channel(t.DeviceID, t.Channel) || (t.Playback && !g.Role.Has(proto.PermPlayback)) {
				m.o.Tracks.CloseTrack(t.ID, rs.ID)
				_ = rs.Notify(rpc.NotifyStreamState, rpc.StreamStateNotice{TrackID: t.ID, State: "closed", Reason: "Not allowed"})
			}
		}
	}
	m.o.OnSessions()
}

// Online reports whether a client has a connected session.
func (m *Manager) Online(clientID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.clientID == clientID && s.connected {
			return true
		}
	}
	return false
}

func grantOf(c store.HubClient) acl.Grant {
	g := acl.Grant{Role: proto.Role(c.Role)}
	for _, ch := range c.Channels {
		g.Channels = append(g.Channels, proto.Chan{DeviceID: ch.DeviceID, Channel: ch.Channel})
	}
	return g
}

// ---- signaling ----

func (m *Manager) send(msg proto.RelayMsg) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if proto.IsDirectConn(msg.To) {
		if m.o.Direct != nil {
			if err := m.o.Direct(ctx, msg); err != nil {
				m.log.Debug("direct send failed", "err", err)
			}
		}
		return
	}
	m.mu.Lock()
	h := m.relay
	m.mu.Unlock()
	if h == nil {
		return
	}
	if err := h.Send(ctx, msg); err != nil {
		m.log.Debug("relay send failed", "err", err)
	}
}

// reply seals sig to the client and sends it to its relay connection.
func (m *Manager) reply(conn, session string, to ed25519.PublicKey, sig proto.Signal, accept bool) {
	m.mu.Lock()
	key := m.key
	m.mu.Unlock()
	if key == nil {
		return
	}
	sig.Session, sig.TS = session, m.o.Now().Unix()
	b, _ := json.Marshal(sig)
	p, err := proto.Seal(key, to, b, rand.Reader)
	if err != nil {
		return
	}
	pb, _ := json.Marshal(p)
	m.send(proto.RelayMsg{T: proto.RelaySignal, To: conn, Session: session, Accept: accept, Packet: pb})
}

// fromRelay drops messages that claim to come from a direct connection.
func (m *Manager) fromRelay(msg proto.RelayMsg) {
	if !proto.IsDirectConn(msg.From) {
		m.handle(msg)
	}
}

// HandleDirect takes a signal message from the Hub's own signaling port. It
// is checked exactly as one from the relay.
func (m *Manager) HandleDirect(msg proto.RelayMsg) {
	if msg.T == proto.RelaySignal && proto.IsDirectConn(msg.From) {
		m.handle(msg)
	}
}

// handle runs on a signaling reader goroutine; slow work goes elsewhere.
func (m *Manager) handle(msg proto.RelayMsg) {
	switch msg.T {
	case proto.RelayICE:
		m.mu.Lock()
		s := m.sessions[msg.Session]
		m.mu.Unlock()
		if s != nil {
			m.mu.Lock()
			own := s.ownTURN
			if !own {
				s.limit = msg.Limit
			}
			m.mu.Unlock()
			if own {
				return
			}
			s.ice = iceServers(msg.ICE)
			s.iceOnce.Do(func() { close(s.iceReady) })
		}
		if msg.Limit != "" {
			m.mu.Lock()
			m.limit, m.limitAt = msg.Limit, m.o.Now()
			m.mu.Unlock()
			m.log.Info("relay limit: relayed video of this session at standard quality", "limit", msg.Limit)
			m.o.OnCloud()
			go m.AskUsage()
		}
		return
	case proto.RelayError:
		return
	case proto.RelaySignal:
	default:
		return
	}
	m.mu.Lock()
	key := m.key
	m.mu.Unlock()
	if key == nil || msg.From == "" || msg.Session == "" {
		return
	}
	var p proto.Packet
	if json.Unmarshal(msg.Packet, &p) != nil {
		return
	}
	pt, spk, err := proto.Open(key, &p)
	if err != nil {
		m.log.Info("signaling packet refused", "err", err)
		return
	}
	var sig proto.Signal
	if json.Unmarshal(pt, &sig) != nil || sig.Session != msg.Session {
		return
	}
	now := m.o.Now()
	if err := proto.CheckTime(sig.TS, now); err != nil {
		m.log.Info("signaling packet refused: clock skew", "client", proto.ID(spk))
		m.reply(msg.From, msg.Session, spk, proto.Signal{Type: proto.SigReject, Reason: proto.ReasonClock}, false)
		return
	}
	if m.replay.Check(p.Nonce, now) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	c, err := m.o.Store.GetHubClient(ctx, proto.ID(spk))
	cancel()
	if err != nil || !ed25519.PublicKey(c.Pub).Equal(spk) || c.Expired(now) {
		m.log.Info("signaling from a device that is not paired", "client", proto.ID(spk))
		m.reply(msg.From, msg.Session, spk, proto.Signal{Type: proto.SigReject, Reason: proto.ReasonNotPaired}, false)
		return
	}
	switch sig.Type {
	case proto.SigConnect:
		m.connect(msg, c, spk, sig.OwnTURN)
	case proto.SigOffer:
		go m.offer(msg, c, sig.SDP)
	}
}

func (m *Manager) connect(msg proto.RelayMsg, c store.HubClient, spk ed25519.PublicKey, takesTURN bool) {
	m.mu.Lock()
	if _, dup := m.sessions[msg.Session]; dup {
		m.mu.Unlock()
		return
	}
	total, mine := len(m.sessions), 0
	var oldest *session
	for _, s := range m.sessions {
		if s.clientID == c.ID {
			mine++
			if oldest == nil || s.seq < oldest.seq {
				oldest = s
			}
		}
	}
	if mine >= m.o.MaxPerClient {
		// A device that changed networks cannot say goodbye, and its old
		// session takes up to 30 s to be noticed as dead. The new one
		// replaces it instead of being refused as busy.
		delete(m.sessions, oldest.id)
		total--
		m.log.Info("remote session replaced by a new one", "client", c.ID)
		go m.closeSession(oldest, proto.ReasonClosed)
	}
	if total >= m.o.MaxSessions {
		m.mu.Unlock()
		m.log.Info("remote session refused: too many sessions", "client", c.ID, "sessions", total)
		m.reply(msg.From, msg.Session, spk, proto.Signal{Type: proto.SigReject, Reason: proto.ReasonBusy}, false)
		return
	}
	s := &session{id: msg.Session, clientID: c.ID, name: c.Name, conn: msg.From, pub: spk, grant: grantOf(c),
		since: m.o.Now(), iceReady: make(chan struct{}), started: make(chan struct{})}
	m.seq++
	s.seq = m.seq
	s.timer = time.AfterFunc(m.o.ConnectWithin, func() {
		m.mu.Lock()
		ok := s.connected
		m.mu.Unlock()
		if !ok {
			m.log.Info("remote session did not connect in time", "client", c.ID)
			m.closeSession(s, proto.ReasonClosed)
		}
	})
	if proto.IsDirectConn(msg.From) {
		// Same network: host candidates are enough, no STUN or TURN to wait for.
		s.iceOnce.Do(func() { close(s.iceReady) })
	}
	m.sessions[s.id] = s
	m.mu.Unlock()
	m.log.Info("remote session accepted", "client", c.ID, "direct", proto.IsDirectConn(msg.From))
	if m.o.OwnTURN != nil && takesTURN && !proto.IsDirectConn(msg.From) {
		go m.acceptOwnTURN(s)
	} else {
		m.reply(msg.From, msg.Session, spk, proto.Signal{Type: proto.SigAccept}, true)
	}
	m.o.OnSessions()
}

// acceptOwnTURN accepts with the owner's own TURN servers if there are any.
// They are set before the accept goes out, so the relay's come too late.
func (m *Manager) acceptOwnTURN(s *session) {
	ice := m.o.OwnTURN(context.Background())
	m.mu.Lock()
	closed := s.closed
	if len(ice) > 0 {
		s.ice, s.ownTURN = iceServers(ice), true
	}
	m.mu.Unlock()
	if closed {
		return
	}
	if len(ice) > 0 {
		s.iceOnce.Do(func() { close(s.iceReady) })
	}
	m.reply(s.conn, s.id, s.pub, proto.Signal{Type: proto.SigAccept, ICE: ice}, true)
}

func iceServers(in []proto.ICEServer) []webrtc.ICEServer {
	out := make([]webrtc.ICEServer, 0, len(in))
	for _, s := range in {
		out = append(out, webrtc.ICEServer{URLs: s.URLs, Username: s.Username, Credential: s.Credential})
	}
	return out
}

func (m *Manager) offer(msg proto.RelayMsg, c store.HubClient, sdp string) {
	m.mu.Lock()
	s := m.sessions[msg.Session]
	ok := s != nil && s.clientID == c.ID && s.conn == msg.From && s.pc == nil && !s.closed
	m.mu.Unlock()
	if !ok {
		return
	}
	// The relay sends ICE servers right after forwarding the accept.
	select {
	case <-s.iceReady:
	case <-time.After(3 * time.Second):
	}
	pc, err := m.api.NewPeerConnection(webrtc.Configuration{ICEServers: rtc.PickTURN(context.Background(), s.ice)})
	if err != nil {
		m.closeSession(s, proto.ReasonClosed)
		return
	}
	m.mu.Lock()
	if s.closed {
		m.mu.Unlock()
		pc.Close()
		return
	}
	s.pc = pc
	m.mu.Unlock()
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) { m.stateChange(s, st) })
	pc.OnDataChannel(func(d *webrtc.DataChannel) { m.dataChannel(s, d) })
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		m.log.Info("bad offer", "err", err)
		m.closeSession(s, proto.ReasonBad)
		return
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		m.closeSession(s, proto.ReasonBad)
		return
	}
	gathered := rtc.Gather(pc)
	if err := pc.SetLocalDescription(ans); err != nil {
		m.closeSession(s, proto.ReasonBad)
		return
	}
	gathered()
	m.reply(s.conn, s.id, s.pub, proto.Signal{Type: proto.SigAnswer, SDP: pc.LocalDescription().SDP}, false)
}

func (m *Manager) stateChange(s *session, st webrtc.PeerConnectionState) {
	switch st {
	case webrtc.PeerConnectionStateConnected:
		m.mu.Lock()
		s.connected = true
		// One device, one session, whatever network it is on: the newest
		// that connected stays. The previous one is kept until now, so a
		// failed attempt does not cut a session that works.
		var old []*session
		for _, x := range m.sessions {
			if x == s || x.clientID != s.clientID {
				continue
			}
			if x.seq < s.seq {
				old = append(old, x)
			} else if x.connected {
				old = append(old, s)
			}
		}
		pc := s.pc
		if s.timer != nil {
			s.timer.Stop()
		}
		m.mu.Unlock()
		m.updateStats(s)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = m.o.Store.TouchHubClient(ctx, s.clientID, m.o.Now())
		cancel()
		m.log.Info("remote session connected", "client", s.clientID, "path", s.pathNow(m), "candidates", pairTypes(pc))
		m.audit(s, "session.start", map[string]any{"path": s.pathNow(m)})
		s.startOnce.Do(func() { close(s.started) })
		go m.statsLoop(s)
		for _, x := range old {
			m.log.Info("remote session replaced by a newer one of the same device", "client", x.clientID)
			go m.closeSession(x, proto.ReasonClosed)
		}
		m.o.OnSessions()
		m.o.OnClients()
	case webrtc.PeerConnectionStateDisconnected:
		m.log.Info("remote session: nothing heard from the device", "client", s.clientID, "path", s.pathNow(m))
	case webrtc.PeerConnectionStateFailed, webrtc.PeerConnectionStateClosed:
		m.log.Info("remote session transport ended", "client", s.clientID, "state", st.String())
		m.closeSession(s, proto.ReasonClosed)
	}
}

// standard reports whether the session's video may go through TURN while
// the Hub is over a TURN cap of its plan: live and playback then use the sub
// stream (docs/reference/relay-licence.md). Only a path that is surely direct keeps the main
// stream; one not known yet, or with a peer-reflexive candidate (which a
// TURN relay seen from an unexpected address also gives), counts as TURN.
// The pair is read now: the first live.open can come before the connected
// callback.
func (s *session) standard(m *Manager) bool {
	m.mu.Lock()
	limit, pc := s.limit, s.pc
	m.mu.Unlock()
	return limit != "" && !surelyDirect(pc)
}

func (s *session) pathNow(m *Manager) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.path
}

func (m *Manager) statsLoop(s *session) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for range t.C {
		m.mu.Lock()
		closed := s.closed
		m.mu.Unlock()
		if closed {
			return
		}
		if m.updateStats(s) {
			m.o.OnSessions()
		}
	}
}

// updateStats reads the selected candidate pair; it reports a path change.
func (m *Manager) updateStats(s *session) bool {
	m.mu.Lock()
	pc := s.pc
	m.mu.Unlock()
	if pc == nil {
		return false
	}
	path, rtt := Path(pc)
	m.mu.Lock()
	defer m.mu.Unlock()
	changed := path != s.path
	s.path, s.rtt = path, rtt
	return changed
}

// Path returns "lan", "p2p" or "relay" for the selected candidate pair, and
// its round-trip time in milliseconds.
func Path(pc *webrtc.PeerConnection) (string, int) { return rtc.Path(pc) }

// surelyDirect reports whether the selected candidate pair is host or
// server-reflexive on both sides, so no TURN server carries it.
func surelyDirect(pc *webrtc.PeerConnection) bool {
	if pc == nil || pc.SCTP() == nil {
		return false
	}
	pair, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || pair == nil || pair.Local == nil || pair.Remote == nil {
		return false
	}
	ok := func(t webrtc.ICECandidateType) bool {
		return t == webrtc.ICECandidateTypeHost || t == webrtc.ICECandidateTypeSrflx
	}
	return ok(pair.Local.Typ) && ok(pair.Remote.Typ)
}

// pairTypes names the selected candidate types ("host/relay"), for the log.
func pairTypes(pc *webrtc.PeerConnection) string {
	if pc == nil || pc.SCTP() == nil {
		return ""
	}
	pair, err := pc.SCTP().Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || pair == nil || pair.Local == nil || pair.Remote == nil {
		return ""
	}
	return pair.Local.Typ.String() + "/" + pair.Remote.Typ.String()
}

// closeSession tells the client why (when it can), then closes.
func (m *Manager) closeSession(s *session, reason string) {
	m.mu.Lock()
	if s.closed {
		m.mu.Unlock()
		return
	}
	s.closed = true
	if s.timer != nil {
		s.timer.Stop()
	}
	if m.sessions[s.id] == s {
		delete(m.sessions, s.id)
	}
	pc, rs, was := s.pc, s.rpcSess, s.connected
	m.mu.Unlock()
	if rs != nil {
		_ = rs.Notify(proto.NotifySessionClosed, proto.SessionClosed{Reason: reason})
		time.Sleep(100 * time.Millisecond) // let the notice out before the transport closes
	}
	if pc != nil {
		_ = pc.Close()
	}
	m.log.Info("remote session closed", "client", s.clientID, "reason", reason)
	m.o.OnSessions()
	if was {
		// A session can end while its start is still being written down.
		select {
		case <-s.started:
		case <-time.After(5 * time.Second):
		}
		m.audit(s, "session.end", map[string]any{"reason": reason, "seconds": int(m.o.Now().Sub(s.since).Seconds())})
		m.o.OnClients()
	}
}

func (m *Manager) audit(s *session, kind string, d map[string]any) {
	if m.o.Audit == nil {
		return
	}
	d["clientId"], d["sessionId"] = s.clientID, s.id
	m.o.Audit(context.Background(), s.actor(), kind, s.name, d)
}

func (s *session) actor() rpc.Actor {
	return rpc.Actor{Kind: rpc.ActorRemote, ID: s.clientID, Name: s.name}
}

var errNoMedia = errors.New("media not available on this Hub")
