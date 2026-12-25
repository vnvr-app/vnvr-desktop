package app

// Receiving an installer's handover package (docs/reference/handover.md):
// the receive code, the port that waits for the package on the local network,
// opening a pasted link or a .vnvrh file, and keeping the code until a package
// is accepted or the code expires. What a package would change, and applying
// it, is in handover_import.go. Nothing is imported without
// handover.receive.apply.

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/netutil"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Methods of receiving a handover. All are for apps on this computer only:
// none is in proto.RemoteMethods.
const (
	MethodReceiveStart   = "handover.receive.start"
	MethodReceiveStop    = "handover.receive.stop"
	MethodReceiveOpen    = "handover.receive.open"
	MethodReceivePreview = "handover.receive.preview"
	MethodReceiveApply   = "handover.receive.apply"
	MethodReceiveDiscard = "handover.receive.discard"
	// NotifyReceive says a package arrived or the code is no longer valid.
	NotifyReceive = "handover.receive.changed"
)

const (
	vaultReceiveCode = "handover/receive"
	maxLANAddrs      = 8
	maxLANConns      = 8
)

// HandoverStartParams are the params of handover.receive.start.
type HandoverStartParams struct {
	// Long asks for a code that lives 24 hours (to send as a link) instead
	// of 10 minutes; used only when a new code is made.
	Long bool `json:"long,omitempty"`
	// Fresh replaces a code that is still valid. Packages made for the old
	// one can no longer be opened.
	Fresh bool `json:"fresh,omitempty"`
}

// HandoverCode is the receive code to show.
type HandoverCode struct {
	Link        string `json:"link"`
	QR          string `json:"qr"` // SVG path, one unit per module
	QRSize      int    `json:"qrSize"`
	Fingerprint string `json:"fingerprint"`
	Exp         int64  `json:"exp"` // unix seconds
	Long        bool   `json:"long"`
	// Listening is true while a package can arrive over the local network,
	// on Port.
	Listening bool `json:"listening"`
	Port      int  `json:"port,omitempty"`
	// Pending is true when a package is waiting to be confirmed.
	Pending bool `json:"pending"`
}

// HandoverOpenParams is the content of a .vnvrh file or a vnvr://handover
// link.
type HandoverOpenParams struct {
	Data string `json:"data"`
}

// HandoverPreviewResult is the answer of handover.receive.preview.
type HandoverPreviewResult struct {
	Preview *HandoverPreview `json:"preview,omitempty"`
}

var (
	errNoReceiveCode  = rpc.NewError(rpc.CodeInvalid, "Open Receive handover to make a receive code first")
	errNoPackage      = rpc.NewError(rpc.CodeNotFound, "No handover package is waiting")
	errReceivePending = errors.New("a package is already waiting")
)

// receiveCode is the code being shown, kept in the vault until it expires or
// a package made for it is accepted.
type receiveCode struct {
	Secret string `json:"secret"`
	Exp    int64  `json:"exp"`
	Name   string `json:"name"`
	Long   bool   `json:"long"`
	Port   int    `json:"port"` // the port named in the code; 0 none
	LAN    []string
}

type receiver struct {
	mu sync.Mutex
	// server is set while the port is open; gen counts openings, so a
	// connection that closes does not stop a later one.
	server  *http.Server
	gen     int
	timer   *time.Timer
	pending *pendingImport

	// apply serialises handover.receive.apply.
	apply sync.Mutex
	// probes are the device checks that follow an import.
	probes sync.WaitGroup
	ctx    context.Context
	cancel context.CancelFunc
}

func (a *App) registerReceive(s *rpc.Server) {
	a.recv.ctx, a.recv.cancel = context.WithCancel(context.Background())
	s.Handle(MethodReceiveStart, a.receiveStart)
	s.Handle(MethodReceiveStop, a.receiveStop)
	s.Handle(MethodReceiveOpen, a.receiveOpen)
	s.Handle(MethodReceivePreview, a.receivePreview)
	s.Handle(MethodReceiveApply, a.receiveApply)
	s.Handle(MethodReceiveDiscard, a.receiveDiscard)
}

func (a *App) closeReceive() {
	a.recv.mu.Lock()
	a.stopListening()
	a.recv.pending = nil
	a.recv.mu.Unlock()
	if a.recv.cancel != nil {
		a.recv.cancel()
	}
	a.recv.probes.Wait()
}

// WaitImports waits for the device checks that follow an import (tests).
func (a *App) WaitImports() { a.recv.probes.Wait() }

func (a *App) now() time.Time {
	if a.d.Now != nil {
		return a.d.Now()
	}
	return time.Now()
}

// loadCode returns the stored receive code while it is valid; an expired one
// is deleted with its key.
func (a *App) loadCode() (*receiveCode, ed25519.PrivateKey, error) {
	b, err := a.d.Vault.Get(vaultReceiveCode)
	if errors.Is(err, vault.ErrNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var c receiveCode
	if json.Unmarshal(b, &c) != nil || a.now().Unix() > c.Exp {
		return nil, nil, a.d.Vault.Delete(vaultReceiveCode)
	}
	key, err := handover.Key(c.Secret)
	if err != nil {
		return nil, nil, a.d.Vault.Delete(vaultReceiveCode)
	}
	return &c, key, nil
}

func (a *App) saveCode(c *receiveCode) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return a.d.Vault.Put(vaultReceiveCode, b)
}

func (a *App) receiveStart(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	var p HandoverStartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.recv.mu.Lock()
	defer a.recv.mu.Unlock()
	c, key, err := a.loadCode()
	if err != nil {
		return nil, err
	}
	a.stopListening()
	var listeners []net.Listener
	if c == nil || p.Fresh {
		a.recv.pending = nil // made for the code that is replaced
		ttl := handover.DefaultCodeTTL
		if p.Long {
			ttl = handover.MaxCodeTTL
		}
		name, _ := os.Hostname()
		name = strings.TrimSuffix(name, ".local")
		link, secret, err := handover.NewReceiveCode(name, ttl, a.now())
		if err != nil {
			return nil, err
		}
		if key, err = handover.Key(secret); err != nil {
			return nil, err
		}
		c = &receiveCode{Secret: secret, Exp: link.Exp, Name: link.Name, Long: p.Long}
		listeners, c.Port, c.LAN = a.listen(0)
		if err := a.saveCode(c); err != nil {
			closeAll(listeners)
			return nil, err
		}
	} else if c.Port != 0 {
		// The code already names a port; only that one will do.
		listeners, _, _ = a.listen(c.Port)
	}

	link := handover.ReceiveLink{Pub: key.Public().(ed25519.PublicKey), Exp: c.Exp, Name: c.Name, LAN: c.LAN}
	res := HandoverCode{
		Link: link.String(), Fingerprint: handover.Fingerprint(link.Pub), Exp: c.Exp, Long: c.Long,
		Pending: a.recv.pending != nil,
	}
	if res.QR, res.QRSize, err = pairing.QRPath(res.Link); err != nil {
		closeAll(listeners)
		return nil, err
	}
	if len(listeners) > 0 {
		if err := a.serve(listeners, key, c); err != nil {
			closeAll(listeners)
			return nil, err
		}
		res.Listening, res.Port = true, c.Port
		gen := a.recv.gen
		// The port is open only while the app that asked is there.
		x.OnClose(func() {
			a.recv.mu.Lock()
			defer a.recv.mu.Unlock()
			if a.recv.gen == gen {
				a.stopListening()
			}
		})
	}
	return res, nil
}

func (a *App) receiveStop(context.Context, *rpc.Session, json.RawMessage) (any, error) {
	a.recv.mu.Lock()
	defer a.recv.mu.Unlock()
	a.stopListening()
	return struct{}{}, nil
}

// lanAddrs are this computer's addresses on local networks.
func lanAddrs() []netip.Addr {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, ad := range addrs {
			p, err := netip.ParsePrefix(ad.String())
			if err != nil {
				continue
			}
			if ip := p.Addr().Unmap(); ip.Is4() && (ip.IsPrivate() || ip.IsLinkLocalUnicast()) && len(out) < maxLANAddrs {
				out = append(out, ip)
			}
		}
	}
	return out
}

// listen opens the same port on every local address (never on all
// interfaces). port 0 picks one. lan is what goes into the code: the private
// addresses that are listened on.
func (a *App) listen(port int) (listeners []net.Listener, used int, lan []string) {
	addrs := lanAddrs
	if a.d.HandoverAddrs != nil {
		addrs = a.d.HandoverAddrs
	}
	used = port
	for _, ip := range addrs() {
		l, err := net.Listen("tcp", net.JoinHostPort(ip.String(), strconv.Itoa(used)))
		if err != nil {
			a.log.Info("handover: cannot listen", "err", rpc.Redact(err.Error()))
			continue
		}
		used = l.Addr().(*net.TCPAddr).Port
		listeners = append(listeners, netutil.LimitListener(l, maxLANConns))
		if ip.IsPrivate() || ip.IsLinkLocalUnicast() {
			lan = append(lan, netip.AddrPortFrom(ip, uint16(used)).String())
		}
	}
	if len(listeners) == 0 {
		return nil, 0, nil
	}
	return listeners, used, lan
}

func closeAll(ls []net.Listener) {
	for _, l := range ls {
		_ = l.Close()
	}
}

// serve answers on the listeners until stopListening, at the latest when the
// code expires. Call with recv.mu held.
func (a *App) serve(listeners []net.Listener, key ed25519.PrivateKey, c *receiveCode) error {
	exp := time.Unix(c.Exp, 0)
	cert, err := handover.Certificate(key, exp)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           http.HandlerFunc(a.receiveHTTP),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       10 * time.Second,
		MaxHeaderBytes:    8 << 10,
		// TLS and protocol noise from the network is not worth a log line.
		ErrorLog:  slog.NewLogLogger(slog.DiscardHandler, slog.LevelDebug),
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}},
	}
	for _, l := range listeners {
		go func() { _ = srv.ServeTLS(l, "", "") }()
	}
	a.recv.server = srv
	a.recv.gen++
	gen := a.recv.gen
	a.recv.timer = time.AfterFunc(exp.Sub(a.now())+time.Second, func() {
		a.recv.mu.Lock()
		expired := a.recv.gen == gen && a.recv.server != nil
		if expired {
			a.stopListening()
		}
		a.recv.mu.Unlock()
		if expired {
			a.notify(NotifyReceive, struct{}{})
		}
	})
	return nil
}

// stopListening closes the port. Call with recv.mu held. The close runs on
// its own: a request being answered waits for recv.mu.
func (a *App) stopListening() {
	if a.recv.timer != nil {
		a.recv.timer.Stop()
		a.recv.timer = nil
	}
	if srv := a.recv.server; srv != nil {
		a.recv.server = nil
		_ = srv.Close()
	}
}

// receiveHTTP takes a package from the local network. It only stores one that
// opens with the receive key; accepting it is for a person at this computer.
func (a *App) receiveHTTP(w http.ResponseWriter, r *http.Request) {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	ip := from.Addr().Unmap()
	if err != nil || !(ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback()) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if r.URL.Path != handover.LANPath || r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, handover.MaxPacket))
	if err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
		return
	}
	_, err = a.takePackage(string(body), false)
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"received"}`)
		a.log.Info("handover: package received over the network")
		a.notify(NotifyReceive, struct{}{})
	case errors.Is(err, errReceivePending):
		w.WriteHeader(http.StatusConflict)
	case errors.Is(err, errNoReceiveCode), errors.Is(err, handover.ErrCodeExpired):
		w.WriteHeader(http.StatusGone)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

// takePackage opens a package with the receive key and keeps it until it is
// accepted or discarded. replace says a person chose it on this computer, so
// it takes the place of one that is waiting; the network never does that.
func (a *App) takePackage(data string, replace bool) (*pendingImport, error) {
	pkt, err := handover.ParsePacket(data)
	if err != nil {
		return nil, err
	}
	a.recv.mu.Lock()
	defer a.recv.mu.Unlock()
	c, key, err := a.loadCode()
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, errNoReceiveCode
	}
	payload, sender, err := handover.Open(key, pkt, a.now())
	if err != nil {
		return nil, err
	}
	if p := a.recv.pending; p != nil {
		if p.nonce == pkt.Nonce {
			return p, nil // the same package sent again
		}
		if !replace {
			return nil, errReceivePending
		}
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	a.recv.pending = &pendingImport{
		id: id, nonce: pkt.Nonce, payload: payload,
		installerKey: proto.B64(sender), fingerprint: handover.Fingerprint(sender),
		receiver: handover.Fingerprint(key.Public().(ed25519.PublicKey)),
	}
	return a.recv.pending, nil
}

// handoverError gives the protocol's errors to the UI, whose message keys
// they are.
func handoverError(err error) error {
	for _, e := range []error{handover.ErrNewer, handover.ErrDamaged, handover.ErrSignature, handover.ErrRecipient,
		handover.ErrExpired, handover.ErrTooLarge, handover.ErrCodeExpired} {
		if errors.Is(err, e) {
			return rpc.NewError(rpc.CodeInvalid, e.Error())
		}
	}
	return err
}

func (a *App) receiveOpen(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p HandoverOpenParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	imp, err := a.takePackage(p.Data, true)
	if err != nil {
		return nil, handoverError(err)
	}
	return a.preview(ctx, imp)
}

func (a *App) pendingImport() *pendingImport {
	a.recv.mu.Lock()
	defer a.recv.mu.Unlock()
	p := a.recv.pending
	if p != nil && a.now().Unix() > p.payload.Exp {
		a.recv.pending, p = nil, nil
	}
	return p
}

func (a *App) receivePreview(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	imp := a.pendingImport()
	if imp == nil {
		return HandoverPreviewResult{}, nil
	}
	pv, err := a.preview(ctx, imp)
	if err != nil {
		return nil, err
	}
	return HandoverPreviewResult{Preview: pv}, nil
}

func (a *App) receiveDiscard(context.Context, *rpc.Session, json.RawMessage) (any, error) {
	a.recv.mu.Lock()
	defer a.recv.mu.Unlock()
	a.recv.pending = nil
	return struct{}{}, nil
}

// finishImport uses up the receive code: its key is deleted and the port
// closed.
func (a *App) finishImport(imp *pendingImport) {
	a.recv.mu.Lock()
	defer a.recv.mu.Unlock()
	if a.recv.pending != imp {
		return
	}
	a.recv.pending = nil
	a.stopListening()
	if err := a.d.Vault.Delete(vaultReceiveCode); err != nil {
		a.log.Warn("handover: the receive code was not deleted", "err", rpc.Redact(err.Error()))
	}
}
