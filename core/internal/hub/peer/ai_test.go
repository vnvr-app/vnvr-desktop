package peer_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// registerAI serves the local AI methods the remote layer forwards: a search
// that finds appearance 7 and starts job j1, a job j2 of someone else, and a
// detailed ai.status the Hub must cut down to its state.
func registerAI(srv *rpc.Server) {
	srv.Handle(rpc.MethodAIStatus, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return map[string]any{"state": "running", "provider": "coreml", "detector": map[string]any{"name": "secret-plugin", "url": "http://10.0.0.5:9000"}}, nil
	})
	srv.Handle(rpc.MethodAISearch, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return map[string]any{"results": []map[string]any{{"id": 7, "deviceId": "d1", "channel": 2}}, "coverage": []any{}, "jobId": "j1"}, nil
	})
	for _, m := range []string{rpc.MethodAIScanStatus, rpc.MethodAIScanCancel} {
		srv.Handle(m, func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
			var p rpc.AIScanJobParams
			_ = json.Unmarshal(raw, &p)
			return map[string]any{"jobId": p.JobID, "state": "running"}, nil
		})
	}
	srv.Handle(rpc.MethodAIAppearancePicture, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.SnapshotResult{Mime: "image/jpeg", Data: []byte{0xff, 0xd8}}, nil
	})
	srv.Handle(rpc.MethodAILiveList, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return rpc.AILiveListResult{WatchIDs: []string{}}, nil
	})
}

func TestRemoteAISearch(t *testing.T) {
	e := setup(t, "owner", []store.HubChan{{DeviceID: "d1", Channel: 2}})
	registerAI(e.srv)
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !contains(s.Hello.Caps, proto.CapAISearch) || !containsPerm(s.Hello.Perms, proto.PermSearch) {
		t.Fatalf("hello %+v", s.Hello)
	}
	ctx := context.Background()

	// ai.status: only the state leaves the Hub.
	var st map[string]any
	if err := s.RPC.Call(ctx, rpc.MethodAIStatus, struct{}{}, &st); err != nil {
		t.Fatal(err)
	}
	if len(st) != 1 || st["state"] != "running" {
		t.Fatalf("ai.status %+v", st)
	}

	// A camera outside the grant is refused before anything is scanned.
	code := func(err error) int {
		var re *rpc.Error
		if errors.As(err, &re) {
			return re.Code
		}
		return 0
	}
	outside := map[string]any{"channels": []proto.Chan{{DeviceID: "d1", Channel: 2}, {DeviceID: "d2", Channel: 1}}, "from": time.Now().Add(-time.Hour), "to": time.Now()}
	if err := s.RPC.Call(ctx, rpc.MethodAISearch, outside, nil); code(err) != rpc.CodeNotFound {
		t.Fatalf("search outside the grant: %v", err)
	}

	// Before searching, no picture and no scan are this session's.
	if err := s.RPC.Call(ctx, rpc.MethodAIAppearancePicture, rpc.AIAppearanceParams{ID: 7}, nil); code(err) != rpc.CodeNotFound {
		t.Fatalf("picture before search: %v", err)
	}
	var res struct {
		Results []struct{ ID int64 } `json:"results"`
		JobID   string               `json:"jobId"`
	}
	in := map[string]any{"channels": []proto.Chan{{DeviceID: "d1", Channel: 2}}, "from": time.Now().Add(-time.Hour), "to": time.Now(), "kinds": []string{"person"}}
	if err := s.RPC.Call(ctx, rpc.MethodAISearch, in, &res); err != nil {
		t.Fatal(err)
	}
	if res.JobID != "j1" || len(res.Results) != 1 {
		t.Fatalf("search %+v", res)
	}
	var pic rpc.SnapshotResult
	if err := s.RPC.Call(ctx, rpc.MethodAIAppearancePicture, rpc.AIAppearanceParams{ID: 7}, &pic); err != nil || len(pic.Data) != 2 {
		t.Fatalf("picture of a result: %v %+v", err, pic)
	}
	if err := s.RPC.Call(ctx, rpc.MethodAIScanStatus, rpc.AIScanJobParams{JobID: "j1"}, nil); err != nil {
		t.Fatalf("own scan: %v", err)
	}
	if err := s.RPC.Call(ctx, rpc.MethodAIScanCancel, rpc.AIScanJobParams{JobID: "j2"}, nil); code(err) != rpc.CodeNotFound {
		t.Fatalf("cancel another's scan: %v", err)
	}

	// Results of its own scan reach it and make their pictures fetchable;
	// another scan's do not.
	e.srv.Notify(rpc.NotifyAIResult, map[string]any{"jobId": "j2", "appearance": map[string]any{"id": 99}})
	e.srv.Notify(rpc.NotifyAIResult, map[string]any{"jobId": "j1", "appearance": map[string]any{"id": 8}})
	e.srv.Notify(rpc.NotifyAIScanProgress, map[string]any{"jobId": "j1", "chunksDone": 1, "chunksTotal": 4})
	got := map[string]int{}
	deadline := time.After(5 * time.Second)
	for got[rpc.NotifyAIScanProgress] == 0 {
		select {
		case n := <-s.Notifications():
			got[n.Method]++
			if n.Method == rpc.NotifyAIResult {
				b, _ := json.Marshal(n.Params)
				var r struct {
					JobID string `json:"jobId"`
				}
				_ = json.Unmarshal(b, &r)
				if r.JobID != "j1" {
					t.Fatalf("result of another scan forwarded: %s", b)
				}
			}
		case <-deadline:
			t.Fatalf("notifications %+v", got)
		}
	}
	if got[rpc.NotifyAIResult] != 1 {
		t.Fatalf("results %+v", got)
	}
	if err := s.RPC.Call(ctx, rpc.MethodAIAppearancePicture, rpc.AIAppearanceParams{ID: 8}, nil); err != nil {
		t.Fatalf("picture of a notified result: %v", err)
	}
	if err := s.RPC.Call(ctx, rpc.MethodAIAppearancePicture, rpc.AIAppearanceParams{ID: 99}, nil); code(err) != rpc.CodeNotFound {
		t.Fatalf("picture of another scan's result: %v", err)
	}
	// AI configuration stays on the Hub.
	if err := s.RPC.Call(ctx, rpc.MethodAISettingsSet, map[string]any{"deviceId": "d1", "channel": 2, "enabled": true}, nil); code(err) != rpc.CodeForbidden {
		t.Fatalf("ai.settings.set: %v", err)
	}
}

func TestRemoteAISearchNeedsPermission(t *testing.T) {
	e := setup(t, "operator", nil)
	registerAI(e.srv)
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if containsPerm(s.Hello.Perms, proto.PermSearch) || !contains(s.Hello.Caps, proto.CapAISearch) {
		t.Fatalf("hello %+v", s.Hello)
	}
	var re *rpc.Error
	err = s.RPC.Call(context.Background(), rpc.MethodAILiveList, struct{}{}, nil)
	if !errors.As(err, &re) || re.Code != rpc.CodeForbidden {
		t.Fatalf("ai.live.list as operator: %v", err)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func containsPerm(list []proto.Perm, p proto.Perm) bool {
	for _, x := range list {
		if x == p {
			return true
		}
	}
	return false
}

// The AI video lab reads files on this computer: never offered to a paired
// phone, not even to the owner.
func TestRemoteAILabRefused(t *testing.T) {
	e := setup(t, "owner", []store.HubChan{{DeviceID: "d1", Channel: 2}})
	for _, m := range []string{rpc.MethodAILabOpen, rpc.MethodAILabStart, rpc.MethodAILabResult, rpc.MethodAILabPicture} {
		e.srv.Handle(m, func(context.Context, *rpc.Session, json.RawMessage) (any, error) { return struct{}{}, nil })
	}
	s, err := e.dial(t)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, m := range []string{rpc.MethodAILabOpen, rpc.MethodAILabStart, rpc.MethodAILabResult, rpc.MethodAILabPicture} {
		err := s.RPC.Call(context.Background(), m, map[string]any{"path": "/etc/hosts"}, nil)
		if err == nil {
			t.Fatalf("%s answered a phone", m)
		}
	}
}
