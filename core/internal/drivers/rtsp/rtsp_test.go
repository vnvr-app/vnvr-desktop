package rtsp_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestRegistered(t *testing.T) {
	if _, ok := drivers.Get(model.VendorRTSP); !ok {
		t.Fatal("rtsp driver not registered")
	}
}

func TestProbeValidates(t *testing.T) {
	d := rtsp.Driver{}
	// rtsps is not contacted: go2rtc decides when it plays.
	info, err := d.Probe(context.Background(), drivers.Target{RTSPURL: "RTSPS://[fe80::2]:322/a"})
	if err != nil || info.ChannelCount != 1 || info.Vendor != model.VendorRTSP {
		t.Errorf("rtsps: %v %+v", err, info)
	}
	bad := []string{"", "http://192.168.1.20/", "rtsp:///nohost", "rtsp://host:99999/", "192.168.1.20:554", "rtsp:opaque"}
	for _, u := range bad {
		_, err := d.Probe(context.Background(), drivers.Target{RTSPURL: u})
		if !errors.Is(err, rtsp.ErrBadURL) {
			t.Errorf("%q: got %v", u, err)
		}
	}
	// The error never echoes the URL (it may hold a password).
	_, err = d.Probe(context.Background(), drivers.Target{RTSPURL: "ftp://u:secret@h/"})
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("got %v", err)
	}
}

func TestLiveSourceEscapesCredentials(t *testing.T) {
	d := rtsp.Driver{}
	pw := `p@ss:w/rd#%?& "x"`
	tg := drivers.Target{RTSPURL: "rtsp://192.168.1.20:554/Streaming/Channels/101?transportmode=unicast",
		Creds: model.Credentials{Username: "ad min", Password: pw}}
	src, err := d.LiveSource(tg, 1, model.StreamMain)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := u.User.Password()
	if u.User.Username() != "ad min" || got != pw {
		t.Fatalf("round trip lost credentials: %q %q", u.User.Username(), got)
	}
	if u.Host != "192.168.1.20:554" || u.Path != "/Streaming/Channels/101" || u.RawQuery != "transportmode=unicast" {
		t.Fatalf("url changed: %s %s %s", u.Host, u.Path, u.RawQuery)
	}
	if _, err := d.LiveSource(tg, 2, model.StreamMain); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatalf("channel 2: %v", err)
	}
}

func TestLiveSourceKeepsURLCredentialsWithoutTargetCreds(t *testing.T) {
	src, err := rtsp.Driver{}.LiveSource(drivers.Target{RTSPURL: "rtsp://u:p@10.0.0.2/x"}, 1, model.StreamSub)
	if err != nil || src != "rtsp://u:p@10.0.0.2/x" {
		t.Fatalf("%v %s", err, src)
	}
}

func TestSnapshotUnsupported(t *testing.T) {
	_, err := rtsp.Driver{}.Snapshot(context.Background(), drivers.Target{RTSPURL: "rtsp://10.0.0.2/x"}, 1)
	if !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestURL(t *testing.T) {
	u := rtsp.URL("fe80::1", 0, "/cam/realmonitor", url.Values{"channel": {"3"}, "subtype": {"1"}})
	if s := u.String(); s != "rtsp://[fe80::1]:554/cam/realmonitor?channel=3&subtype=1" {
		t.Fatal(s)
	}
}
