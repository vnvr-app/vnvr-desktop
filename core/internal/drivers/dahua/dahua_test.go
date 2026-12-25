package dahua_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

const (
	user = "admin"
	pass = "Test#Pass:1"
)

var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0, 0xFF, 0xD9}

func fx(t *testing.T, name string) authtest.Reply {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "dahua", name))
	if err != nil {
		t.Fatal(err)
	}
	return authtest.Reply{ContentType: "text/plain;charset=utf-8", Body: b}
}

const (
	sysInfo   = "/cgi-bin/magicBox.cgi?action=getSystemInfo"
	devType   = "/cgi-bin/magicBox.cgi?action=getDeviceType"
	swVer     = "/cgi-bin/magicBox.cgi?action=getSoftwareVersion"
	maxRemote = "/cgi-bin/magicBox.cgi?action=getProductDefinition&name=MaxRemoteInputChannels"
	collect   = "/cgi-bin/devVideoInput.cgi?action=getCollect"
	titles    = "/cgi-bin/configManager.cgi?action=getConfig&name=ChannelTitle"
	camState  = "/cgi-bin/LogicDeviceManager.cgi?action=getCameraState&uniqueChannels[0]=-1"
	encode    = "/cgi-bin/configManager.cgi?action=getConfig&name=Encode"
)

func nvrFiles(t *testing.T) authtest.Files {
	return authtest.Files{
		sysInfo:                            fx(t, "nvr_systeminfo.txt"),
		devType:                            fx(t, "nvr_devicetype.txt"),
		swVer:                              fx(t, "nvr_softwareversion.txt"),
		maxRemote:                          fx(t, "nvr_maxremoteinput.txt"),
		titles:                             fx(t, "nvr_channeltitle.txt"),
		camState:                           fx(t, "nvr_camerastate.txt"),
		encode:                             fx(t, "nvr_encode.txt"),
		"/cgi-bin/snapshot.cgi?channel=1":  {ContentType: "image/jpeg", Body: jpeg},
		"/cgi-bin/snapshot.cgi?channel=12": {Status: 400, Body: fx(t, "bad_request.txt").Body},
	}
}

func ipcFiles(t *testing.T) authtest.Files {
	bad := fx(t, "bad_request.txt")
	bad.Status = 400
	return authtest.Files{
		sysInfo:   fx(t, "ipc_systeminfo.txt"),
		devType:   fx(t, "ipc_devicetype.txt"),
		swVer:     fx(t, "ipc_softwareversion.txt"),
		maxRemote: bad,
		collect:   fx(t, "ipc_getcollect.txt"),
		titles:    fx(t, "ipc_channeltitle.txt"),
		camState:  bad,
		encode:    fx(t, "ipc_encode.txt"),
	}
}

func serve(t *testing.T, h http.Handler) drivers.Target {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	return drivers.Target{Host: host, Port: p, Creds: model.Credentials{Username: user, Password: pass}}
}

func TestRegistered(t *testing.T) {
	if _, ok := drivers.Get(model.VendorDahua); !ok {
		t.Fatal("not registered")
	}
}

func TestNVR(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t)}
	tg := serve(t, h)
	d := dahua.Driver{}

	info, err := d.Probe(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := &model.DeviceInfo{Vendor: model.VendorDahua, Model: "DHI-NVR4208-4KS2", Serial: "TESTSERIAL000NVR",
		Firmware: "4.001.0000000.4.R,build:2021-03-10", ChannelCount: 8}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("probe:\n got %+v\nwant %+v", info, want)
	}

	chans, err := d.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 8 {
		t.Fatalf("%d channels", len(chans))
	}
	sub := model.StreamInfo{Codec: "h264", Width: 704, Height: 576}
	wantFirst := []model.Channel{
		{Index: 1, Name: "Front Gate", Online: true, HasAudio: true, Main: model.StreamInfo{Codec: "h265", Width: 2560, Height: 1440}, Sub: sub},
		{Index: 2, Name: "Parking", Online: true, Main: model.StreamInfo{Codec: "h264", Width: 1920, Height: 1080}, Sub: sub},
		{Index: 3, Name: "Kho = Warehouse", Online: false, Main: model.StreamInfo{Codec: "h264", Width: 1920, Height: 1080}, Sub: sub},
		{Index: 4, Name: "Lobby", Online: true, Main: model.StreamInfo{Codec: "h265", Width: 3840, Height: 2160}, Sub: sub},
		{Index: 5, Name: "Channel 5", Online: false},
	}
	if !reflect.DeepEqual(chans[:5], wantFirst) {
		t.Fatalf("channels:\n got %+v\nwant %+v", chans[:5], wantFirst)
	}

	img, err := d.Snapshot(context.Background(), tg, 1)
	if err != nil || !reflect.DeepEqual(img, jpeg) {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := d.Snapshot(context.Background(), tg, 12); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatalf("snapshot 12: %v", err)
	}
}

func TestIPCWithSHA256(t *testing.T) {
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Algorithm: "SHA-256", Next: ipcFiles(t)})
	d := dahua.Driver{}
	info, err := d.Probe(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if info.Model != "IPC-HFW2431S-S-S2" || info.ChannelCount != 1 || info.Firmware != "2.800.0000000.25.R,build:2020-07-03" {
		t.Fatalf("%+v", info)
	}
	chans, err := d.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Channel{{Index: 1, Name: "IPC", Online: true, HasAudio: true,
		Main: model.StreamInfo{Codec: "h265", Width: 2688, Height: 1520}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 480}}}
	if !reflect.DeepEqual(chans, want) {
		t.Fatalf("got %+v", chans)
	}
}

func TestWrongPassword(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t)}
	tg := serve(t, h)
	tg.Creds.Password = "wrong"
	if _, err := (dahua.Driver{}).Probe(context.Background(), tg); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("got %v", err)
	}
	if _, fail, _ := h.Stats(); fail != 1 {
		t.Fatalf("device saw %d failed logins, want 1", fail)
	}
}

func TestLocked(t *testing.T) {
	body := fx(t, "locked.txt").Body
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t), Reject: func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write(body)
	}}
	tg := serve(t, h)
	tg.Creds.Password = "wrong"
	if _, err := (dahua.Driver{}).Probe(context.Background(), tg); !errors.Is(err, drivers.ErrLocked) {
		t.Fatalf("got %v", err)
	}
}

func TestLiveSource(t *testing.T) {
	d := dahua.Driver{}
	tg := drivers.Target{Host: "192.168.1.108", Creds: model.Credentials{Username: "admin", Password: "p&ss=1 #"}}
	got, err := d.LiveSource(tg, 3, model.StreamSub)
	want := "rtsp://admin:p%26ss%3D1%20%23@192.168.1.108:554/cam/realmonitor?channel=3&subtype=1"
	if err != nil || got != want {
		t.Fatalf("%v\n got %s\nwant %s", err, got, want)
	}
	got, _ = d.LiveSource(tg, 1, model.StreamMain)
	if want := "rtsp://admin:p%26ss%3D1%20%23@192.168.1.108:554/cam/realmonitor?channel=1&subtype=0"; got != want {
		t.Fatalf("got %s", got)
	}
	if _, err := d.LiveSource(tg, 0, model.StreamMain); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatal(err)
	}
}

// A recorder without getCameraState: slots with no codec are offline.
func TestNVRWithoutCameraState(t *testing.T) {
	files := nvrFiles(t)
	bad := fx(t, "bad_request.txt")
	bad.Status = 400
	files[camState] = bad
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	chans, err := dahua.Driver{}.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if !chans[0].Online || !chans[2].Online {
		t.Fatalf("channels with a codec must stay online: %+v", chans[:3])
	}
	if chans[4].Online {
		t.Fatalf("empty slot 5 must be offline: %+v", chans[4])
	}
}
