package app_test

import (
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestAILiveWatch(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)

	// No AI on this core.
	chans := []rpc.AISearchChannel{{DeviceID: d.ID, Channel: 1}, {DeviceID: d.ID, Channel: 2}}
	wantCode(t, call(c, rpc.MethodAILiveStart, rpc.AILiveStartParams{Channels: chans}, nil), rpc.CodeUnsupported)

	f := &fakeAI{}
	e.app.SetAI(f)
	wantCode(t, call(c, rpc.MethodAILiveStart, rpc.AILiveStartParams{}, nil), rpc.CodeInvalid)
	wantCode(t, call(c, rpc.MethodAILiveStart, rpc.AILiveStartParams{Channels: []rpc.AISearchChannel{{DeviceID: d.ID, Channel: 99}}}, nil), rpc.CodeNotFound)
	if f.liveHolds() != 0 {
		t.Fatal("a refused start must hold nothing")
	}

	var w rpc.AILiveStartResult
	if err := call(c, rpc.MethodAILiveStart, rpc.AILiveStartParams{Channels: chans}, &w); err != nil || w.WatchID == "" || w.Since.IsZero() {
		t.Fatalf("start: %+v %v", w, err)
	}
	if f.liveHolds() != 1 || len(f.held[0]) != 2 || f.held[0][1].Channel != 2 {
		t.Fatalf("held: %+v", f.held)
	}

	var l rpc.AILiveListResult
	if err := call(c, rpc.MethodAILiveList, struct{}{}, &l); err != nil || len(l.WatchIDs) != 1 || l.WatchIDs[0] != w.WatchID {
		t.Fatalf("list: %+v %v", l, err)
	}

	// Another connection neither sees nor stops it.
	other := e.connect()
	if err := call(other, rpc.MethodAILiveList, struct{}{}, &l); err != nil || len(l.WatchIDs) != 0 {
		t.Fatalf("other list: %+v %v", l, err)
	}
	wantCode(t, call(other, rpc.MethodAILiveStop, rpc.AILiveStopParams{WatchID: w.WatchID}, nil), rpc.CodeNotFound)
	if err := call(c, rpc.MethodAILiveStop, rpc.AILiveStopParams{WatchID: w.WatchID}, nil); err != nil || f.liveHolds() != 0 {
		t.Fatalf("stop: %v, %d holds", err, f.liveHolds())
	}
	wantCode(t, call(c, rpc.MethodAILiveStop, rpc.AILiveStopParams{WatchID: w.WatchID}, nil), rpc.CodeNotFound)

	// Closing the connection ends its watches.
	if err := call(other, rpc.MethodAILiveStart, rpc.AILiveStartParams{Channels: chans[:1]}, &w); err != nil {
		t.Fatal(err)
	}
	_ = other.Close()
	waitFor(t, "watch released on close", func() bool { return f.liveHolds() == 0 })
}

// A live search on channels with AI off still says when the detector cannot
// run, instead of "off".
func TestAIStatusCountsLiveSearch(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	e.app.SetAI(&fakeAI{status: ai.Status{Error: "vnvr-ai not installed"}})
	var st rpc.AIStatus
	if err := call(c, rpc.MethodAIStatus, struct{}{}, &st); err != nil || st.State != "off" {
		t.Fatalf("before: %+v %v", st, err)
	}
	var w rpc.AILiveStartResult
	if err := call(c, rpc.MethodAILiveStart, rpc.AILiveStartParams{Channels: []rpc.AISearchChannel{{DeviceID: d.ID, Channel: 1}}}, &w); err != nil {
		t.Fatal(err)
	}
	if err := call(c, rpc.MethodAIStatus, struct{}{}, &st); err != nil || st.State != "failed" || st.Error != "vnvr-ai not installed" {
		t.Fatalf("during: %+v %v", st, err)
	}
}

// A live search with notify asks the notifier for its cameras and kinds only.
func TestAILiveNotifyMatches(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	e.app.SetAI(&fakeAI{})
	var w rpc.AILiveStartResult
	p := rpc.AILiveStartParams{Channels: []rpc.AISearchChannel{{DeviceID: d.ID, Channel: 1}}, Kinds: []string{"person"}, Notify: true}
	if err := call(c, rpc.MethodAILiveStart, p, &w); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, tc := range []struct {
		e    model.Event
		want bool
	}{
		{model.Event{DeviceID: d.ID, Channel: 1, Kind: model.EventPerson, Source: model.SourceAI, Start: now}, true},
		{model.Event{DeviceID: d.ID, Channel: 1, Kind: model.EventVehicle, Source: model.SourceAI, Start: now}, false},
		{model.Event{DeviceID: d.ID, Channel: 2, Kind: model.EventPerson, Source: model.SourceAI, Start: now}, false},
		{model.Event{DeviceID: d.ID, Channel: 1, Kind: model.EventPerson, Start: now}, false},
		{model.Event{DeviceID: d.ID, Channel: 1, Kind: model.EventPerson, Source: model.SourceAI, Start: now.Add(-time.Hour)}, false},
	} {
		if got := e.app.LiveWants(tc.e); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.e, got, tc.want)
		}
	}
	wantCode(t, call(c, rpc.MethodAILiveStart, rpc.AILiveStartParams{Channels: p.Channels, Kinds: []string{"cat"}}, nil), rpc.CodeInvalid)
}
