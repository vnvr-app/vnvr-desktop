// Package server is the VNVR Relay signaling server
// (docs/reference/hub-protocol.md): Hubs authenticate by challenge–response
// with their key, clients connect anonymously, and the relay forwards sealed
// packets between them by hub id and session. It cannot read or change the
// packets and grants nothing but short-lived TURN credentials, and only
// after a Hub has accepted a session.
package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/licence"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/usage"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

// Version is reported in the challenge.
const Version = "vnvr-relay/0.3.0"

// Options configures a Server. Zero limits mean "no limit".
type Options struct {
	TURN TURNConfig
	// TURNProvider, when set, makes the ICE servers of a session instead of
	// TURN (Cloudflare); TURN is used when it fails or is over its budget.
	TURNProvider TURNProvider
	// SignalPerIPPerMin and SignalPerHubPerMin bound signal messages
	// (defaults in cmd: 30 and 120).
	SignalPerIPPerMin  int
	SignalPerHubPerMin int
	// TURNSessionsPerHub bounds sessions with TURN credentials at once (4).
	TURNSessionsPerHub int
	// TURNBytesPerHubPerMonth is the free monthly TURN cap per Hub
	// (docs/reference/relay-licence.md); 0 = unlimited. Needs Usage and Metered.
	TURNBytesPerHubPerMonth int64
	// Usage counts TURN bytes per Hub (fed by a usage source in cmd).
	Usage *usage.Store
	// Metered says a usage source feeds Usage; without it the byte cap
	// cannot be enforced and is ignored.
	Metered bool
	// UsageToken opens UsagePath to the account page's API; "" = no such path.
	UsageToken string
	// LicenceKeys verify VNVR Cloud licences; none = licences are ignored
	// (self-hosted relays).
	LicenceKeys []ed25519.PublicKey
	// FreeLicenceKeys verify free-plan licences (api.vnvr.app issues them
	// to any Hub). Their plan is always "free", whatever the claims say,
	// with caps no higher than TURNBytesPerHubPerMonth and TURNSessionsPerHub
	// (when set).
	FreeLicenceKeys []ed25519.PublicKey
	// TURNRequireLicence gives TURN only to a Hub with a valid licence (STUN
	// otherwise), and makes the caps of the free plan hard: over them, no TURN.
	TURNRequireLicence bool
	// SignalRequireLicence accepts only a Hub with a valid licence: without
	// one it cannot use the relay at all, signaling included.
	SignalRequireLicence bool
	// RevokedLicences are licence ids refused even with a good signature
	// (refunds, leaked keys) until they expire.
	RevokedLicences map[string]bool
	// ConnPerIPPerMin bounds new WebSocket connections per IP (60).
	ConnPerIPPerMin int
	// TrustProxy takes the client IP from X-Forwarded-For (behind Caddy).
	TrustProxy bool
	// AuthTimeout is how long a connection has to say who it is (10 s).
	AuthTimeout time.Duration
	// PingInterval checks idle connections (30 s).
	PingInterval time.Duration
	Logger       *slog.Logger
	Now          func() time.Time
}

// Server is an http.Handler serving wire.Path and /healthz.
type Server struct {
	o   Options
	log *slog.Logger

	ipLimit   *limiter
	connLimit *limiter
	// hubLimit bounds what a Hub itself sends. What clients send to a Hub is
	// counted apart (admit), so a stranger can use up neither.
	hubLimit      *limiter
	pairLimit     *limiter // one address to one Hub
	strangerLimit *limiter // to a Hub, from addresses it never accepted
	knownLimit    *limiter // to a Hub, from addresses it accepted before
	known         *knownClients

	mu       sync.Mutex
	hubs     map[string]*conn // hub id -> connection
	clients  map[string]*conn // conn id -> client connection
	sessions map[string]*session
	closed   bool
}

type conn struct {
	ws     *websocket.Conn
	id     string // conn id (clients) or hub id (hubs)
	hub    bool
	ip     string
	out    chan []byte
	ctx    context.Context
	cancel context.CancelFunc

	// Hubs only: the licence presented at auth.
	licToken string
	lic      *licence.Claims // signature good (may have expired since)
	licErr   error
	licFree  bool // signed by a free-plan key
}

type session struct {
	client  *conn
	hubID   string
	turn    bool // TURN credentials granted
	created time.Time
}

// New returns a server.
func New(o Options) *Server {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AuthTimeout <= 0 {
		o.AuthTimeout = 10 * time.Second
	}
	if o.PingInterval <= 0 {
		o.PingInterval = 30 * time.Second
	}
	if o.Usage == nil {
		o.Usage, _ = usage.Open("", o.Now)
	}
	return &Server{
		o: o, log: o.Logger,
		ipLimit:   newLimiter(o.SignalPerIPPerMin, o.Now),
		connLimit: newLimiter(o.ConnPerIPPerMin, o.Now),
		// A Hub answers each accepted session twice (accept, then answer),
		// and clients arrive in two buckets: 4× never makes its own the
		// bottleneck.
		hubLimit:      newLimiter(4*o.SignalPerHubPerMin, o.Now),
		pairLimit:     newLimiter(pairPerMin(o.SignalPerHubPerMin), o.Now),
		strangerLimit: newLimiter(o.SignalPerHubPerMin, o.Now),
		knownLimit:    newLimiter(o.SignalPerHubPerMin, o.Now),
		known:         newKnownClients(o.Now),
		hubs:          map[string]*conn{},
		clients:       map[string]*conn{},
		sessions:      map[string]*session{},
	}
}

// ServeHTTP serves the relay.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/healthz":
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok\n"))
	case wire.Path:
		s.serveWS(w, r)
	case UsagePath:
		s.serveUsage(w, r)
	default:
		http.NotFound(w, r)
	}
}

// Stats is a snapshot for logs and tests.
type Stats struct{ Hubs, Clients, Sessions int }

// Stats counts connections.
func (s *Server) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{len(s.hubs), len(s.clients), len(s.sessions)}
}

// Close drops every connection.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	var all []*conn
	for _, c := range s.hubs {
		all = append(all, c)
	}
	for _, c := range s.clients {
		all = append(all, c)
	}
	s.mu.Unlock()
	for _, c := range all {
		c.cancel()
	}
}

func (s *Server) clientIP(r *http.Request) string {
	if s.o.TrustProxy {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (s *Server) serveWS(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.connLimit.allow(ipKey(ip)) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}) // no browser origins: any client may connect
	if err != nil {
		return
	}
	ws.SetReadLimit(wire.MaxMessage)
	ctx, cancel := context.WithCancel(context.Background())
	c := &conn{ws: ws, ip: ip, out: make(chan []byte, 32), ctx: ctx, cancel: cancel}
	defer func() {
		cancel()
		s.drop(c)
		ws.CloseNow()
	}()
	go s.writer(c)

	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)
	s.send(c, wire.Msg{T: wire.Challenge, Nonce: wire.B64(nonce), Proto: wire.Version, Relay: Version})

	actx, acancel := context.WithTimeout(ctx, s.o.AuthTimeout)
	m, err := s.read(actx, c)
	acancel()
	if err != nil {
		return
	}
	switch m.T {
	case wire.Auth:
		if !s.authHub(c, m, nonce) {
			s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrAuth})
			s.flush(c)
			return
		}
	case wire.Client:
		if !s.addClient(c) {
			return
		}
	default:
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrBad})
		s.flush(c)
		return
	}
	go s.pinger(c)
	for {
		m, err := s.read(ctx, c)
		if err != nil {
			return
		}
		if m.T == wire.UsageMsg && c.hub {
			if !s.hubLimit.allow(c.id) {
				s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrRate})
				continue
			}
			u := s.usageOf(c)
			s.send(c, wire.Msg{T: wire.UsageMsg, Usage: &u})
			continue
		}
		if m.T != wire.Signal {
			s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrBad})
			continue
		}
		if c.hub {
			s.fromHub(c, m)
		} else {
			s.fromClient(c, m)
		}
	}
}

func (s *Server) read(ctx context.Context, c *conn) (wire.Msg, error) {
	typ, b, err := c.ws.Read(ctx)
	if err != nil {
		return wire.Msg{}, err
	}
	var m wire.Msg
	if typ != websocket.MessageText || json.Unmarshal(b, &m) != nil {
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrBad})
		return wire.Msg{}, nil
	}
	return m, nil
}

// send queues a message; a connection that cannot keep up is dropped.
func (s *Server) send(c *conn, m wire.Msg) {
	b, _ := json.Marshal(m)
	select {
	case c.out <- b:
	default:
		c.cancel()
	}
}

// flush gives the writer a moment before the connection closes.
func (s *Server) flush(c *conn) {
	for i := 0; i < 50 && len(c.out) > 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
}

func (s *Server) writer(c *conn) {
	for {
		select {
		case b := <-c.out:
			wctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
			err := c.ws.Write(wctx, websocket.MessageText, b)
			cancel()
			if err != nil {
				c.cancel()
				return
			}
		case <-c.ctx.Done():
			return
		}
	}
}

func (s *Server) pinger(c *conn) {
	t := time.NewTicker(s.o.PingInterval)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			pctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
			err := c.ws.Ping(pctx)
			cancel()
			if err != nil {
				c.cancel()
				c.ws.CloseNow()
				return
			}
		case <-c.ctx.Done():
			return
		}
	}
}

func (s *Server) authHub(c *conn, m wire.Msg, nonce []byte) bool {
	pkb, ok1 := wire.UnB64(m.PK, ed25519.PublicKeySize)
	sig, ok2 := wire.UnB64(m.Sig, ed25519.SignatureSize)
	if !ok1 || !ok2 || !ed25519.Verify(ed25519.PublicKey(pkb), wire.AuthSigned(nonce), sig) {
		return false
	}
	c.hub, c.id = true, wire.ID(ed25519.PublicKey(pkb))
	if m.Licence != "" && s.takesLicences() {
		cl, free, err := s.verifyLicence(m.Licence, c.id)
		c.licFree = free
		if err == nil && s.o.RevokedLicences[cl.ID] {
			err = licence.ErrRevoked
		}
		c.licToken, c.licErr = m.Licence, err
		if err == nil || errors.Is(err, licence.ErrExpired) || errors.Is(err, licence.ErrWrongHub) {
			c.lic = &cl
		}
		if err == nil {
			s.o.Usage.SetAccount(c.id, cl.Account)
		}
		if err != nil {
			s.log.Info("hub licence refused", "hub", c.id, "status", licence.Status(err))
		}
	} else if m.Licence != "" {
		c.licToken = m.Licence
	}
	if s.o.SignalRequireLicence && !s.planOf(c).licensed {
		s.log.Info("hub refused, no valid licence", "hub", c.id)
		return false
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	old := s.hubs[c.id]
	s.hubs[c.id] = c
	s.mu.Unlock()
	if old != nil {
		s.send(old, wire.Msg{T: wire.Error, Code: wire.ErrReplaced})
		go func() { s.flush(old); old.cancel(); old.ws.CloseNow() }()
	}
	u := s.usageOf(c)
	s.send(c, wire.Msg{T: wire.Ready, Hub: c.id, Usage: &u})
	s.log.Info("hub online", "hub", c.id, "plan", u.Plan)
	return true
}

func (s *Server) addClient(c *conn) bool {
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	c.id = wire.B64(id)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return false
	}
	s.clients[c.id] = c
	s.mu.Unlock()
	s.send(c, wire.Msg{T: wire.Ready, Conn: c.id})
	return true
}

func (s *Server) drop(c *conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.hub {
		if s.hubs[c.id] == c {
			delete(s.hubs, c.id)
			s.log.Info("hub offline", "hub", c.id)
		}
		return
	}
	if c.id == "" {
		return
	}
	delete(s.clients, c.id)
	for k, ss := range s.sessions {
		if ss.client == c {
			delete(s.sessions, k)
		}
	}
}

func validPacket(p json.RawMessage) bool {
	return len(p) > 2 && p[0] == '{'
}

// fromClient forwards a client's packet to a hub.
func (s *Server) fromClient(c *conn, m wire.Msg) {
	if !wire.ValidID(m.To) || !wire.ValidSession(m.Session) || !validPacket(m.Packet) {
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrBad, Session: m.Session})
		return
	}
	if !s.admit(m.To, ipKey(c.ip)) {
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrRate, Session: m.Session})
		return
	}
	s.mu.Lock()
	hub := s.hubs[m.To]
	ss := s.sessions[m.Session]
	switch {
	case hub == nil:
		// Unknown and offline hubs get the same answer.
	case ss == nil:
		s.sessions[m.Session] = &session{client: c, hubID: m.To, created: s.o.Now()}
	case ss.client != c || ss.hubID != m.To:
		s.mu.Unlock()
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrBad, Session: m.Session})
		return
	}
	s.mu.Unlock()
	if hub == nil {
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrUnavailable, Session: m.Session})
		return
	}
	s.send(hub, wire.Msg{T: wire.Signal, From: c.id, Session: m.Session, Packet: m.Packet})
}

// admit counts a client's packet to hub. Anyone who knows a hub id may send
// to it, so one address gets only a part of the Hub's budget, and addresses
// the Hub has accepted before have a budget of their own that strangers
// cannot use up. A Hub still receives at most 2 × SignalPerHubPerMin.
func (s *Server) admit(hub, ip string) bool {
	if !s.ipLimit.allow(ip) || !s.pairLimit.allow(hub+" "+ip) {
		return false
	}
	if s.known.has(hub, ip) {
		return s.knownLimit.allow(hub)
	}
	return s.strangerLimit.allow(hub)
}

// fromHub forwards a hub's answer to the client of the session, adding TURN
// credentials for both sides when the hub accepts.
func (s *Server) fromHub(c *conn, m wire.Msg) {
	if !validPacket(m.Packet) {
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrBad, Session: m.Session})
		return
	}
	if !s.hubLimit.allow(c.id) {
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrRate, Session: m.Session})
		return
	}
	s.mu.Lock()
	ss := s.sessions[m.Session]
	if ss == nil || ss.hubID != c.id || ss.client.id != m.To {
		s.mu.Unlock()
		s.send(c, wire.Msg{T: wire.Error, Code: wire.ErrUnavailable, Session: m.Session})
		return
	}
	giveICE := m.Accept && !ss.turn
	limit, turn := "", false
	if giveICE {
		// Without TURN_REQUIRE_LICENCE, TURN is always given: a viewer must be
		// able to watch from any network (docs/reference/relay-licence.md), and over the
		// plan's TURN bytes or sessions, limit asks the Hub to send relayed
		// video at standard quality. With it, a Hub needs a licence, and the
		// free plan's caps are hard: STUN only (docs/reference/relay-licence.md).
		p := s.planOf(c)
		turn = s.hasTURN() && (!s.o.TURNRequireLicence || p.licensed)
		if turn {
			switch {
			case p.bytes > 0 && s.o.Usage.Used(c.id) >= p.bytes:
				limit = wire.LimitQuota
			case p.sessions > 0 && s.turnSessionsLocked(c.id) >= p.sessions:
				limit = wire.LimitSessions
			}
			if limit != "" && s.o.TURNRequireLicence && p.name == wire.PlanFree {
				turn = false
			}
		}
		ss.turn = turn
	}
	if m.Accept {
		s.known.add(c.id, ipKey(ss.client.ip))
	}
	client := ss.client
	s.mu.Unlock()
	var ice []wire.ICEServer
	switch {
	case !giveICE:
	case turn || !s.hasTURN():
		ice = s.iceServers(c, m.Session) // may ask Cloudflare: not under the lock
	default:
		ice = s.stunServers()
	}
	switch {
	case limit == "":
	case turn:
		s.log.Info("relayed video at standard quality", "hub", c.id, "limit", limit)
	default:
		s.log.Info("over the free plan, no TURN", "hub", c.id, "limit", limit)
	}
	s.send(client, wire.Msg{T: wire.Signal, From: c.id, Session: m.Session, Packet: m.Packet, ICE: ice, Limit: limit})
	if ice != nil {
		s.send(c, wire.Msg{T: wire.ICE, Session: m.Session, ICE: ice, Limit: limit})
	}
}

func (s *Server) hasTURN() bool { return s.o.TURNProvider != nil || s.o.TURN.HasTURN() }

// iceServers asks the provider first and falls back to the relay's own TURN:
// a viewer must be able to watch from any network.
func (s *Server) iceServers(c *conn, session string) []wire.ICEServer {
	if s.o.TURNProvider != nil {
		if ice, err := s.o.TURNProvider.ICEServers(c.ctx, c.id); err == nil {
			return ice
		}
	}
	return s.o.TURN.Servers(c.id, session, s.o.Now())
}

// stunServers is the answer without TURN: STUN of TURN_URLS, else the
// provider's (no credentials, nothing billed).
func (s *Server) stunServers() []wire.ICEServer {
	urls := s.o.TURN.STUNURLs()
	if p, ok := s.o.TURNProvider.(interface{ STUNURLs() []string }); ok && len(urls) == 0 {
		urls = p.STUNURLs()
	}
	if len(urls) == 0 {
		return []wire.ICEServer{} // not nil: the Hub still waits for "ice"
	}
	return []wire.ICEServer{{URLs: urls}}
}

func (s *Server) takesLicences() bool {
	return len(s.o.LicenceKeys)+len(s.o.FreeLicenceKeys) > 0
}

// verifyLicence checks token against the free keys first, so a key listed
// in both is a free one.
func (s *Server) verifyLicence(token, hub string) (licence.Claims, bool, error) {
	now := s.o.Now()
	cl, err := licence.Verify(token, s.o.FreeLicenceKeys, hub, now)
	if !errors.Is(err, licence.ErrSignature) {
		return cl, len(s.o.FreeLicenceKeys) > 0, err
	}
	cl, err = licence.Verify(token, s.o.LicenceKeys, hub, now)
	return cl, false, err
}

type plan struct {
	name     string
	bytes    int64
	sessions int
	licensed bool // by a licence valid now
}

// clamp lowers a free licence's cap to the relay's (0 = unlimited).
func clamp(claim, max int64) int64 {
	if max > 0 && (claim <= 0 || claim > max) {
		return max
	}
	return claim
}

// planOf is the hub's plan now: a valid licence, else the free limits
// ("unlimited" when this relay sets none).
func (s *Server) planOf(c *conn) plan {
	if c.lic != nil && c.licErr == nil && s.o.Now().Unix() < c.lic.Expires {
		if !c.licFree {
			return plan{wire.PlanCloud, c.lic.TURNBytes, c.lic.TURNSessions, true}
		}
		p := plan{name: wire.PlanFree, licensed: true,
			sessions: int(clamp(int64(c.lic.TURNSessions), int64(s.o.TURNSessionsPerHub)))}
		if s.o.Metered {
			p.bytes = clamp(c.lic.TURNBytes, s.o.TURNBytesPerHubPerMonth)
		}
		return p
	}
	p := plan{name: wire.PlanFree, sessions: s.o.TURNSessionsPerHub}
	if s.o.Metered {
		p.bytes = s.o.TURNBytesPerHubPerMonth
	}
	if p.bytes <= 0 && p.sessions <= 0 {
		p.name = wire.PlanUnlimited
	}
	return p
}

// usageOf is what a Hub is told about its plan and usage.
func (s *Server) usageOf(c *conn) wire.Usage {
	now := s.o.Now()
	p := s.planOf(c)
	u := wire.Usage{Plan: p.name, Metered: s.o.Metered, TURNBytesCap: p.bytes, TURNSessionsCap: p.sessions,
		TURNBytesUsed: s.o.Usage.Used(c.id),
		PeriodStart:   usage.MonthStart(now).Unix(), ResetAt: usage.NextMonth(now).Unix()}
	s.mu.Lock()
	u.TURNSessions = s.turnSessionsLocked(c.id)
	s.mu.Unlock()
	switch {
	case c.licToken == "":
	case !s.takesLicences():
		u.Licence = "unsupported"
	case c.licErr == nil && now.Unix() >= c.lic.Expires:
		u.Licence = "expired"
	default:
		u.Licence = licence.Status(c.licErr)
	}
	if c.lic != nil {
		u.LicenceID, u.LicenceExp = c.lic.ID, c.lic.Expires
	}
	return u
}

func (s *Server) turnSessionsLocked(hubID string) int {
	n := 0
	for _, ss := range s.sessions {
		if ss.hubID == hubID && ss.turn {
			n++
		}
	}
	return n
}

// ErrNoSecret is returned by cmd when TURN is configured without a secret.
var ErrNoSecret = errors.New("relay: TURN URLs need TURN_SECRET")
