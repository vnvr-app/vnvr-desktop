package app_test

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func TestTalkRejectsUnknownDeviceAndTalk(t *testing.T) {
	c := newEnv(t).connect()
	wantCode(t, call(c, rpc.MethodTalkOpen, rpc.PTZChannelParams{DeviceID: "nope", Channel: 1}, nil), rpc.CodeNotFound)
	wantCode(t, call(c, rpc.MethodTalkData, rpc.TalkDataParams{TalkID: "t1", Data: []byte{0, 0}}, nil), rpc.CodeNotFound)
	if err := call(c, rpc.MethodTalkClose, rpc.TalkCloseParams{TalkID: "t1"}, nil); err != nil {
		t.Fatal(err)
	}
}
