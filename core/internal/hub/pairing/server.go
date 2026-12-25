// Package pairing pairs a client with this Hub in the LAN
// (docs/reference/hub-protocol.md): a one-time link with a 5-minute token, an HTTPS
// port open only meanwhile and only on private addresses, a TLS certificate
// made from the Hub key (clients pin it), and the owner's confirmation after
// comparing the SAS code on both screens. Pair is the client side.
package pairing

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Options configures a Server.
type Options struct {
	Key     ed25519.PrivateKey
	Clients store.HubClients
	// HubName and Relay are read when a pairing starts and when it completes.
	HubName func() string
	Relay   func() string
	// Direct lists the direct signaling addresses for the grant. Optional.
	Direct func() []string
	// OnChange is called (without locks held) whenever State changes.
	OnChange func()
	// Addrs lists the addresses to listen on; default: every private IPv4
	// address of an up, non-loopback interface.
	Addrs func() ([]net.IP, error)
	// Decorate may change a new client before it is stored (installer
	// mode tags it). Optional.
	Decorate func(c *store.HubClient)
	// OnPaired is told about each client paired (after the grant is sent).
	OnPaired func(c store.HubClient)
	// OnHandover runs after a handover pairing stored the new owner and
	// before the grant is sent: it removes or limits every other client.
	// keep is the owner's answer to the maintenance request.
	OnHandover func(ctx context.Context, owner store.HubClient, keep bool, days int) (proto.HandoverGrant, error)
	Now        func() time.Time
	TTL        time.Duration // proto.PairTTL
	Wait       time.Duration // how long the owner has to confirm (2 min)
	Logger     *slog.Logger
}

// Ask is a client waiting for the owner's confirmation.
type Ask struct {
	Name, Platform, SAS string
	// Maintenance is the client's answer to a handover's maintenance
	// request (nil when not a handover or none was asked).
	Maintenance *bool
}

// Handover is an open handover pairing (StartHandover).
type Handover struct {
	MaintenanceDays int
	Installer       string
	Allowed         *bool                // the client's answer to the maintenance request
	Result          *proto.HandoverGrant // set once done
}

// State is the open (or just finished) pairing.
type State struct {
	Link      string
	QR        string // SVG path data
	QRSize    int
	ExpiresAt time.Time
	Role      proto.Role
	Channels  []proto.Chan
	Request   *Ask
	Done      *store.HubClient
	Handover  *Handover
}

// Errors.
var (
	ErrNoAddress = errors.New("pairing: no private network address on this computer")
	ErrNoRequest = errors.New("pairing: no device is waiting")
)

// Server runs pairings, one at a time.
type Server struct {
	o   Options
	log *slog.Logger

	mu      sync.Mutex
	st      *State
	token   []byte
	used    bool
	lns     []net.Listener
	srv     *http.Server
	expire  *time.Timer
	decide  chan bool // the owner's answer for the waiting request
	rate    map[string][]time.Time
	session int // increases with each Start; stale callbacks compare it
}

// New returns a Server; nothing listens until Start.
func New(o Options) *Server {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.TTL <= 0 {
		o.TTL = proto.PairTTL
	}
	if o.Wait <= 0 {
		o.Wait = 2 * time.Minute
	}
	if o.Addrs == nil {
		o.Addrs = PrivateAddrs
	}
	if o.HubName == nil {
		o.HubName = func() string { return "" }
	}
	if o.Relay == nil {
		o.Relay = func() string { return "" }
	}
	if o.Direct == nil {
		o.Direct = func() []string { return nil }
	}
	return &Server{o: o, log: o.Logger.With("component", "pairing")}
}

// PrivateAddrs returns the private IPv4 addresses of up interfaces.
func PrivateAddrs() ([]net.IP, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var out []net.IP
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := ifc.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ip4 := ipn.IP.To4(); ip4 != nil && ip4.IsPrivate() {
				out = append(out, ip4)
			}
		}
	}
	return out, nil
}

// State returns a copy of the pairing state, nil when none.
func (s *Server) State() *State {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil {
		return nil
	}
	c := *s.st
	return &c
}

func (s *Server) changed() {
	if s.o.OnChange != nil {
		s.o.OnChange()
	}
}

// Start opens a new pairing for role and channels, replacing any open one.
func (s *Server) Start(role proto.Role, channels []proto.Chan) (*State, error) {
	return s.start(role, channels, nil)
}

// StartHandover opens a handover pairing: the client becomes the owner and
// OnHandover limits every other client. days (0, 7, 30 or 90) is how long
// the installer asks to keep maintenance access.
func (s *Server) StartHandover(days int, installer string) (*State, error) {
	if s.o.OnHandover == nil {
		return nil, errors.New("pairing: handover not configured")
	}
	ok := false
	for _, c := range proto.MaintenanceChoices {
		ok = ok || c == days
	}
	if !ok {
		return nil, errors.New("pairing: invalid maintenance days")
	}
	return s.start(proto.RoleOwner, nil, &Handover{MaintenanceDays: days, Installer: truncate(strings.TrimSpace(installer), 64)})
}

func (s *Server) start(role proto.Role, channels []proto.Chan, ho *Handover) (*State, error) {
	if !role.Valid() {
		return nil, errors.New("pairing: invalid role")
	}
	ips, err := s.o.Addrs()
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, ErrNoAddress
	}
	cert, err := Certificate(s.o.Key, s.o.Now())
	if err != nil {
		return nil, err
	}
	token := make([]byte, proto.TokenSize)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	s.Cancel()

	var lns []net.Listener
	var lan []string
	for _, ip := range ips {
		if len(lns) == 8 {
			break
		}
		l, err := net.Listen("tcp", net.JoinHostPort(ip.String(), "0"))
		if err != nil {
			s.log.Warn("pairing: cannot listen", "err", err)
			continue
		}
		lns = append(lns, l)
		lan = append(lan, l.Addr().String())
	}
	if len(lns) == 0 {
		return nil, ErrNoAddress
	}
	pub := s.o.Key.Public().(ed25519.PublicKey)
	pl := proto.PairLink{HubID: proto.ID(pub), HubPub: pub, Token: token, LAN: lan, Name: s.o.HubName()}
	if ho != nil {
		pl.Handover, pl.MaintenanceDays, pl.Installer = true, ho.MaintenanceDays, ho.Installer
	}
	link := pl.String()
	path, size, err := QRPath(link)
	if err != nil {
		for _, l := range lns {
			l.Close()
		}
		return nil, err
	}
	tcfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}}
	mux := http.NewServeMux()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ErrorLog: nil, TLSConfig: tcfg}

	s.mu.Lock()
	s.session++
	sess := s.session
	s.st = &State{Link: link, QR: path, QRSize: size, ExpiresAt: s.o.Now().Add(s.o.TTL), Role: role, Channels: channels, Handover: ho}
	s.token, s.used, s.lns, s.srv = token, false, lns, srv
	s.decide = make(chan bool, 1)
	s.rate = map[string][]time.Time{}
	s.expire = time.AfterFunc(s.o.TTL, func() { s.close(sess, true) })
	st := *s.st
	s.mu.Unlock()

	mux.HandleFunc("POST "+proto.PathPair, func(w http.ResponseWriter, r *http.Request) { s.handlePair(w, r, sess) })
	for _, l := range lns {
		go func(l net.Listener) { _ = srv.Serve(tls.NewListener(l, tcfg)) }(l)
	}
	s.log.Info("pairing open", "addresses", len(lns), "role", string(role))
	s.changed()
	return &st, nil
}

// Cancel closes the pairing (and refuses a waiting request).
func (s *Server) Cancel() {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	s.close(sess, true)
}

// close stops listening. clear also forgets the state (Done included).
func (s *Server) close(sess int, clear bool) {
	s.mu.Lock()
	if sess != s.session {
		s.mu.Unlock()
		return
	}
	had := s.st != nil
	if s.expire != nil {
		s.expire.Stop()
		s.expire = nil
	}
	select {
	case s.decide <- false:
	default:
	}
	lns, srv := s.lns, s.srv
	s.lns, s.srv, s.token = nil, nil, nil
	if clear {
		s.st = nil
	}
	s.mu.Unlock()
	for _, l := range lns {
		l.Close()
	}
	if srv != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(ctx)
		}()
	}
	if had {
		s.changed()
	}
}

// Confirm answers the waiting request.
func (s *Server) Confirm(accept bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st == nil || s.st.Request == nil {
		return ErrNoRequest
	}
	select {
	case s.decide <- accept:
		return nil
	default:
		return ErrNoRequest
	}
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(proto.PairError{Code: code, Message: msg})
}

func (s *Server) allow(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	var keep []time.Time
	for _, t := range s.rate[ip] {
		if now.Sub(t) < time.Minute {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 10 {
		s.rate[ip] = keep
		return false
	}
	s.rate[ip] = append(keep, now)
	return true
}

func (s *Server) handlePair(w http.ResponseWriter, r *http.Request, sess int) {
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !s.allow(ip) {
		writeErr(w, http.StatusTooManyRequests, proto.PairErrBad, "Too many requests")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<10+1))
	if err != nil || len(body) > 4<<10 {
		writeErr(w, http.StatusBadRequest, proto.PairErrBad, "Bad request")
		return
	}
	var req proto.PairRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeErr(w, http.StatusBadRequest, proto.PairErrBad, "Bad request")
		return
	}
	hubPub := s.o.Key.Public().(ed25519.PublicKey)
	clientPub, tok, err := proto.VerifyPairRequest(req, proto.ID(hubPub))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, proto.PairErrToken, "Invalid pairing link")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 {
		name = truncate(name, 64)
		if name == "" {
			name = "Device"
		}
	}
	switch req.Platform {
	case proto.PlatformDesktop, proto.PlatformIOS, proto.PlatformAndroid, proto.PlatformHub:
	default:
		writeErr(w, http.StatusBadRequest, proto.PairErrBad, "Bad request")
		return
	}

	// The token is spent by the first valid request, whatever happens next.
	s.mu.Lock()
	if sess != s.session || s.st == nil || s.token == nil || s.used ||
		subtle.ConstantTimeCompare(tok, s.token) != 1 || !s.o.Now().Before(s.st.ExpiresAt) {
		s.mu.Unlock()
		writeErr(w, http.StatusUnauthorized, proto.PairErrToken, "Invalid pairing link")
		return
	}
	if s.st.Request != nil {
		s.mu.Unlock()
		writeErr(w, http.StatusConflict, proto.PairErrBusy, "Another device is waiting")
		return
	}
	s.used = true
	ho := s.st.Handover
	ask := &Ask{Name: name, Platform: req.Platform, SAS: proto.SAS(hubPub, clientPub, tok)}
	keep := false
	if ho != nil && ho.MaintenanceDays > 0 {
		keep = req.Maintenance != nil && *req.Maintenance
		ask.Maintenance = &keep
		h := *ho
		h.Allowed = &keep
		s.st.Handover = &h
	}
	s.st.Request = ask
	role, chans := s.st.Role, s.st.Channels
	decide := s.decide
	if s.expire != nil { // give the owner time to answer even near the end
		s.expire.Stop()
		s.expire = nil
	}
	s.mu.Unlock()
	s.log.Info("pairing request waiting for confirmation", "platform", req.Platform)
	s.changed()

	var ok bool
	timer := time.NewTimer(s.o.Wait)
	defer timer.Stop()
	timedOut := false
	select {
	case ok = <-decide:
	case <-timer.C:
		timedOut = true
	case <-r.Context().Done():
	}
	if !ok {
		s.close(sess, true)
		if timedOut {
			writeErr(w, http.StatusRequestTimeout, proto.PairErrTimeout, "Not confirmed on the Hub in time")
		} else {
			writeErr(w, http.StatusForbidden, proto.PairErrRejected, "Rejected on the Hub")
		}
		s.log.Info("pairing request refused", "timeout", timedOut)
		return
	}

	now := s.o.Now()
	c := store.HubClient{ID: proto.ID(clientPub), Pub: clientPub, Name: name, Platform: req.Platform,
		Role: string(role), PairedAt: now}
	for _, ch := range chans {
		c.Channels = append(c.Channels, store.HubChan{DeviceID: ch.DeviceID, Channel: ch.Channel})
	}
	if ho == nil && s.o.Decorate != nil {
		s.o.Decorate(&c)
	}
	if err := s.o.Clients.PutHubClient(r.Context(), c); err != nil {
		s.log.Error("pairing: cannot store client", "err", err)
		s.close(sess, true)
		writeErr(w, http.StatusInternalServerError, proto.PairErrBad, "Internal error")
		return
	}
	var hg *proto.HandoverGrant
	if ho != nil {
		res, err := s.o.OnHandover(context.WithoutCancel(r.Context()), c, keep, ho.MaintenanceDays)
		if err != nil {
			// The new owner is stored; the old clients may still be there.
			// Say so to the client rather than pretend the handover is done.
			s.log.Error("pairing: handover incomplete", "err", err)
			s.close(sess, true)
			writeErr(w, http.StatusInternalServerError, proto.PairErrBad, "Handover incomplete; try again on the Hub")
			return
		}
		hg = &res
	}
	resp, err := proto.SignGrant(proto.PairGrant{V: proto.Version, HubID: proto.ID(hubPub), HubPub: proto.B64(hubPub),
		HubName: s.o.HubName(), ClientID: c.ID, Role: role, Channels: chans, Relay: s.o.Relay(), Direct: s.o.Direct(), TS: now.Unix(), Handover: hg}, s.o.Key)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, proto.PairErrBad, "Internal error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
	s.mu.Lock()
	if sess == s.session && s.st != nil {
		s.st.Request = nil
		s.st.Done = &c
		if s.st.Handover != nil && hg != nil {
			h := *s.st.Handover
			h.Result = hg
			s.st.Handover = &h
		}
	}
	s.mu.Unlock()
	s.log.Info("device paired", "client", c.ID, "role", c.Role)
	if s.o.OnPaired != nil {
		s.o.OnPaired(c)
	}
	s.close(sess, false)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Certificate makes a self-signed TLS certificate whose key is the Hub key.
func Certificate(key ed25519.PrivateKey, now time.Time) (tls.Certificate, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return tls.Certificate{}, err
	}
	pub := key.Public().(ed25519.PublicKey)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "vnvr-hub-" + proto.ID(pub)},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// qrPath renders text as SVG path data, one unit per module.
func QRPath(text string) (string, int, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if !c.Black(x, y) {
				continue
			}
			// Merge runs of dark modules in a row into one rectangle.
			run := 1
			for x+run < c.Size && c.Black(x+run, y) {
				run++
			}
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", x, y, run, run)
			x += run - 1
		}
	}
	return b.String(), c.Size, nil
}
