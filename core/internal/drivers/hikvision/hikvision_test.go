package hikvision_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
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
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "hikvision", name))
	if err != nil {
		t.Fatal(err)
	}
	return authtest.Reply{ContentType: "application/xml", Body: b}
}

func withStatus(r authtest.Reply, status int) authtest.Reply { r.Status = status; return r }

func nvrFiles(t *testing.T) authtest.Files {
	return authtest.Files{
		"/ISAPI/System/deviceInfo":                      fx(t, "nvr_deviceInfo.xml"),
		"/ISAPI/ContentMgmt/InputProxy/channels":        fx(t, "nvr_inputproxy_channels.xml"),
		"/ISAPI/ContentMgmt/InputProxy/channels/status": fx(t, "nvr_inputproxy_status.xml"),
		"/ISAPI/Streaming/channels":                     fx(t, "nvr_streaming_channels.xml"),
		"/ISAPI/Streaming/channels/101/picture":         {ContentType: "image/jpeg", Body: jpeg},
		"/ISAPI/Streaming/channels/901/picture":         {Status: 404},
	}
}

func ipcFiles(t *testing.T) authtest.Files {
	return authtest.Files{
		"/ISAPI/System/deviceInfo":               fx(t, "ipc_deviceInfo.xml"),
		"/ISAPI/ContentMgmt/InputProxy/channels": withStatus(fx(t, "notsupport.xml"), 403),
		"/ISAPI/System/Video/inputs/channels":    fx(t, "ipc_video_inputs.xml"),
		"/ISAPI/Streaming/channels":              fx(t, "ipc_streaming_channels.xml"),
	}
}

func serve(t *testing.T, h *authtest.Handler) drivers.Target {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	return drivers.Target{Host: host, Port: p, Creds: model.Credentials{Username: user, Password: pass}}
}

func TestRegistered(t *testing.T) {
	if _, ok := drivers.Get(model.VendorHikvision); !ok {
		t.Fatal("not registered")
	}
}

func TestNVR(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t)}
	tg := serve(t, h)
	d := hikvision.Driver{}

	info, err := d.Probe(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := &model.DeviceInfo{Vendor: model.VendorHikvision, Model: "DS-7608NI-K2",
		Serial: "DS-7608NI-K20000000000000000000TEST", Firmware: "V4.30.085 build 200916", ChannelCount: 4}
	if !reflect.DeepEqual(info, want) {
		t.Fatalf("probe:\n got %+v\nwant %+v", info, want)
	}

	chans, err := d.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	wantCh := []model.Channel{
		{Index: 1, Name: "Front Gate", Online: true, HasAudio: true,
			Main: model.StreamInfo{Codec: "h265", Width: 2560, Height: 1440}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}},
		{Index: 2, Name: "Parking", Online: true,
			Main: model.StreamInfo{Codec: "h264", Width: 1920, Height: 1080}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}},
		{Index: 3, Name: "Warehouse", Online: false,
			Main: model.StreamInfo{Codec: "h264", Width: 1920, Height: 1080}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}},
		{Index: 4, Name: "Lobby", Online: true,
			Main: model.StreamInfo{Codec: "h265", Width: 3840, Height: 2160}, Sub: model.StreamInfo{Codec: "h264", Width: 704, Height: 576}},
	}
	if !reflect.DeepEqual(chans, wantCh) {
		t.Fatalf("channels:\n got %+v\nwant %+v", chans, wantCh)
	}

	img, err := d.Snapshot(context.Background(), tg, 1)
	if err != nil || !reflect.DeepEqual(img, jpeg) {
		t.Fatalf("snapshot: %v", err)
	}
	if _, err := d.Snapshot(context.Background(), tg, 9); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatalf("snapshot 9: %v", err)
	}
	if _, err := d.Snapshot(context.Background(), tg, 0); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatalf("snapshot 0: %v", err)
	}
	// One digest challenge per client; the nonce is reused afterwards.
	if _, fail, _ := h.Stats(); fail != 0 {
		t.Fatalf("failures %d", fail)
	}
}

func TestDVRAnalogInputs(t *testing.T) {
	// Turbo HD DVRs answer InputProxy with HTTP 200 and no channels. The
	// analog ports are only on Video/inputs.
	files := authtest.Files{
		"/ISAPI/System/deviceInfo":               fx(t, "nvr_deviceInfo.xml"),
		"/ISAPI/ContentMgmt/InputProxy/channels": fx(t, "dvr_inputproxy_channels.xml"),
		"/ISAPI/System/Video/inputs/channels":    fx(t, "dvr_video_inputs.xml"),
		"/ISAPI/Streaming/channels":              fx(t, "nvr_streaming_channels.xml"),
	}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	d := hikvision.Driver{}

	info, err := d.Probe(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if info.ChannelCount != 4 {
		t.Fatalf("channel count %d", info.ChannelCount)
	}
	chans, err := d.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Channel{
		{Index: 1, Name: "Camera 01", Online: true, HasAudio: true,
			Main: model.StreamInfo{Codec: "h265", Width: 2560, Height: 1440}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}},
		{Index: 2, Name: "Camera 02", Online: false,
			Main: model.StreamInfo{Codec: "h264", Width: 1920, Height: 1080}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}},
		{Index: 3, Name: "Camera 03", Online: true,
			Main: model.StreamInfo{Codec: "h264", Width: 1920, Height: 1080}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}},
		{Index: 4, Name: "Camera 04", Online: false,
			Main: model.StreamInfo{Codec: "h265", Width: 3840, Height: 2160}, Sub: model.StreamInfo{Codec: "h264", Width: 704, Height: 576}},
	}
	if !reflect.DeepEqual(chans, want) {
		t.Fatalf("channels:\n got %+v\nwant %+v", chans, want)
	}
}

func TestHybridKeepsAnalogAndIPChannels(t *testing.T) {
	files := nvrFiles(t)
	files["/ISAPI/System/Video/inputs/channels"] = authtest.Reply{ContentType: "application/xml", Body: []byte(`<VideoInputChannelList>
<VideoInputChannel><id>1</id><name>Door</name><videoInputEnabled>true</videoInputEnabled><resDesc>1920*1080*25</resDesc></VideoInputChannel>
<VideoInputChannel><id>5</id><name>Camera 05</name><videoInputEnabled>false</videoInputEnabled></VideoInputChannel>
</VideoInputChannelList>`)}
	// The IP camera occupies channel 5; the disabled analog slot is the same port.
	files["/ISAPI/ContentMgmt/InputProxy/channels"] = authtest.Reply{ContentType: "application/xml", Body: []byte(`<InputProxyChannelList>
<InputProxyChannel><id>5</id><name>Lobby</name></InputProxyChannel>
</InputProxyChannelList>`)}
	files["/ISAPI/ContentMgmt/InputProxy/channels/status"] = authtest.Reply{ContentType: "application/xml", Body: []byte(`<InputProxyChannelStatusList>
<InputProxyChannelStatus><id>5</id><online>true</online><chanDetectResult>connect</chanDetectResult></InputProxyChannelStatus>
</InputProxyChannelStatusList>`)}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	chans, err := hikvision.Driver{}.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 2 || chans[0].Index != 1 || chans[0].Name != "Door" || !chans[0].Online ||
		chans[1].Index != 5 || chans[1].Name != "Lobby" || !chans[1].Online {
		t.Fatalf("got %+v", chans)
	}
}

func TestNVRKeepsIPChannelsWhenVideoInputsFail(t *testing.T) {
	files := nvrFiles(t)
	files["/ISAPI/System/Video/inputs/channels"] = authtest.Reply{Status: 500, Body: []byte("error")}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	chans, err := hikvision.Driver{}.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 4 || chans[0].Name != "Front Gate" {
		t.Fatalf("got %+v", chans)
	}
}

func TestNVRSlotsWithoutStreamAreNotCameras(t *testing.T) {
	var slots strings.Builder
	for i := 1; i <= 16; i++ {
		fmt.Fprintf(&slots, "<VideoInputChannel><id>%d</id><videoInputEnabled>true</videoInputEnabled></VideoInputChannel>", i)
	}
	files := nvrFiles(t)
	files["/ISAPI/System/Video/inputs/channels"] = authtest.Reply{ContentType: "application/xml",
		Body: []byte("<VideoInputChannelList>" + slots.String() + "</VideoInputChannelList>")}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	chans, err := hikvision.Driver{}.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 4 || chans[0].Name != "Front Gate" || chans[3].Index != 4 {
		t.Fatalf("got %+v", chans)
	}
}

func TestRecorderWithoutCamerasListsNone(t *testing.T) {
	files := authtest.Files{
		"/ISAPI/System/deviceInfo":               fx(t, "nvr_deviceInfo.xml"),
		"/ISAPI/ContentMgmt/InputProxy/channels": fx(t, "dvr_inputproxy_channels.xml"),
	}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	chans, err := hikvision.Driver{}.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 0 {
		t.Fatalf("got %+v", chans)
	}
}

func TestEmptyProxyFallsBackToStreams(t *testing.T) {
	files := authtest.Files{
		"/ISAPI/System/deviceInfo":               fx(t, "nvr_deviceInfo.xml"),
		"/ISAPI/ContentMgmt/InputProxy/channels": fx(t, "dvr_inputproxy_channels.xml"),
		"/ISAPI/Streaming/channels":              fx(t, "nvr_streaming_channels.xml"),
	}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: files})
	chans, err := hikvision.Driver{}.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if len(chans) != 4 || chans[0].Name != "Front Gate" || chans[3].Index != 4 {
		t.Fatalf("got %+v", chans)
	}
}

func TestIPCWithSHA256(t *testing.T) {
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Algorithm: "SHA-256", Next: ipcFiles(t)})
	d := hikvision.Driver{}
	info, err := d.Probe(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if info.Model != "DS-2CD2143G2-I" || info.ChannelCount != 1 {
		t.Fatalf("%+v", info)
	}
	chans, err := d.Channels(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := []model.Channel{{Index: 1, Name: "Camera 01", Online: true, HasAudio: true,
		Main: model.StreamInfo{Codec: "h265", Width: 2688, Height: 1520}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 480}}}
	if !reflect.DeepEqual(chans, want) {
		t.Fatalf("got %+v", chans)
	}
}

func TestWrongPassword(t *testing.T) {
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t)}
	tg := serve(t, h)
	tg.Creds.Password = "wrong"
	_, err := hikvision.Driver{}.Probe(context.Background(), tg)
	if !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("got %v", err)
	}
	if _, fail, _ := h.Stats(); fail != 1 {
		t.Fatalf("device saw %d failed logins, want 1", fail)
	}
}

func TestLocked(t *testing.T) {
	locked := fx(t, "locked_usercheck.xml")
	h := &authtest.Handler{User: user, Pass: pass, Next: nvrFiles(t), Reject: func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(401)
		w.Write(locked.Body)
	}}
	tg := serve(t, h)
	tg.Creds.Password = "wrong"
	_, err := hikvision.Driver{}.Probe(context.Background(), tg)
	if !errors.Is(err, drivers.ErrLocked) {
		t.Fatalf("got %v", err)
	}
}

func TestUnreachable(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	_, err := hikvision.Driver{}.Probe(context.Background(), drivers.Target{Host: "127.0.0.1", Port: port})
	if !errors.Is(err, drivers.ErrUnreachable) {
		t.Fatalf("got %v", err)
	}
}

func TestLiveSource(t *testing.T) {
	d := hikvision.Driver{}
	tg := drivers.Target{Host: "192.168.1.64", Creds: model.Credentials{Username: "admin", Password: "a@b:c/d"}}
	cases := []struct {
		ch   int
		kind model.StreamKind
		want string
	}{
		{1, model.StreamMain, "rtsp://admin:a%40b%3Ac%2Fd@192.168.1.64:554/Streaming/Channels/101"},
		{1, model.StreamSub, "rtsp://admin:a%40b%3Ac%2Fd@192.168.1.64:554/Streaming/Channels/102"},
		{16, model.StreamMain, "rtsp://admin:a%40b%3Ac%2Fd@192.168.1.64:554/Streaming/Channels/1601"},
	}
	for _, c := range cases {
		got, err := d.LiveSource(tg, c.ch, c.kind)
		if err != nil || got != c.want {
			t.Errorf("ch %d %s: %v %s", c.ch, c.kind, err, got)
		}
	}
	if _, err := d.LiveSource(tg, 0, model.StreamMain); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatal(err)
	}
}
