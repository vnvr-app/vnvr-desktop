package main

// Dev only: events and AI answers for the test Hub, so the phone's Events and AI
// screens have something to show. Events are made up: motion, people and vehicles
// on the four channels, with a test picture each.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"os/exec"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

func testPicture(label string) ([]byte, error) {
	return exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=1",
		"-frames:v", "1", "-f", "mjpeg", "pipe:1").Output()
}

func fakeEvents(ctx context.Context, srv *rpc.Server, st *store.SQLite, deviceID string) {
	kinds := []model.EventKind{"motion", "person", "vehicle", "line"}
	put := func(start time.Time, k model.EventKind, ai bool, end time.Time) (model.Event, error) {
		e := model.Event{DeviceID: deviceID, Channel: 1 + rand.Intn(4), Kind: k, Start: start, End: end, Snapshot: true}
		if ai {
			e.Source = model.SourceAI
		} else {
			e.Raw = map[model.EventKind]string{"motion": "VideoMotion", "line": "CrossLineDetection", "person": "SmartMotionHuman", "vehicle": "SmartMotionVehicle"}[k]
		}
		return st.PutEvent(ctx, e)
	}
	// History: some events over the last two days, if none are stored yet.
	if old, _ := st.ListEvents(ctx, store.EventQuery{From: time.Now().Add(-72 * time.Hour), To: time.Now(), Limit: 1}); len(old) == 0 {
		for i := 0; i < 40; i++ {
			s := time.Now().Add(-time.Duration(rand.Intn(48*60)) * time.Minute)
			k := kinds[rand.Intn(len(kinds))]
			_, _ = put(s, k, (k == "person" || k == "vehicle") && rand.Intn(2) == 0, s.Add(time.Duration(5+rand.Intn(40))*time.Second))
		}
	}
	// Live: one event every 30 s, sent when it starts and again when it ends.
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for i := 0; ; i++ {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			k := kinds[i%len(kinds)]
			e, err := put(time.Now(), k, k == "person" || k == "vehicle", time.Time{})
			if err != nil {
				continue
			}
			log.Printf("event %d %s ch%d ai=%v", e.ID, e.Kind, e.Channel, e.Source != "")
			srv.Notify(rpc.NotifyEventsNew, rpc.EventNotice{Event: e})
			time.AfterFunc(8*time.Second, func() {
				e.End = time.Now()
				srv.Notify(rpc.NotifyEventsNew, rpc.EventNotice{Event: e})
			})
		}
	}()

	srv.Handle(rpc.MethodEventsList, func(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.EventsListParams
		_ = json.Unmarshal(raw, &p)
		ev, err := st.ListEvents(ctx, store.EventQuery{DeviceID: p.DeviceID, Channel: p.Channel, Kind: p.Kind, Source: p.Source, From: p.From, To: p.To, Limit: p.Limit})
		return rpc.EventsListResult{Events: ev}, err
	})
	srv.Handle(rpc.MethodEventsSnapshot, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		b, err := testPicture("event")
		return rpc.SnapshotResult{Mime: "image/jpeg", Data: b}, err
	})

	// AI: ready, a search answers from the stored AI events, live searches are
	// the AI events above.
	srv.Handle(rpc.MethodAIStatus, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return map[string]string{"state": "running"}, nil
	})
	srv.Handle(rpc.MethodAISearch, func(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.AISearchParams
		_ = json.Unmarshal(raw, &p)
		want := map[string]bool{}
		for _, k := range p.Kinds {
			want[k] = true
		}
		type app struct {
			ID       int64     `json:"id"`
			DeviceID string    `json:"deviceId"`
			Channel  int       `json:"channel"`
			Kind     string    `json:"kind"`
			Start    time.Time `json:"start"`
			End      time.Time `json:"end"`
			MaxCount int       `json:"maxCount"`
			Score    float64   `json:"score"`
			Picture  bool      `json:"picture"`
		}
		type cov struct {
			DeviceID   string                 `json:"deviceId"`
			Channel    int                    `json:"channel"`
			Analyzed   []map[string]time.Time `json:"analyzed"`
			Missing    []map[string]time.Time `json:"missing"`
			Unrecorded []map[string]time.Time `json:"unrecorded"`
		}
		res, covs := []app{}, []cov{}
		for _, c := range p.Channels {
			ev, _ := st.ListEvents(ctx, store.EventQuery{DeviceID: c.DeviceID, Channel: c.Channel, Source: model.SourceAI, From: p.From, To: p.To})
			for _, e := range ev {
				if len(want) > 0 && !want[string(e.Kind)] {
					continue
				}
				end := e.End
				if end.IsZero() {
					end = e.Start.Add(5 * time.Second)
				}
				res = append(res, app{e.ID, e.DeviceID, e.Channel, string(e.Kind), e.Start, end, 1 + int(e.ID%3), 0.7 + float64(e.ID%30)/100, true})
			}
			covs = append(covs, cov{c.DeviceID, c.Channel, []map[string]time.Time{{"start": p.From, "end": p.To}}, []map[string]time.Time{}, []map[string]time.Time{}})
		}
		log.Printf("ai.search %d channels: %d results", len(p.Channels), len(res))
		return map[string]any{"results": res, "coverage": covs}, nil
	})
	srv.Handle(rpc.MethodAIAppearancePicture, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		b, err := testPicture("ai")
		return rpc.SnapshotResult{Mime: "image/jpeg", Data: b}, err
	})
	var mu sync.Mutex
	watches := map[string]bool{}
	n := 0
	srv.Handle(rpc.MethodAILiveStart, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		id := fmt.Sprintf("w%d", n)
		watches[id] = true
		log.Printf("ai.live.start %s", id)
		return rpc.AILiveStartResult{WatchID: id, Since: time.Now()}, nil
	})
	srv.Handle(rpc.MethodAILiveStop, func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.AILiveStopParams
		_ = json.Unmarshal(raw, &p)
		mu.Lock()
		delete(watches, p.WatchID)
		mu.Unlock()
		return struct{}{}, nil
	})
	srv.Handle(rpc.MethodAILiveList, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		ids := []string{}
		for id := range watches {
			ids = append(ids, id)
		}
		return rpc.AILiveListResult{WatchIDs: ids}, nil
	})
}
