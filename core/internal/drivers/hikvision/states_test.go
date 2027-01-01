package hikvision_test

import (
	"context"
	"errors"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
)

func TestChannelStates(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t)}
	s, err := hikvision.Driver{}.ChannelStates(context.Background(), serve(t, h))
	if err != nil {
		t.Fatal(err)
	}
	if s.Of(1) != drivers.StateUp || s.Of(3) != drivers.StateDown || s.Of(4) != drivers.StateUp || s.Of(9) != drivers.StateUnknown {
		t.Fatalf("%+v", s)
	}
	if h.Challenges > 1 || h.Failures != 0 {
		t.Fatalf("%d challenges, %d failures", h.Challenges, h.Failures)
	}
}

func TestChannelStatesAnalog(t *testing.T) {
	f := authtest.Files{"/ISAPI/System/Video/inputs/channels": {ContentType: "application/xml", Body: []byte(`<VideoInputChannelList>
		<VideoInputChannel><id>1</id><videoInputEnabled>true</videoInputEnabled><name>A</name><resDesc>1080P25</resDesc></VideoInputChannel>
		<VideoInputChannel><id>2</id><videoInputEnabled>true</videoInputEnabled><name>B</name><resDesc>NO VIDEO</resDesc></VideoInputChannel>
		<VideoInputChannel><id>3</id><videoInputEnabled>false</videoInputEnabled><name>C</name><resDesc>NO VIDEO</resDesc></VideoInputChannel>
	</VideoInputChannelList>`)}}
	s, err := hikvision.Driver{}.ChannelStates(context.Background(), serve(t, &authtest.Handler{User: user, Pass: pass, Next: f}))
	if err != nil || s.Of(1) != drivers.StateUp || s.Of(2) != drivers.StateDown || s.Of(3) != drivers.StateUnused {
		t.Fatalf("%+v %v", s, err)
	}
}

func TestChannelStatesRefused(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: "other", Next: nvrFiles(t)}
	if _, err := (hikvision.Driver{}).ChannelStates(context.Background(), serve(t, h)); !errors.Is(err, drivers.ErrAuth) || h.Failures != 1 {
		t.Fatalf("%v, %d wrong logins sent", err, h.Failures)
	}
}
