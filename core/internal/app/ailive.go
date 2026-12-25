package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// Live search on the Live wall (ai.live.*): a watch holds the AI manager on
// its channels so people and vehicles are detected there from now on, even
// on a camera with AI turned off. It ends with ai.live.stop or when the
// connection that started it closes, so a closed app leaves nothing running.

type liveWatches struct {
	mu sync.Mutex
	m  map[string]liveWatch
}

// any reports whether a live search is running.
func (w *liveWatches) any() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.m) > 0
}

type liveWatch struct {
	session uint64
	release func()
	chans   map[string]bool // "<deviceId>:<channel>"
	kinds   []string
	notify  bool
	since   time.Time
}

// liveWants tells the notifier whether a live search that asked for
// notifications matches e (an AI person or vehicle on one of its cameras,
// since it started).
func (a *App) liveWants(e model.Event) bool {
	if e.Source != model.SourceAI {
		return false
	}
	k := fmt.Sprintf("%s:%d", e.DeviceID, e.Channel)
	a.live.mu.Lock()
	defer a.live.mu.Unlock()
	for _, w := range a.live.m {
		if w.notify && w.chans[k] && slices.Contains(w.kinds, string(e.Kind)) && !e.Start.Before(w.since) {
			return true
		}
	}
	return false
}

var errNoLiveAI = rpc.NewError(rpc.CodeUnsupported, "AI is not available on this computer")

func (a *App) aiLiveStart(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	if a.ai == nil {
		return nil, errNoLiveAI
	}
	var p rpc.AILiveStartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if len(p.Channels) == 0 || len(p.Channels) > rpc.MaxLiveChannels {
		return nil, invalid("Invalid parameters")
	}
	kinds := p.Kinds
	if len(kinds) == 0 {
		kinds = []string{string(model.EventPerson), string(model.EventVehicle)}
	}
	for _, k := range kinds {
		if k != string(model.EventPerson) && k != string(model.EventVehicle) {
			return nil, invalid("Invalid parameters")
		}
	}
	set := map[string]bool{}
	chans := make([]ai.HoldChannel, 0, len(p.Channels))
	for _, c := range p.Channels {
		d, _, _, err := a.loadDevice(ctx, c.DeviceID)
		if err != nil {
			return nil, err
		}
		if _, err := findChannel(d, c.Channel); err != nil {
			return nil, err
		}
		chans = append(chans, ai.HoldChannel{DeviceID: c.DeviceID, Channel: c.Channel})
		set[fmt.Sprintf("%s:%d", c.DeviceID, c.Channel)] = true
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	since := time.Now().UTC()
	release := a.ai.Hold(chans)

	a.live.mu.Lock()
	if a.live.m == nil {
		a.live.m = map[string]liveWatch{}
	}
	a.live.m[id] = liveWatch{session: s.ID, release: release, chans: set, kinds: kinds, notify: p.Notify, since: since}
	a.live.mu.Unlock()
	s.OnClose(func() { a.stopLiveWatch(id) })
	return rpc.AILiveStartResult{WatchID: id, Since: since}, nil
}

func (a *App) aiLiveStop(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AILiveStopParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.live.mu.Lock()
	w, ok := a.live.m[p.WatchID]
	a.live.mu.Unlock()
	// Only the connection that started a watch stops it.
	if !ok || w.session != s.ID {
		return nil, rpc.NewError(rpc.CodeNotFound, "Not found")
	}
	a.stopLiveWatch(p.WatchID)
	return struct{}{}, nil
}

func (a *App) aiLiveList(_ context.Context, s *rpc.Session, _ json.RawMessage) (any, error) {
	ids := []string{}
	a.live.mu.Lock()
	for id, w := range a.live.m {
		if w.session == s.ID {
			ids = append(ids, id)
		}
	}
	a.live.mu.Unlock()
	return rpc.AILiveListResult{WatchIDs: ids}, nil
}

func (a *App) stopLiveWatch(id string) {
	a.live.mu.Lock()
	w, ok := a.live.m[id]
	delete(a.live.m, id)
	a.live.mu.Unlock()
	if ok {
		w.release()
	}
}
