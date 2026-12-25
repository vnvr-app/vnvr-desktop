package app

// Monitoring after the app is closed is off until the user asks for it.

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// backgroundKey is written only by ai.background.set, which is audited.
const backgroundKey = "ai.background"

// appGrace keeps a restart of the app from stopping the cameras.
const appGrace = 30 * time.Second

type appPresence struct {
	mu   sync.Mutex
	seen time.Time
	away bool
}

func (a *App) inBackground(ctx context.Context) bool {
	v, err := a.d.Store.GetSetting(ctx, backgroundKey)
	return err == nil && v == "1"
}

// Away reports that no app on this computer is connected and monitoring in
// the background was not asked for.
func (a *App) Away() bool {
	if a.localClients == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	here := a.localClients() > 0
	a.presence.mu.Lock()
	defer a.presence.mu.Unlock()
	if here {
		a.presence.seen = time.Now()
	}
	return !here && time.Since(a.presence.seen) >= appGrace && !a.inBackground(ctx)
}

// watchPresence has the AI look again when the app is opened or closed.
func (a *App) watchPresence() {
	away := a.Away()
	a.presence.mu.Lock()
	changed := away != a.presence.away
	a.presence.away = away
	a.presence.mu.Unlock()
	if changed && a.ai != nil {
		a.ai.Changed()
	}
}

// syncBackground keeps the core running after the app quits while recording
// on this computer or monitoring in the background is on.
func (a *App) syncBackground(ctx context.Context) {
	if a.recBg == nil {
		return
	}
	on := a.inBackground(ctx)
	if a.rec != nil {
		c, err := a.rec.GetConfig(ctx)
		if err != nil {
			return
		}
		on = on || c.Enabled
	}
	if err := a.recBg.Set(on); err != nil {
		a.log.Warn("cannot set background running", "err", err)
	}
}

func (a *App) aiBackgroundSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIBackgroundParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	v := ""
	if p.On {
		v = "1"
	}
	if err := a.d.Store.SetSetting(ctx, backgroundKey, v); err != nil {
		return nil, mapErr(err)
	}
	a.syncBackground(ctx)
	if a.ai != nil {
		a.ai.Changed()
	}
	a.NotifyAIStatus()
	return a.aiStatusNow(ctx)
}
