// Package session is the client side of a remote session
// (docs/reference/hub-protocol.md): it signals through the relay with sealed packets,
// trusts only answers signed by the pinned Hub key, connects a Pion
// PeerConnection, speaks JSON-RPC on the "rpc" channel and receives fMP4 on
// "media:<trackId>" channels. The desktop's "Connect to another Hub" role
// (package client) and the tests use it.
package session

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/dc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/relayclient"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/rtc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Options of Dial.
type Options struct {
	Key    ed25519.PrivateKey // this client's key
	HubPub ed25519.PublicKey  // pinned at pairing
	Relay  string             // relay base URL; "": the Hub is LAN only
	// Direct lists addresses ("ip:port") to try before the relay
	// (docs/reference/hub-discovery.md), and Find looks for more on the local network
	// until its context ends. Both optional.
	Direct []string
	Find   func(ctx context.Context) <-chan string
	Client string // e.g. "vnvr-desktop/0.3.0"
	// ForceRelay uses TURN only (iceTransportPolicy "relay"), for testing.
	ForceRelay bool
	Logger     *slog.Logger
	Now        func() time.Time
	// Timeout bounds the whole dial (30 s).
	Timeout time.Duration
	// API is the Pion API to use (nil: rtc.NewAPI()). The mobile bridge
	// passes one with an interface filter.
	API *webrtc.API
}

// Dial errors.
var (
	ErrNotPaired   = errors.New("session: this device is not paired with the Hub (revoked?)")
	ErrClock       = errors.New("session: the clocks of the two computers differ by more than 60 s")
	ErrBusy        = errors.New("session: the Hub has too many remote sessions")
	ErrDisabled    = errors.New("session: remote access is off on the Hub")
	ErrUnavailable = errors.New("session: the Hub is offline")
	ErrRelay       = errors.New("session: cannot reach the relay")
	ErrConnect     = errors.New("session: no network path to the Hub")
	ErrNotLocal    = errors.New("session: the Hub accepts devices on its own network only and is not on this one")
	ErrForged      = errors.New("session: an answer was not signed by the Hub")
)

// Session is an open remote session.
type Session struct {
	RPC   *rpc.Client
	Hello proto.HelloResult

	pc        *webrtc.PeerConnection
	closed    chan struct{}
	closeOnce sync.Once
	mu        sync.Mutex
	reason    string
	notes     chan rpc.Notification
}

// Done is closed when the session ends.
func (s *Session) Done() <-chan struct{} { return s.closed }

// Reason is why the Hub ended the session ("revoked", "closed", ...), or "".
func (s *Session) Reason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reason
}

// Notifications are the Hub's notifications except session.closed.
func (s *Session) Notifications() <-chan rpc.Notification { return s.notes }

// Path is the network path and round-trip time.
func (s *Session) Path() (string, int) { return rtc.Path(s.pc) }

// Close ends the session.
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		close(s.closed)
		_ = s.pc.Close()
	})
}

type exchange struct {
	c      *relayclient.Conn
	o      Options
	sess   string
	replay proto.Replay
}

func (x *exchange) send(ctx context.Context, sig proto.Signal) error {
	sig.Session, sig.TS = x.sess, x.o.Now().Unix()
	b, _ := json.Marshal(sig)
	p, err := proto.Seal(x.o.Key, x.o.HubPub, b, rand.Reader)
	if err != nil {
		return err
	}
	pb, _ := json.Marshal(p)
	return x.c.Send(ctx, proto.RelayMsg{T: proto.RelaySignal, To: proto.ID(x.o.HubPub), Session: x.sess, Packet: pb})
}

// recv waits for the Hub's next signal of this session. Packets not signed
// by the pinned Hub key are refused.
func (x *exchange) recv(ctx context.Context) (proto.Signal, proto.RelayMsg, error) {
	for {
		m, err := x.c.Recv(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return proto.Signal{}, proto.RelayMsg{}, ErrConnect
			}
			return proto.Signal{}, proto.RelayMsg{}, ErrRelay
		}
		if m.Session != "" && m.Session != x.sess {
			continue
		}
		switch m.T {
		case proto.RelayError:
			if m.Code == proto.RelayErrUnavailable {
				return proto.Signal{}, proto.RelayMsg{}, ErrUnavailable
			}
			return proto.Signal{}, proto.RelayMsg{}, fmt.Errorf("%w (%s)", ErrRelay, m.Code)
		case proto.RelaySignal:
		default:
			continue
		}
		var p proto.Packet
		if json.Unmarshal(m.Packet, &p) != nil {
			return proto.Signal{}, proto.RelayMsg{}, ErrForged
		}
		pt, spk, err := proto.Open(x.o.Key, &p)
		if err != nil || !spk.Equal(x.o.HubPub) {
			return proto.Signal{}, proto.RelayMsg{}, ErrForged
		}
		var sig proto.Signal
		if json.Unmarshal(pt, &sig) != nil || sig.Session != x.sess {
			return proto.Signal{}, proto.RelayMsg{}, ErrForged
		}
		if proto.CheckTime(sig.TS, x.o.Now()) != nil {
			return proto.Signal{}, proto.RelayMsg{}, ErrClock
		}
		if x.replay.Check(p.Nonce, x.o.Now()) != nil {
			return proto.Signal{}, proto.RelayMsg{}, ErrForged
		}
		return sig, m, nil
	}
}

func rejectErr(reason string) error {
	switch reason {
	case proto.ReasonNotPaired:
		return ErrNotPaired
	case proto.ReasonClock:
		return ErrClock
	case proto.ReasonBusy:
		return ErrBusy
	case proto.ReasonDisabled:
		return ErrDisabled
	}
	return fmt.Errorf("session: refused by the Hub (%s)", reason)
}

// Dial opens a session to the Hub.
func Dial(ctx context.Context, o Options) (*Session, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()

	if !o.ForceRelay {
		if rc := dialDirect(ctx, o); rc != nil {
			dctx, dcancel := context.WithTimeout(ctx, directWithin)
			s, err := open(dctx, rc, o)
			dcancel()
			// The Hub itself refused: the relay would only repeat it.
			refused := errors.Is(err, ErrNotPaired) || errors.Is(err, ErrClock) || errors.Is(err, ErrBusy) || errors.Is(err, ErrDisabled)
			if err == nil || refused || o.Relay == "" {
				return s, err
			}
			o.Logger.Info("direct connection to the Hub failed, using the relay", "err", err)
		}
	}
	if o.Relay == "" {
		return nil, ErrNotLocal
	}
	rc, err := relayclient.Dial(ctx, o.Relay)
	if err != nil {
		return nil, ErrRelay
	}
	return open(ctx, rc, o)
}

const (
	directReady  = 1500 * time.Millisecond // to reach the Hub's direct port
	directWithin = 10 * time.Second        // for the whole session over it
)

// dialDirect tries every direct address at once and returns the first
// connection to the pinned Hub, or nil.
func dialDirect(ctx context.Context, o Options) *relayclient.Conn {
	addrs := proto.DirectAddrs(o.Direct)
	if len(addrs) == 0 && o.Find == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, directReady)
	defer cancel()
	var found <-chan string
	if o.Find != nil {
		found = o.Find(ctx)
	}
	res := make(chan *relayclient.Conn)
	tried := map[string]bool{}
	open := 0
	try := func(addr string) {
		if tried[addr] || len(tried) >= 2*proto.MaxDirectAddrs || len(proto.DirectAddrs([]string{addr})) == 0 {
			return
		}
		tried[addr] = true
		open++
		go func() {
			c, err := relayclient.DialDirect(ctx, addr, o.HubPub)
			if err != nil {
				c = nil
			}
			select {
			case res <- c:
			case <-ctx.Done():
				if c != nil {
					c.Close()
				}
			}
		}()
	}
	for _, a := range addrs {
		try(a)
	}
	for open > 0 || found != nil {
		select {
		case a, ok := <-found:
			if !ok {
				found = nil
				continue
			}
			try(a)
		case c := <-res:
			if c != nil {
				return c
			}
			open--
		case <-ctx.Done():
			return nil
		}
	}
	return nil
}

// open runs the signaling exchange over rc and connects. It closes rc.
func open(ctx context.Context, rc *relayclient.Conn, o Options) (*Session, error) {
	defer rc.Close() // only needed for signaling
	sid := make([]byte, 16)
	_, _ = rand.Read(sid)
	x := &exchange{c: rc, o: o, sess: proto.B64(sid)}

	if err := x.send(ctx, proto.Signal{Type: proto.SigConnect, Client: o.Client, OwnTURN: true}); err != nil {
		return nil, ErrRelay
	}
	sig, am, err := x.recv(ctx)
	if err != nil {
		return nil, err
	}
	ice := am.ICE
	if len(sig.ICE) > 0 {
		ice = sig.ICE // the Hub owner's own TURN
	}
	if sig.Type == proto.SigReject {
		return nil, rejectErr(sig.Reason)
	}
	if sig.Type != proto.SigAccept {
		return nil, ErrForged
	}

	cfg := webrtc.Configuration{}
	for _, s := range ice {
		cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{URLs: s.URLs, Username: s.Username, Credential: s.Credential})
	}
	if o.ForceRelay {
		cfg.ICETransportPolicy = webrtc.ICETransportPolicyRelay
	}
	api := o.API
	if api == nil {
		api = rtc.NewAPI()
	}
	cfg.ICEServers = rtc.PickTURN(ctx, cfg.ICEServers)
	pc, err := api.NewPeerConnection(cfg)
	if err != nil {
		return nil, err
	}
	s := &Session{pc: pc, closed: make(chan struct{}), notes: make(chan rpc.Notification, 64)}
	ok := false
	defer func() {
		if !ok {
			s.Close()
		}
	}()
	pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		if st == webrtc.PeerConnectionStateFailed || st == webrtc.PeerConnectionStateClosed {
			s.Close()
		}
	})
	rpcCh, err := pc.CreateDataChannel(proto.ChannelRPC, nil)
	if err != nil {
		return nil, err
	}
	rpcOpen := make(chan datachannel.ReadWriteCloser, 1)
	rpcCh.OnOpen(func() {
		if raw, err := rpcCh.Detach(); err == nil {
			rpcOpen <- raw
		}
	})
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return nil, err
	}
	gathered := rtc.Gather(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		return nil, err
	}
	gathered()
	if err := x.send(ctx, proto.Signal{Type: proto.SigOffer, SDP: pc.LocalDescription().SDP}); err != nil {
		return nil, ErrRelay
	}
	sig, _, err = x.recv(ctx)
	if err != nil {
		return nil, err
	}
	if sig.Type == proto.SigReject {
		return nil, rejectErr(sig.Reason)
	}
	if sig.Type != proto.SigAnswer {
		return nil, ErrForged
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: sig.SDP}); err != nil {
		return nil, ErrForged
	}
	var raw datachannel.ReadWriteCloser
	select {
	case raw = <-rpcOpen:
	case <-s.closed:
		return nil, ErrConnect
	case <-ctx.Done():
		return nil, ErrConnect
	}
	s.RPC = rpc.NewClient(dc.NewStream(rpcCh, raw), nil)
	go s.pump()
	if err := s.RPC.Call(ctx, "hello", proto.Hello{Proto: proto.Version, Client: o.Client, Caps: []string{proto.CapMSE}}, &s.Hello); err != nil {
		return nil, fmt.Errorf("session: hello: %w", err)
	}
	ok = true
	return s, nil
}

// pump forwards notifications and notices session.closed.
func (s *Session) pump() {
	defer close(s.notes)
	defer s.Close()
	for n := range s.RPC.Notifications {
		if n.Method == proto.NotifySessionClosed {
			var p proto.SessionClosed
			_ = recode(n.Params, &p)
			s.mu.Lock()
			s.reason = p.Reason
			s.mu.Unlock()
			continue
		}
		select {
		case s.notes <- n:
		default:
		}
	}
}

func recode(in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

// Media is one track's fMP4 stream.
type Media struct {
	ch   *webrtc.DataChannel
	raw  datachannel.ReadWriteCloser
	mime string
	asm  dc.Assembler
	buf  []byte
}

// OpenMedia opens the media channel of a track opened with live.open or
// playback.open and returns once the Hub sends the mime type.
func (s *Session) OpenMedia(ctx context.Context, trackID, codecs string) (*Media, error) {
	ch, err := s.pc.CreateDataChannel(proto.MediaLabel(trackID), nil)
	if err != nil {
		return nil, err
	}
	opened := make(chan datachannel.ReadWriteCloser, 1)
	ch.OnOpen(func() {
		if raw, err := ch.Detach(); err == nil {
			opened <- raw
		}
	})
	var raw datachannel.ReadWriteCloser
	select {
	case raw = <-opened:
	case <-ctx.Done():
		_ = ch.Close()
		return nil, ctx.Err()
	case <-s.closed:
		return nil, ErrConnect
	}
	b, _ := json.Marshal(proto.MediaOpen{Codecs: codecs})
	if _, err := raw.Write(append([]byte{proto.MediaOpenByte}, b...)); err != nil {
		raw.Close()
		return nil, err
	}
	m := &Media{ch: ch, raw: raw, buf: make([]byte, dc.ReadBuf)}
	type res struct {
		mime string
		err  error
	}
	done := make(chan res, 1)
	go func() {
		for {
			n, err := raw.Read(m.buf)
			if err != nil {
				done <- res{err: err}
				return
			}
			_, mime, err := m.asm.Add(m.buf[:n])
			if err != nil || mime != "" {
				done <- res{mime, err}
				return
			}
		}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			raw.Close()
			return nil, r.err
		}
		m.mime = r.mime
		return m, nil
	case <-ctx.Done():
		raw.Close()
		return nil, ctx.Err()
	}
}

// Mime is the MSE mime type.
func (m *Media) Mime() string { return m.mime }

// Next returns the next whole fragment (the init segment first).
func (m *Media) Next() ([]byte, error) {
	for {
		n, err := m.raw.Read(m.buf)
		if err != nil {
			return nil, err
		}
		frag, _, err := m.asm.Add(m.buf[:n])
		if err != nil {
			return nil, err
		}
		if frag != nil {
			return frag, nil
		}
	}
}

// Close closes the media channel.
func (m *Media) Close() { _ = m.raw.Close() }
