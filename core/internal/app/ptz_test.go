package app_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestPTZMoveRepeatStopAndDeadman(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	mv := rpc.PTZParams{DeviceID: d.ID, Channel: 2, Pan: 0.5}

	// The same move resent while held reaches the device once.
	for i := 0; i < 3; i++ {
		if err := call(c, rpc.MethodPTZMove, mv, nil); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := call(c, rpc.MethodPTZStop, rpc.PTZChannelParams{DeviceID: d.ID, Channel: 2}, nil); err != nil {
		t.Fatal(err)
	}
	want := []string{"move 2 0.5 0.0 0.0", "stop 2"}
	if got := e.hik.PTZCalls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls %v, want %v", got, want)
	}

	// No resend: the core stops the head by itself.
	mv.Pan, mv.Zoom = 0, -1
	if err := call(c, rpc.MethodPTZMove, mv, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(800 * time.Millisecond)
	want = append(want, "move 2 0.0 0.0 -1.0", "stop 2")
	if got := e.hik.PTZCalls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("after dead-man: %v, want %v", got, want)
	}

	if err := call(c, rpc.MethodPTZPresetGoto, rpc.PTZPresetParams{DeviceID: d.ID, Channel: 2, Preset: 3}, nil); err != nil {
		t.Fatal(err)
	}
	wantCode(t, call(c, rpc.MethodPTZMove, rpc.PTZParams{DeviceID: d.ID, Channel: 2, Pan: 2}, nil), rpc.CodeInvalid)
}
