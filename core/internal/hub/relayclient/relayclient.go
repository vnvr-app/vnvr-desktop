// Package relayclient speaks to a VNVR Relay (docs/reference/hub-protocol.md): Hub keeps
// one authenticated connection open with pings and jittered reconnects;
// Dial opens an anonymous client connection for one signaling exchange.
package relayclient

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairclient"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// Endpoint turns a relay base URL (wss://host[/prefix]) into its WebSocket URL.
func Endpoint(base string) string { return strings.TrimSuffix(base, "/") + proto.RelayPath }

// Conn is one relay WebSocket.
type Conn struct {
	ws   *websocket.Conn
	wmu  sync.Mutex
	ID   string // hub id or connection id from "ready"
	done chan struct{}
	once sync.Once
}

func dial(ctx context.Context, base string) (*Conn, proto.RelayMsg, error) {
	return dialVia(ctx, base, &http.Transport{Proxy: http.ProxyFromEnvironment})
}

func dialVia(ctx context.Context, base string, tr *http.Transport) (*Conn, proto.RelayMsg, error) {
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(dctx, Endpoint(base), &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: tr},
	})
	if err != nil {
		return nil, proto.RelayMsg{}, fmt.Errorf("relay: cannot connect: %w", err)
	}
	ws.SetReadLimit(proto.MaxPacket)
	c := &Conn{ws: ws, done: make(chan struct{})}
	m, err := c.Recv(dctx)
	if err != nil {
		c.Close()
		return nil, m, err
	}
	if m.T != proto.RelayChallenge || m.Proto != proto.Version {
		c.Close()
		return nil, m, errors.New("relay: unsupported relay version")
	}
	return c, m, nil
}

// Dial opens an anonymous client connection.
func Dial(ctx context.Context, base string) (*Conn, error) {
	c, _, err := dial(ctx, base)
	if err != nil {
		return nil, err
	}
	return c.asClient(ctx)
}

// DialDirect connects to a Hub's own signaling port at addr ("ip:port",
// docs/reference/hub-discovery.md), trusting only a TLS key equal to hubPub. Nothing is
// sent to a server with another key, and no proxy is used.
func DialDirect(ctx context.Context, addr string, hubPub ed25519.PublicKey) (*Conn, error) {
	c, _, err := dialVia(ctx, "wss://"+addr, &http.Transport{TLSClientConfig: pairclient.PinnedTLS(hubPub)})
	if err != nil {
		return nil, err
	}
	return c.asClient(ctx)
}

func (c *Conn) asClient(ctx context.Context) (*Conn, error) {
	if err := c.Send(ctx, proto.RelayMsg{T: proto.RelayClient}); err != nil {
		c.Close()
		return nil, err
	}
	m, err := c.Recv(ctx)
	if err != nil || m.T != proto.RelayReady {
		c.Close()
		return nil, errors.New("relay: not ready")
	}
	c.ID = m.Conn
	return c, nil
}

// Send writes one message.
func (c *Conn) Send(ctx context.Context, m proto.RelayMsg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.ws.Write(wctx, websocket.MessageText, b)
}

// Recv reads one message.
func (c *Conn) Recv(ctx context.Context) (proto.RelayMsg, error) {
	for {
		typ, b, err := c.ws.Read(ctx)
		if err != nil {
			return proto.RelayMsg{}, err
		}
		if typ != websocket.MessageText {
			continue
		}
		var m proto.RelayMsg
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		return m, nil
	}
}

// Ping checks the connection.
func (c *Conn) Ping(ctx context.Context) error { return c.ws.Ping(ctx) }

// Close closes the connection.
func (c *Conn) Close() {
	c.once.Do(func() {
		close(c.done)
		c.ws.Close(websocket.StatusNormalClosure, "")
	})
}

// Hub keeps a Hub's relay connection up.
type Hub struct {
	URL     string
	Key     ed25519.PrivateKey
	Logger  *slog.Logger
	OnMsg   func(m proto.RelayMsg) // signal and ice messages, from one goroutine
	OnState func()                 // State changed
	// Licence is a VNVR Cloud licence sent with auth ("" = none). Change it
	// with SetLicence once Run has started.
	Licence string
	// OnUsage gets the plan and TURN usage (from ready and usage answers).
	OnUsage  func(u proto.RelayUsage)
	Ping     time.Duration // 25 s
	MinRetry time.Duration // 1 s
	MaxRetry time.Duration // 60 s

	mu    sync.Mutex
	conn  *Conn
	gen   int // counts licence changes
	woken chan struct{}
	state string
	err   string
}

// State is "connecting", "online" or "error", with the last error.
func (h *Hub) State() (string, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state == "" {
		return "connecting", ""
	}
	return h.state, h.err
}

func (h *Hub) set(state, err string) {
	h.mu.Lock()
	changed := h.state != state || h.err != err
	h.state, h.err = state, err
	h.mu.Unlock()
	if changed && h.OnState != nil {
		h.OnState()
	}
}

// SetLicence changes the licence and reconnects at once to present it. Only
// the relay connection is renewed: sessions already set up do not use it.
func (h *Hub) SetLicence(licence string) {
	h.mu.Lock()
	if h.Licence == licence {
		h.mu.Unlock()
		return
	}
	h.Licence = licence
	h.gen++
	c := h.conn
	wake := h.wakeLocked()
	h.mu.Unlock()
	select {
	case wake <- struct{}{}: // do not sit out the retry delay
	default:
	}
	if c != nil {
		go c.Close() // Close waits for the relay's answer
	}
}

func (h *Hub) wakeLocked() chan struct{} {
	if h.woken == nil {
		h.woken = make(chan struct{}, 1)
	}
	return h.woken
}

func (h *Hub) generation() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gen
}

// Send writes to the current connection.
func (h *Hub) Send(ctx context.Context, m proto.RelayMsg) error {
	h.mu.Lock()
	c := h.conn
	h.mu.Unlock()
	if c == nil {
		return errors.New("relay: offline")
	}
	return c.Send(ctx, m)
}

// AskUsage asks the relay for the plan and TURN usage (answer via OnUsage).
func (h *Hub) AskUsage(ctx context.Context) error {
	return h.Send(ctx, proto.RelayMsg{T: proto.RelayUsageMsg})
}

// Run connects and reconnects until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	log := h.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	ping, minR, maxR := h.Ping, h.MinRetry, h.MaxRetry
	if ping <= 0 {
		ping = 25 * time.Second
	}
	if minR <= 0 {
		minR = time.Second
	}
	if maxR <= 0 {
		maxR = 60 * time.Second
	}
	wait := minR
	for ctx.Err() == nil {
		h.set("connecting", h.lastErr())
		start := time.Now()
		gen := h.generation()
		err := h.session(ctx, ping)
		if ctx.Err() != nil {
			break
		}
		if h.generation() != gen {
			wait = minR
			continue // a new licence, not a failure
		}
		msg := "Cannot reach the relay"
		if errors.Is(err, errAuth) {
			msg = "The relay refused this Hub"
		} else if errors.Is(err, errReplaced) {
			msg = "Another computer is using this Hub's identity"
		}
		h.set("error", msg)
		log.Info("relay connection ended", "err", err)
		if time.Since(start) > 2*time.Minute {
			wait = minR
		}
		// ±30% jitter so many Hubs do not reconnect together.
		d := time.Duration(float64(wait) * (0.7 + 0.6*rand.Float64()))
		h.mu.Lock()
		wake := h.wakeLocked()
		h.mu.Unlock()
		select {
		case <-time.After(d):
			wait = min(wait*2, maxR)
		case <-wake:
			wait = minR
		case <-ctx.Done():
		}
	}
	h.set("off", "")
}

func (h *Hub) lastErr() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.err
}

var (
	errAuth     = errors.New("relay: authentication refused")
	errReplaced = errors.New("relay: replaced by another connection")
)

func (h *Hub) session(ctx context.Context, ping time.Duration) error {
	c, ch, err := dial(ctx, h.URL)
	if err != nil {
		return err
	}
	defer c.Close()
	nonce, err := proto.UnB64(ch.Nonce, 32)
	if err != nil {
		return err
	}
	pub := h.Key.Public().(ed25519.PublicKey)
	h.mu.Lock()
	licence, gen := h.Licence, h.gen
	h.mu.Unlock()
	if err := c.Send(ctx, proto.RelayMsg{T: proto.RelayAuth, PK: proto.B64(pub), Sig: proto.B64(ed25519.Sign(h.Key, proto.RelayAuthSigned(nonce))), Licence: licence}); err != nil {
		return err
	}
	m, err := c.Recv(ctx)
	if err != nil {
		return err
	}
	if m.T != proto.RelayReady || m.Hub != proto.ID(pub) {
		return errAuth
	}
	h.mu.Lock()
	if h.gen != gen {
		h.mu.Unlock()
		return nil // changed while connecting: connect again
	}
	h.conn = c
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		if h.conn == c {
			h.conn = nil
		}
		h.mu.Unlock()
	}()
	h.set("online", "")
	if m.Usage != nil && h.OnUsage != nil {
		h.OnUsage(*m.Usage)
	}

	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		t := time.NewTicker(ping)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				pctx, pc := context.WithTimeout(sctx, 15*time.Second)
				err := c.Ping(pctx)
				pc()
				if err != nil {
					c.Close()
					return
				}
			case <-sctx.Done():
				return
			}
		}
	}()
	for {
		m, err := c.Recv(sctx)
		if err != nil {
			return err
		}
		switch m.T {
		case proto.RelaySignal, proto.RelayICE:
			if h.OnMsg != nil {
				h.OnMsg(m)
			}
		case proto.RelayUsageMsg:
			if m.Usage != nil && h.OnUsage != nil {
				h.OnUsage(*m.Usage)
			}
		case proto.RelayError:
			if m.Code == proto.RelayErrReplaced {
				return errReplaced
			}
			if h.OnMsg != nil && m.Session != "" {
				h.OnMsg(m)
			}
		}
	}
}
