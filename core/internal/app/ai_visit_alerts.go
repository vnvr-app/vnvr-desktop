package app

// What happens when a vehicle goes in or out of a gate: the alerts of the
// "vehicles in and out" monitoring, set on its own switch (not per camera).

import (
	"context"
	"encoding/json"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/gate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/alerts"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// visitAlertsKey is written only by ai.visits.alerts.set, which is audited.
const visitAlertsKey = "ai.visitAlerts"

// visitAlertsPerHour keeps a busy car park from flooding the chats.
const visitAlertsPerHour = 60

// overstayEvery is how often vehicles inside are checked for staying too long.
const overstayEvery = time.Minute

// visitAlertState is the hourly count and who was already told about.
type visitAlertState struct {
	mu   sync.Mutex
	sent []time.Time
	// over are the visits already told as staying too long; nil until the
	// first look, which only remembers those already over (a restart).
	over map[int64]bool
}

func (s *visitAlertState) spend(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.sent) > 0 && now.Sub(s.sent[0]) >= time.Hour {
		s.sent = s.sent[1:]
	}
	if len(s.sent) >= visitAlertsPerHour {
		return false
	}
	s.sent = append(s.sent, now)
	return true
}

func (a *App) visitAlerts(ctx context.Context) rpc.AIVisitAlerts {
	var v rpc.AIVisitAlerts
	if raw, err := a.d.Store.GetSetting(ctx, visitAlertsKey); err == nil {
		_ = json.Unmarshal([]byte(raw), &v)
	}
	return v
}

func (a *App) aiVisitAlertsGet(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	return a.visitAlerts(ctx), nil
}

func (a *App) aiVisitAlertsSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIVisitAlerts
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !alerts.ValidSchedule(p.Schedule) {
		return nil, invalid("Invalid parameters")
	}
	b, _ := json.Marshal(p)
	if err := a.d.Store.SetSetting(ctx, visitAlertsKey, string(b)); err != nil {
		return nil, mapErr(err)
	}
	return p, nil
}

// visitAlert tells about one pass, or one vehicle staying too long
// (event "in", "out" or "overstay"), when the user asked for that.
func (a *App) visitAlert(ctx context.Context, g gate.Gate, v gate.Visit, event string, unknown bool, deviceID string, channel int, picture []byte) {
	s := a.visitAlerts(ctx)
	wanted := event == "in" && s.In || event == "out" && s.Out || event == "overstay" && s.Overstay || unknown && s.Unknown
	now := time.Now()
	if !wanted || !s.Notice && !s.Message {
		return
	}
	if s.Schedule != "" && s.Schedule[alerts.ScheduleSlot(now, time.Local)] != 'a' {
		return
	}
	if !a.visitSent.spend(now) {
		a.log.Info("ai: vehicle alert held, hourly limit reached", "gate", g.ID)
		return
	}
	at := v.InAt
	if event == "out" {
		at = v.OutAt
	} else if event == "overstay" {
		at = now
	}
	if raise := a.raise.Load(); s.Notice && raise != nil {
		n := store.Notice{Kind: notices.KindVehiclePass, Level: rpc.LevelInfo, Link: "ai/vehicles", Params: map[string]string{
			"event": event, "plate": v.Plate, "gate": g.Name, "vehicle": v.VehicleName, "unknown": strconv.FormatBool(unknown), "at": at.Format(time.RFC3339)}}
		go (*raise)(n)
	}
	if s.Message {
		p := notify.VehiclePass{Event: event, Unknown: unknown, Gate: g.Name, Plate: v.Plate, Vehicle: v.VehicleName, DeviceID: deviceID, Channel: channel, At: at}
		if s.Picture {
			p.Picture = picture
		}
		a.alerts.Vehicle(ctx, p)
	}
}

// checkOverstay tells once about each vehicle that has stayed longer than its
// gate allows.
func (a *App) checkOverstay(ctx context.Context, now time.Time) {
	gs := a.gates.Load()
	if gs == nil || ai.Paused(ctx, a.d.Store) || ai.IsOff(ctx, a.d.Store, ai.ModuleVisits) {
		return
	}
	if s := a.visitAlerts(ctx); !s.Overstay {
		return
	}
	list, err := gs.Gates(ctx)
	if err != nil {
		return
	}
	over := map[int64]bool{}
	a.visitSent.mu.Lock()
	known := a.visitSent.over
	a.visitSent.mu.Unlock()
	for _, g := range list {
		if !g.Enabled || g.OverstayHours <= 0 {
			continue
		}
		visits, err := gs.List(ctx, gate.Query{GateID: g.ID, Inside: true, Limit: 500})
		if err != nil {
			return
		}
		for _, v := range visits {
			if v.InAt.IsZero() || now.Sub(v.InAt) < time.Duration(g.OverstayHours)*time.Hour {
				continue
			}
			over[v.ID] = true
			if known != nil && !known[v.ID] {
				a.visitAlert(ctx, g, v, "overstay", false, v.InDevice, v.InChannel, nil)
			}
		}
	}
	a.visitSent.mu.Lock()
	a.visitSent.over = over
	a.visitSent.mu.Unlock()
}
