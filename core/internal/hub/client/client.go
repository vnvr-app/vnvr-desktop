// Package client is the "Connect to another Hub" role (docs/reference/hub-protocol.md):
// it keeps a session to the paired Hub, shows the Hub's devices in the local
// devices.list with ids "r-<id>", routes calls for them to the Hub, plays
// remote tracks through the local MSE gateway and re-publishes the Hub's
// events locally. It implements hub.Remote.
package client

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/identity"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/session"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Prefix marks a device of the remote Hub in local ids.
const Prefix = "r-"

// Options configures a Client.
type Options struct {
	RPC     *rpc.Server
	Gateway stream.SourceGateway
	// Transcoder converts another Hub's H.265 for a webview without it.
	Transcoder *stream.Transcoder
	Vault      vault.Vault
	Logger     *slog.Logger
	Version    string
	// OnChange is called when Status changes (hub.changed).
	OnChange func()
	// Find looks for the Hub on the local network (discovery.FindHub).
	// Optional.
	Find func(ctx context.Context, hubID string) <-chan string
	// OnDirect is told the Hub's direct addresses after each connection, to
	// be saved for the next start. Optional.
	OnDirect func(hubID string, addrs []string)
	// Audit records what this computer's user changed on the Hub. Optional.
	Audit func(ctx context.Context, a rpc.Actor, kind, target string, detail map[string]any)
	// ForceRelay uses TURN only (VNVR_HUB_FORCE_RELAY=1), for testing.
	ForceRelay bool
	TicketTTL  time.Duration
	MinRetry   time.Duration // 1 s
	MaxRetry   time.Duration // 60 s
}

// Client implements hub.Remote.
type Client struct {
	o   Options
	log *slog.Logger

	mu      sync.Mutex
	link    *hub.RemoteLink
	cancel  context.CancelFunc
	sess    *session.Session
	state   string
	err     string
	path    string
	hello   proto.HelloResult
	devices []model.Device // the Hub's devices as last seen (remote ids)

	tracks map[string]*rtrack // local track id -> remote track
	uiSess map[uint64]bool    // UI sessions with an OnClose hook

	evMu    sync.Mutex
	evNext  int64
	evLocal map[int64]int64 // local (negative) id -> remote id
	evByRem map[int64]int64
}

type rtrack struct {
	local, remote string
	sess          *session.Session
	ui            *rpc.Session
}

// New returns a Client and wraps the local handlers that need routing.
func New(o Options) *Client {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.OnChange == nil {
		o.OnChange = func() {}
	}
	if o.TicketTTL <= 0 {
		o.TicketTTL = 60 * time.Second
	}
	if o.MinRetry <= 0 {
		o.MinRetry = time.Second
	}
	if o.MaxRetry <= 0 {
		o.MaxRetry = 60 * time.Second
	}
	if os.Getenv("VNVR_HUB_FORCE_RELAY") == "1" {
		o.ForceRelay = true
	}
	c := &Client{o: o, log: o.Logger.With("component", "hub-client"), tracks: map[string]*rtrack{},
		uiSess: map[uint64]bool{}, evLocal: map[int64]int64{}, evByRem: map[int64]int64{}}
	c.wrap()
	return c
}

// Status reports the connection to the Hub.
func (c *Client) Status() *rpc.RemoteHub {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.link == nil {
		return nil
	}
	st := &rpc.RemoteHub{HubID: c.link.HubID, Name: c.link.HubName, State: c.state, Path: c.path, Error: c.err, Role: string(c.link.Role)}
	if c.hello.HubID != "" {
		st.Role = string(c.hello.Role)
		if c.hello.HubName != "" {
			st.Name = c.hello.HubName
		}
		for _, p := range c.hello.Perms {
			st.Perms = append(st.Perms, string(p))
		}
		if c.sess != nil {
			st.Manage = manageState(c.hello)
		}
	}
	if st.State == "" {
		st.State = "connecting"
	}
	return st
}

func (c *Client) set(state, errMsg string) {
	c.mu.Lock()
	changed := c.state != state || c.err != errMsg
	c.state, c.err = state, errMsg
	c.mu.Unlock()
	if changed {
		c.o.OnChange()
	}
}

// revoked forgets the Hub's devices once the Hub has removed this computer.
func (c *Client) revoked() {
	c.mu.Lock()
	c.devices = nil
	c.mu.Unlock()
	c.set("revoked", "This computer was removed from the Hub; pair again")
	c.notify(rpc.NotifyDevicesChanged, nil)
}

// Start connects to the Hub of link and keeps the session up.
func (c *Client) Start(_ context.Context, link hub.RemoteLink) {
	c.mu.Lock()
	if c.link != nil && c.cancel != nil && c.link.HubID == link.HubID && c.link.Relay == link.Relay && c.link.HubPub == link.HubPub {
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	c.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	l := link
	c.link, c.cancel, c.state, c.err = &l, cancel, "connecting", ""
	c.mu.Unlock()
	go c.run(ctx, link)
}

// Stop ends the session and forgets the Hub's devices.
func (c *Client) Stop() {
	c.mu.Lock()
	cancel, s := c.cancel, c.sess
	had := c.link != nil
	c.cancel, c.sess, c.link, c.devices, c.hello = nil, nil, nil, nil, proto.HelloResult{}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if s != nil {
		s.Close()
	}
	c.closeTracks(nil, "offline")
	if had {
		c.notify(rpc.NotifyDevicesChanged, nil)
	}
}

func (c *Client) notify(method string, params any) {
	if c.o.RPC != nil {
		c.o.RPC.Notify(method, params)
	}
}

func (c *Client) run(ctx context.Context, link hub.RemoteLink) {
	hubPub, err := proto.PublicKey(link.HubPub)
	if err != nil || proto.ID(hubPub) != link.HubID {
		c.set("offline", "The saved Hub is invalid; pair again")
		return
	}
	key, err := identity.Load(c.o.Vault, identity.ClientKey)
	if err != nil {
		c.set("offline", "Cannot read this computer's key")
		return
	}
	var find func(context.Context) <-chan string
	if c.o.Find != nil {
		find = func(ctx context.Context) <-chan string { return c.o.Find(ctx, link.HubID) }
	}
	direct := link.Direct
	wait := c.o.MinRetry
	for ctx.Err() == nil {
		c.set("connecting", c.errNow())
		start := time.Now()
		s, err := session.Dial(ctx, session.Options{Key: key, HubPub: hubPub, Relay: link.Relay,
			Direct: direct, Find: find,
			Client: "vnvr-desktop/" + c.o.Version, ForceRelay: c.o.ForceRelay, Logger: c.log})
		if err == nil {
			wait = c.o.MinRetry
			// Kept when the Hub tells none: it may be an older version.
			if a := proto.DirectAddrs(s.Hello.Direct); len(a) > 0 {
				direct = a
				if c.o.OnDirect != nil {
					c.o.OnDirect(link.HubID, a)
				}
			}
			reason := c.serve(ctx, s)
			if reason == proto.ReasonRevoked {
				c.revoked()
				return
			}
			if ctx.Err() != nil {
				return
			}
			msg := "Connection to the Hub lost"
			if reason == proto.ReasonDisabled {
				msg = "Remote access is off on the Hub"
			}
			c.set("offline", msg)
		} else {
			if ctx.Err() != nil {
				return
			}
			c.log.Info("cannot connect to the Hub", "err", err)
			switch {
			case errors.Is(err, session.ErrNotPaired):
				c.revoked()
				return
			case errors.Is(err, session.ErrClock):
				c.set("offline", "The clocks of the two computers differ by more than 60 seconds")
			case errors.Is(err, session.ErrUnavailable):
				c.set("offline", "The Hub is offline")
			case errors.Is(err, session.ErrNotLocal):
				c.set("offline", "The Hub is LAN only and was not found on this network")
			case errors.Is(err, session.ErrForged):
				c.set("offline", "An answer was not signed by the Hub; the relay may be compromised")
			case errors.Is(err, session.ErrRelay):
				c.set("offline", "Cannot reach the relay")
			case errors.Is(err, session.ErrDisabled):
				c.set("offline", "Remote access is off on the Hub")
			default:
				c.set("offline", "Cannot connect to the Hub")
			}
		}
		if time.Since(start) > 2*time.Minute {
			wait = c.o.MinRetry
		}
		d := time.Duration(float64(wait) * (0.7 + 0.6*rand.Float64()))
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return
		}
		wait = min(wait*2, c.o.MaxRetry)
	}
}

func (c *Client) errNow() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// serve runs one connected session and returns the Hub's close reason.
func (c *Client) serve(ctx context.Context, s *session.Session) string {
	defer s.Close()
	c.mu.Lock()
	c.sess, c.hello = s, s.Hello
	c.mu.Unlock()
	path, _ := s.Path()
	c.mu.Lock()
	c.path = path
	c.mu.Unlock()
	c.set("online", "")
	c.log.Info("connected to the Hub", "hub", s.Hello.HubID, "path", path)
	_ = s.RPC.Call(ctx, proto.MethodEventsSubscribe, struct{}{}, nil)
	c.refreshDevices(ctx, s)

	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	defer func() {
		c.mu.Lock()
		if c.sess == s {
			c.sess = nil
		}
		c.path = ""
		c.mu.Unlock()
		c.closeTracks(s, "reconnecting")
	}()
	for {
		select {
		case n, ok := <-s.Notifications():
			if !ok {
				return s.Reason()
			}
			c.onNotify(ctx, s, n)
		case <-s.Done():
			// Let a session.closed notice already queued be read.
			time.Sleep(50 * time.Millisecond)
			return s.Reason()
		case <-tick.C:
			if p, _ := s.Path(); p != c.pathNow() {
				c.mu.Lock()
				c.path = p
				c.mu.Unlock()
				c.o.OnChange()
			}
		case <-ctx.Done():
			return ""
		}
	}
}

func (c *Client) pathNow() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.path
}

func (c *Client) refreshDevices(ctx context.Context, s *session.Session) {
	var r rpc.DevicesListResult
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := s.RPC.Call(cctx, "devices.list", struct{}{}, &r); err != nil {
		c.log.Info("cannot list the Hub's devices", "err", err)
		return
	}
	c.mu.Lock()
	ref := c.hubRef(s)
	for i := range r.Devices {
		localDevice(&r.Devices[i], ref)
		if slices.Contains(c.hello.Caps, proto.CapComputerRecordings) && slices.Contains(c.hello.Perms, proto.PermPlayback) {
			r.Devices[i].Capabilities = append(r.Devices[i].Capabilities, model.CapComputerRecordings)
		}
	}
	c.devices = r.Devices
	c.mu.Unlock()
	c.notify(rpc.NotifyDevicesChanged, nil)
}

func recode(in any, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func (c *Client) onNotify(ctx context.Context, s *session.Session, n rpc.Notification) {
	switch n.Method {
	case rpc.NotifyDevicesChanged:
		c.accessChanged(s, n.Params)
		go c.refreshDevices(ctx, s)
	case rpc.NotifyEventsNew:
		var ev rpc.EventNotice
		if recode(n.Params, &ev) != nil {
			return
		}
		c.localEvent(&ev.Event)
		c.notify(rpc.NotifyEventsNew, ev)
	case rpc.NotifyStreamState:
		var st rpc.StreamStateNotice
		if recode(n.Params, &st) != nil {
			return
		}
		c.mu.Lock()
		var tr *rtrack
		for _, t := range c.tracks {
			if t.sess == s && t.remote == st.TrackID {
				tr = t
			}
		}
		c.mu.Unlock()
		if tr != nil {
			st.TrackID = tr.local
			_ = tr.ui.Notify(rpc.NotifyStreamState, st)
		}
	}
}

// localEvent rewrites a Hub event for this machine: r- device id and a
// local negative id (events.snapshot maps it back).
func (c *Client) localEvent(e *model.Event) {
	e.DeviceID = Prefix + e.DeviceID
	if e.ID == 0 {
		return
	}
	c.evMu.Lock()
	defer c.evMu.Unlock()
	if id, ok := c.evByRem[e.ID]; ok {
		e.ID = id
		return
	}
	if len(c.evLocal) > 20000 { // forget old mappings
		c.evLocal, c.evByRem = map[int64]int64{}, map[int64]int64{}
	}
	c.evNext--
	c.evLocal[c.evNext], c.evByRem[e.ID] = e.ID, c.evNext
	e.ID = c.evNext
}

// closeTracks ends remote tracks (of session s, or all) and tells the UI.
func (c *Client) closeTracks(s *session.Session, state string) {
	c.mu.Lock()
	var list []*rtrack
	for id, t := range c.tracks {
		if s == nil || t.sess == s {
			list = append(list, t)
			delete(c.tracks, id)
		}
	}
	c.mu.Unlock()
	for _, t := range list {
		if c.o.Gateway != nil {
			c.o.Gateway.Close(t.local)
		}
		_ = t.ui.Notify(rpc.NotifyStreamState, rpc.StreamStateNotice{TrackID: t.local, State: "closed", Reason: state})
	}
}

func isRemote(id string) bool { return strings.HasPrefix(id, Prefix) }
