// Package direct is the Hub's own signaling port on the local network
// (docs/reference/hub-discovery.md): paired devices on the same network open
// sessions without a relay, also when the internet is down or the Hub is
// "LAN only". It speaks the client's part of the relay protocol
// (docs/reference/hub-protocol.md) over TLS 1.3 with a certificate made from the Hub key.
//
// Being able to connect grants nothing: the packets it carries are sealed
// and signed as through a relay, and package peer checks them the same way.
// It listens on private addresses only and refuses every other source.
package direct

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// Limits. A signaling exchange is a handful of messages within seconds.
const (
	maxConns       = 32
	maxConnsPerIP  = 8
	perIPPerMinute = 30 // signal messages
	helloWithin    = 5 * time.Second
	connLife       = 60 * time.Second
	certRenew      = 12 * time.Hour // certificates are valid 24 h
)

// Options configures a Server.
type Options struct {
	Logger *slog.Logger
	// OnMsg gets each signal message, From set to the connection id. It may
	// be called from several goroutines.
	OnMsg func(m proto.RelayMsg)
	// OnPort is told the port when it is chosen or had to change, so it can
	// be saved. Called without locks.
	OnPort func(port int)
	// Addrs lists the addresses to listen on; default pairing.PrivateAddrs.
	Addrs func() ([]net.IP, error)
	// Refresh is how often the addresses are read again (10 s): networks
	// come and go, laptops move.
	Refresh time.Duration
}

// Server listens while started.
type Server struct {
	o   Options
	log *slog.Logger

	startMu sync.Mutex // serialises Start and Stop

	mu    sync.Mutex
	run   *run
	port  int
	conns map[string]*conn
	rate  map[string][]time.Time
}

type run struct {
	key    ed25519.PrivateKey
	cancel context.CancelFunc
	done   chan struct{}
	srv    *http.Server
	tls    *tls.Config
	lns    map[string]net.Listener // by IP; guarded by Server.mu
}

type conn struct {
	id, ip string
	ws     *websocket.Conn
}

// New returns a stopped Server.
func New(o Options) *Server {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.OnMsg == nil {
		o.OnMsg = func(proto.RelayMsg) {}
	}
	if o.OnPort == nil {
		o.OnPort = func(int) {}
	}
	if o.Addrs == nil {
		o.Addrs = pairing.PrivateAddrs
	}
	if o.Refresh <= 0 {
		o.Refresh = 10 * time.Second
	}
	return &Server{o: o, log: o.Logger.With("component", "hub-direct"), conns: map[string]*conn{}, rate: map[string][]time.Time{}}
}

// Start listens as the Hub key on port (0: pick one). No-op if already
// started with that key.
func (s *Server) Start(key ed25519.PrivateKey, port int) {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	s.mu.Lock()
	r := s.run
	s.mu.Unlock()
	if r != nil {
		if r.key.Equal(key) {
			return
		}
		s.stop()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r = &run{key: key, cancel: cancel, done: make(chan struct{}), lns: map[string]net.Listener{}}
	r.tls = &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: certSource(key)}
	r.srv = &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { s.serve(ctx, r, w, req) }),
		ReadHeaderTimeout: helloWithin, ErrorLog: log.New(io.Discard, "", 0)}
	s.mu.Lock()
	s.run, s.port = r, port
	s.mu.Unlock()
	s.listen(r)
	go func() {
		defer close(r.done)
		t := time.NewTicker(s.o.Refresh)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				s.listen(r)
			case <-ctx.Done():
				return
			}
		}
	}()
}

// Stop closes the port and every connection.
func (s *Server) Stop() {
	s.startMu.Lock()
	defer s.startMu.Unlock()
	s.stop()
}

func (s *Server) stop() {
	s.mu.Lock()
	r := s.run
	s.run = nil
	s.mu.Unlock()
	if r == nil {
		return
	}
	r.cancel()
	<-r.done
	_ = r.srv.Close()
	s.mu.Lock()
	for _, l := range r.lns {
		_ = l.Close()
	}
	var open []*conn
	for _, c := range s.conns {
		open = append(open, c)
	}
	s.mu.Unlock()
	for _, c := range open {
		_ = c.ws.CloseNow()
	}
}

// Port is the port in use, 0 before one was chosen or when stopped.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run == nil {
		return 0
	}
	return s.port
}

// Addrs lists the "ip:port" the Hub can be reached at now.
func (s *Server) Addrs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run == nil {
		return nil
	}
	var out []string
	for _, l := range s.run.lns {
		out = append(out, l.Addr().String())
	}
	slices.Sort(out)
	return proto.DirectAddrs(out)
}

// listen opens the port on new addresses and closes it on gone ones.
func (s *Server) listen(r *run) {
	ips, err := s.o.Addrs()
	if err != nil {
		return
	}
	want := map[string]bool{}
	for _, ip := range ips {
		if len(want) < proto.MaxDirectAddrs && proto.DirectIP(ip) {
			want[ip.String()] = true
		}
	}
	s.mu.Lock()
	if s.run != r {
		s.mu.Unlock()
		return
	}
	before := s.port
	for ip, l := range r.lns {
		if !want[ip] {
			_ = l.Close()
			delete(r.lns, ip)
		}
	}
	for ip := range want {
		if r.lns[ip] != nil {
			continue
		}
		l, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(s.port)))
		if err != nil && s.port != 0 && len(r.lns) == 0 {
			// Another program has the saved port (the system reserved it, on
			// Windows): choose a new one. Paired devices learn it from
			// discovery or from their next session. If the address itself is
			// the problem this fails too and the port stays.
			l, err = net.Listen("tcp", net.JoinHostPort(ip, "0"))
		}
		if err != nil {
			s.log.Debug("cannot listen for direct connections", "err", err)
			continue
		}
		s.port = l.Addr().(*net.TCPAddr).Port
		r.lns[ip] = l
		go func() { _ = r.srv.Serve(tls.NewListener(l, r.tls)) }()
	}
	port, n := s.port, len(r.lns)
	s.mu.Unlock()
	if port != before {
		s.log.Info("accepting paired devices on the local network", "port", port, "addresses", n)
		s.o.OnPort(port)
	}
}

// certSource makes the Hub's certificate and renews it while running.
func certSource(key ed25519.PrivateKey) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	var mu sync.Mutex
	var cert *tls.Certificate
	var made time.Time
	return func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if cert == nil || now.Sub(made) > certRenew || now.Before(made) {
			c, err := pairing.Certificate(key, now)
			if err != nil {
				return nil, err
			}
			cert, made = &c, now
		}
		return cert, nil
	}
}

// Send writes a message to the connection m.To.
func (s *Server) Send(ctx context.Context, m proto.RelayMsg) error {
	s.mu.Lock()
	c := s.conns[m.To]
	s.mu.Unlock()
	if c == nil {
		return errors.New("direct: connection closed")
	}
	return write(ctx, c.ws, m)
}

func write(ctx context.Context, ws *websocket.Conn, m proto.RelayMsg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return ws.Write(wctx, websocket.MessageText, b)
}

func read(ctx context.Context, ws *websocket.Conn) (proto.RelayMsg, error) {
	var m proto.RelayMsg
	typ, b, err := ws.Read(ctx)
	if err != nil {
		return m, err
	}
	if typ != websocket.MessageText {
		return m, errors.New("direct: not a text message")
	}
	return m, json.Unmarshal(b, &m)
}

func (s *Server) allow(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, ts := range s.rate { // forget quiet addresses
		if now.Sub(ts[len(ts)-1]) >= time.Minute {
			delete(s.rate, k)
		}
	}
	keep := slices.DeleteFunc(s.rate[ip], func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	ok := len(keep) < perIPPerMinute
	if ok {
		keep = append(keep, now)
	}
	s.rate[ip] = keep
	return ok
}

// add registers a connection unless there are too many.
func (s *Server) add(r *run, c *conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	same := 0
	for _, x := range s.conns {
		if x.ip == c.ip {
			same++
		}
	}
	if s.run != r || len(s.conns) >= maxConns || same >= maxConnsPerIP {
		return false
	}
	s.conns[c.id] = c
	return true
}

func (s *Server) serve(ctx context.Context, r *run, w http.ResponseWriter, req *http.Request) {
	ip, _, _ := net.SplitHostPort(req.RemoteAddr)
	// A public source means someone forwarded this port on the router.
	if req.URL.Path != proto.RelayPath || !proto.DirectIP(net.ParseIP(ip)) {
		http.NotFound(w, req)
		return
	}
	ws, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(proto.MaxPacket)
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	c := &conn{id: proto.DirectConnPrefix + proto.B64(b), ip: ip, ws: ws}
	if !s.add(r, c) {
		_ = write(ctx, ws, proto.RelayMsg{T: proto.RelayError, Code: proto.RelayErrRate})
		return
	}
	defer func() {
		s.mu.Lock()
		delete(s.conns, c.id)
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, connLife)
	defer cancel()

	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)
	if write(ctx, ws, proto.RelayMsg{T: proto.RelayChallenge, Nonce: proto.B64(nonce), Proto: proto.Version}) != nil {
		return
	}
	hctx, hc := context.WithTimeout(ctx, helloWithin)
	m, err := read(hctx, ws)
	hc()
	if err != nil {
		return
	}
	if m.T != proto.RelayClient { // Hubs do not sign in here
		_ = write(ctx, ws, proto.RelayMsg{T: proto.RelayError, Code: proto.RelayErrBad})
		return
	}
	if write(ctx, ws, proto.RelayMsg{T: proto.RelayReady, Conn: c.id}) != nil {
		return
	}
	self := proto.ID(r.key.Public().(ed25519.PublicKey))
	for {
		m, err := read(ctx, ws)
		if err != nil {
			return
		}
		code := ""
		switch {
		case !s.allow(ip):
			code = proto.RelayErrRate
		case m.T != proto.RelaySignal || m.Session == "" || len(m.Packet) == 0:
			code = proto.RelayErrBad
		case m.To != self:
			code = proto.RelayErrUnavailable
		}
		if code != "" {
			if write(ctx, ws, proto.RelayMsg{T: proto.RelayError, Code: code, Session: m.Session}) != nil {
				return
			}
			continue
		}
		s.o.OnMsg(proto.RelayMsg{T: proto.RelaySignal, From: c.id, Session: m.Session, Packet: m.Packet})
	}
}
