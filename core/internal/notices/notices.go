// Package notices is the in-app notification center: notices are kept in
// the store so every window (and the tray) sees the same list, pushed to
// local clients as they come, and raised by the core itself when a
// condition starts (recording paused, AI stopped, relay lost, a device asks
// to pair) or by the desktop shell (update notices).
package notices

import (
	"context"
	"encoding/json"
	"log/slog"
	"regexp"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// Kinds raised by the core. The UI words each one; unknown kinds show a
// generic line.
const (
	KindRecordingPaused = "recording.paused"
	// KindRecordingOffline: the recording folder (a NAS) is not connected and
	// the default one is used (params folder, fallback). KindRecordingOnline:
	// it is connected again (params folder).
	KindRecordingOffline = "recording.offline"
	KindRecordingOnline  = "recording.online"
	KindAIFailed         = "ai.failed"
	KindRelayLost        = "relay.disconnected"
	KindHubPairRequest   = "hub.pairRequest"
	KindBackupFailed     = "backup.failed"
	// KindOffsiteFailed: recordings are not reaching the user's storage
	// (params state: reconnect, full, password or retry; error).
	KindOffsiteFailed = "offsite.failed"
	// KindPersonSeen: an enrolled person was recognised (params name,
	// camera, deviceId, channel, at).
	KindPersonSeen = "person.seen"
	// KindVehiclePass: a vehicle went in or out, or stays too long (params
	// event, plate, gate, vehicle, unknown, at).
	KindVehiclePass = "vehicle.pass"
	KindScenario    = "scenario" // what a scenario of the user's says
	// KindScenarioFailed: a block of a scenario failed (params scenario, flow,
	// block, camera, error, at, more). KindScenarioWell: it works again.
	KindScenarioFailed = "scenario.failed"
	KindScenarioWell   = "scenario.well"
	// KindIdentityLost: Telegram or Zalo no longer takes an account (params name, provider).
	KindIdentityLost = "identity.lost"
	// KindOutageLost: devices, cameras or recording lost together (params
	// what, name, count, all). KindOutageBack: they are back (also for, in
	// seconds). KindOutageUnstable: one keeps dropping; KindOutageSteady: no
	// longer.
	KindOutageLost     = "outage.lost"
	KindOutageBack     = "outage.back"
	KindOutageUnstable = "outage.unstable"
	KindOutageSteady   = "outage.steady"
	// KindAgent: a program with a key says something (params text, name, at).
	KindAgent            = "agent"
	KindUpdateAvailable  = "update.available"
	KindUpdateInstalled  = "update.installed"
	KindUpdateFailed     = "update.failed"
	KindUpdateRolledBack = "update.rolledBack"
)

// Keep is how many notices are kept; older ones are deleted.
const Keep = 200

// Service stores notices and pushes them.
type Service struct {
	st     store.Notices
	notify func(method string, params any)
	log    *slog.Logger
}

func New(st store.Notices, notify func(string, any), log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if notify == nil {
		notify = func(string, any) {}
	}
	return &Service{st: st, notify: notify, log: log}
}

func toRPC(n store.Notice) rpc.NoticeItem {
	p := n.Params
	if p == nil {
		p = map[string]string{}
	}
	return rpc.NoticeItem{ID: n.ID, Kind: n.Kind, Level: n.Level, Params: p, Link: n.Link, At: n.At, Read: n.Read}
}

// Add stores a notice and pushes it.
func (s *Service) Add(ctx context.Context, n store.Notice) (rpc.NoticeItem, error) {
	saved, err := s.st.AddNotice(ctx, n)
	if err != nil {
		return rpc.NoticeItem{}, err
	}
	_ = s.st.PruneNotices(ctx, Keep)
	_, unread, err := s.st.ListNotices(ctx, 1)
	if err != nil {
		return rpc.NoticeItem{}, err
	}
	item := toRPC(saved)
	s.notify(rpc.NotifyNotification, rpc.NotificationNew{Item: item, Unread: unread})
	return item, nil
}

// Raise adds a notice in the background, logging a failure.
func (s *Service) Raise(n store.Notice) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.Add(ctx, n); err != nil {
		s.log.Warn("notices: cannot add", "kind", n.Kind, "err", err)
	}
}

// Register installs the notifications.* handlers.
func (s *Service) Register(srv *rpc.Server) {
	srv.Handle(rpc.MethodNotificationsList, s.list)
	srv.Handle(rpc.MethodNotificationsAdd, s.add)
	srv.Handle(rpc.MethodNotificationsMarkRead, s.markRead)
	srv.Handle(rpc.MethodNotificationsClear, s.clear)
}

var errInvalid = rpc.NewError(rpc.CodeInvalid, "Invalid notification")

func (s *Service) list(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotificationsListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, errInvalid
	}
	if p.Limit <= 0 {
		p.Limit = 100
	}
	p.Limit = min(p.Limit, Keep)
	list, unread, err := s.st.ListNotices(ctx, p.Limit)
	if err != nil {
		return nil, err
	}
	out := rpc.NotificationsListResult{Items: make([]rpc.NoticeItem, 0, len(list)), Unread: unread}
	for _, n := range list {
		out.Items = append(out.Items, toRPC(n))
	}
	return out, nil
}

var (
	kindRe  = regexp.MustCompile(`^[a-z][a-zA-Z0-9.]{0,63}$`)
	linkRe  = regexp.MustCompile(`^[a-z][a-z0-9/-]{0,63}$`)
	levelOK = map[string]bool{rpc.LevelInfo: true, rpc.LevelOK: true, rpc.LevelWarn: true, rpc.LevelError: true}
)

// Valid checks what a client may add: short keys and values, known levels,
// links that are page names (never URLs).
func Valid(p rpc.NotificationsAddParams) bool {
	if !kindRe.MatchString(p.Kind) || !levelOK[p.Level] || len(p.Key) > 128 || len(p.Params) > 16 {
		return false
	}
	if p.Link != "" && !linkRe.MatchString(p.Link) {
		return false
	}
	for k, v := range p.Params {
		if len(k) > 32 || len(v) > 512 {
			return false
		}
	}
	return true
}

func (s *Service) add(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotificationsAddParams
	if err := rpc.DecodeParams(raw, &p); err != nil || !Valid(p) {
		return nil, errInvalid
	}
	item, err := s.Add(ctx, store.Notice{Key: p.Key, Kind: p.Kind, Level: p.Level, Params: p.Params, Link: p.Link})
	if err != nil {
		return nil, err
	}
	return item, nil
}

func (s *Service) unread(ctx context.Context) (rpc.NotificationsUnread, error) {
	_, n, err := s.st.ListNotices(ctx, 1)
	return rpc.NotificationsUnread{Unread: n}, err
}

func (s *Service) markRead(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.NotificationsMarkReadParams
	if err := rpc.DecodeParams(raw, &p); err != nil || len(p.IDs) > 500 {
		return nil, errInvalid
	}
	if err := s.st.MarkNoticesRead(ctx, p.IDs); err != nil {
		return nil, err
	}
	u, err := s.unread(ctx)
	if err == nil {
		s.notify(rpc.NotifyNotificationsChanged, u)
	}
	return u, err
}

func (s *Service) clear(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	if err := s.st.ClearNotices(ctx); err != nil {
		return nil, err
	}
	u := rpc.NotificationsUnread{}
	s.notify(rpc.NotifyNotificationsChanged, u)
	return u, nil
}

// Condition is a state the core watches: Check reports whether it holds now
// and the parameters of its notice. A notice is raised when it has held for
// For after not holding, once per episode.
type Condition struct {
	Key   string
	Kind  string
	Level string
	Link  string
	For   time.Duration
	Check func(ctx context.Context) (bool, map[string]string)

	since time.Time // when it started holding; zero: not holding
	fired bool
}

// Watcher polls conditions.
type Watcher struct {
	s     *Service
	mu    sync.Mutex
	conds []*Condition
	now   func() time.Time
}

func (s *Service) Watcher(conds ...*Condition) *Watcher {
	return &Watcher{s: s, conds: conds, now: time.Now}
}

// Poll checks every condition once.
func (w *Watcher) Poll(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	for _, c := range w.conds {
		on, params := c.Check(ctx)
		if !on {
			c.since, c.fired = time.Time{}, false
			continue
		}
		if c.since.IsZero() {
			c.since = now
		}
		if !c.fired && now.Sub(c.since) >= c.For {
			c.fired = true
			w.s.Raise(store.Notice{Key: c.Key, Kind: c.Kind, Level: c.Level, Params: params, Link: c.Link})
		}
	}
}

// Run polls every interval until ctx ends.
func (w *Watcher) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		w.Poll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// HubTracker raises notices from the hub.changed pushes: a pairing request
// waiting for the owner, and keeps the last status for the relay condition.
type HubTracker struct {
	s       *Service
	mu      sync.Mutex
	last    rpc.HubStatus
	have    bool
	request string // SAS of the request already announced
}

func (s *Service) HubTracker() *HubTracker { return &HubTracker{s: s} }

// Wrap returns a notify function that passes everything on and looks at
// hub.changed.
func (h *HubTracker) Wrap(next func(string, any)) func(string, any) {
	return func(method string, params any) {
		next(method, params)
		if method != rpc.NotifyHubChanged {
			return
		}
		st, ok := params.(rpc.HubStatus)
		if !ok {
			return
		}
		h.mu.Lock()
		h.last, h.have = st, true
		var ask *rpc.PairAsk
		if st.Pairing != nil && st.Pairing.Request != nil && st.Pairing.Request.SAS != h.request {
			ask = st.Pairing.Request
			h.request = ask.SAS
		}
		if st.Pairing == nil || st.Pairing.Request == nil {
			h.request = ""
		}
		h.mu.Unlock()
		if ask != nil {
			go h.s.Raise(store.Notice{Key: KindHubPairRequest, Kind: KindHubPairRequest, Level: rpc.LevelInfo, Link: "hub",
				Params: map[string]string{"name": ask.Name, "platform": ask.Platform}})
		}
	}
}

// RelayLost holds while this computer is a Hub with a relay and the relay
// is not online.
func (h *HubTracker) RelayLost(context.Context) (bool, map[string]string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.last
	if !h.have || st.Role != rpc.RoleHub || st.Relay.URL == "" || st.RelayState == "off" || st.RelayState == "online" {
		return false, nil
	}
	return true, map[string]string{"error": st.RelayError}
}
