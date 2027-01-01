package dahua_test

import (
	"context"
	"errors"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
)

const videoLoss = "/cgi-bin/eventManager.cgi?action=getEventIndexes&code=VideoLoss"

func TestChannelStates(t *testing.T) {
	f := nvrFiles(t)
	f[videoLoss] = authtest.Reply{Body: []byte("channels[0]=3\r\nchannels[1]=10\r\n")}
	h := &authtest.Handler{User: user, Pass: pass, Next: f}
	s, err := dahua.Driver{}.ChannelStates(context.Background(), serve(t, h))
	if err != nil {
		t.Fatal(err)
	}
	// 1 connected, 3 not; 4 connected but without video; 11 an analog input
	// without video, 12 one with.
	if s.Of(1) != drivers.StateUp || s.Of(3) != drivers.StateDown || s.Of(4) != drivers.StateDown || s.Of(11) != drivers.StateDown || s.Of(12) != drivers.StateUp {
		t.Fatalf("%+v", s)
	}
	if h.Challenges > 1 || h.Failures != 0 {
		t.Fatalf("%d challenges, %d failures", h.Challenges, h.Failures)
	}
}

func TestChannelStatesNoLoss(t *testing.T) {
	bad := authtest.Reply{Status: 400, Body: []byte("Error\r\nBad Request!\r\n")}
	f := authtest.Files{camState: bad, videoLoss: {Status: 400, Body: []byte("Error: No Events\r\n")}}
	s, err := dahua.Driver{}.ChannelStates(context.Background(), serve(t, &authtest.Handler{User: user, Pass: pass, Next: f}))
	if err != nil || s.Of(1) != drivers.StateUp {
		t.Fatalf("no video loss: %+v %v", s, err)
	}
	// A device that answers neither question says nothing about its cameras.
	f[videoLoss] = bad
	if s, err = (dahua.Driver{}).ChannelStates(context.Background(), serve(t, &authtest.Handler{User: user, Pass: pass, Next: f})); !errors.Is(err, drivers.ErrUnsupported) || s.Of(1) != drivers.StateUnknown {
		t.Fatalf("%+v %v", s, err)
	}
}
