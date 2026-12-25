package dahua_test

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
)

var (
	_ drivers.NetworkConfigurer = dahua.Driver{}
	_ drivers.PortConfigurer    = dahua.Driver{}
	_ drivers.NameConfigurer    = dahua.Driver{}
	_ drivers.ChannelTitler     = dahua.Driver{}
	_ drivers.TimeConfigurer    = dahua.Driver{}
	_ drivers.Encoder           = dahua.Driver{}
	_ drivers.PasswordChanger   = dahua.Driver{}
	_ drivers.Rebooter          = dahua.Driver{}
)

// Config tables of a fake device. Addresses are documentation ranges, the
// MAC is a locally administered placeholder.
var cfgTables = map[string]string{
	"Network": `table.Network.DefaultInterface=eth1
table.Network.Domain=dahua
table.Network.Hostname=NVR
table.Network.eth0.DhcpEnable=true
table.Network.eth0.IPAddress=0.0.0.0
table.Network.eth1.DefaultGateway=192.0.2.1
table.Network.eth1.DhcpEnable=false
table.Network.eth1.DnsServers[0]=192.0.2.53
table.Network.eth1.DnsServers[1]=198.51.100.53
table.Network.eth1.IPAddress=192.0.2.108
table.Network.eth1.MTU=1500
table.Network.eth1.PhysicalAddress=02:00:00:00:00:01
table.Network.eth1.SubnetMask=255.255.255.0
`,
	"DVRIP":        "table.DVRIP.MaxConnections=10\r\ntable.DVRIP.SSLPort=37779\r\ntable.DVRIP.TCPPort=37777\r\ntable.DVRIP.UDPPort=37778\r\n",
	"Web":          "table.Web.Enable=true\r\ntable.Web.Port=80\r\n",
	"RTSP":         "table.RTSP.Enable=true\r\ntable.RTSP.Port=554\r\ntable.RTSP.RTP.EndPort=40000\r\ntable.RTSP.RTP.StartPort=20000\r\n",
	"General":      "table.General.LocalNo=8\r\ntable.General.MachineName=Kho Hang\r\n",
	"ChannelTitle": "table.ChannelTitle[0].Name=Front Gate\r\ntable.ChannelTitle[1].Name=Kho = Warehouse\r\n",
	"NTP": "table.NTP.Address=pool.ntp.org\r\ntable.NTP.Enable=true\r\ntable.NTP.Port=123\r\n" +
		"table.NTP.TimeZone=12\r\ntable.NTP.TimeZoneDesc=Bangkok\r\ntable.NTP.UpdatePeriod=60\r\n",
	"Locales": "table.Locales.DSTEnable=false\r\ntable.Locales.TimeFormat=yyyy-MM-dd HH:mm:ss\r\n",
	"Encode": `table.Encode[0].MainFormat[0].Video.BitRate=4096
table.Encode[0].MainFormat[0].Video.BitRateControl=VBR
table.Encode[0].MainFormat[0].Video.Compression=H.265
table.Encode[0].MainFormat[0].Video.FPS=25.000000
table.Encode[0].MainFormat[0].Video.GOP=50
table.Encode[0].MainFormat[0].Video.Height=1440
table.Encode[0].MainFormat[0].Video.Width=2560
table.Encode[0].ExtraFormat[0].Video.BitRate=512
table.Encode[0].ExtraFormat[0].Video.BitRateControl=CBR
table.Encode[0].ExtraFormat[0].Video.Compression=H.264H
table.Encode[0].ExtraFormat[0].Video.FPS=15
table.Encode[0].ExtraFormat[0].Video.GOP=30
table.Encode[0].ExtraFormat[0].Video.Height=576
table.Encode[0].ExtraFormat[0].Video.Width=704
table.Encode[1].MainFormat[0].Video.Compression=H.264
`,
}

const caps1 = `caps.MainFormat[0].Video.BitRateOptions=1024,8192
caps.MainFormat[0].Video.CompressionTypes=H.264,H.265,MJPG,H.264H
caps.MainFormat[0].Video.FPSMax=25
caps.MainFormat[0].Video.ResolutionTypes=1080P,2560x1440,Weird
caps.ExtraFormat[0].Video.BitRateOptions=32,1024
caps.ExtraFormat[0].Video.CompressionTypes=H.264,MJPG
caps.ExtraFormat[0].Video.FPSMax=15
caps.ExtraFormat[0].Video.ResolutionTypes=D1,CIF
`

// cfgDevice serves getConfig from tables (a missing table answers 400 like
// the firmware) and records every other request, answering reply.
type cfgDevice struct {
	mu     sync.Mutex
	tables map[string]string
	caps   string
	reply  string // answer to writes; "" means "OK"
	writes []string
}

func (d *cfgDevice) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.URL.Path == "/cgi-bin/configManager.cgi" && q.Get("action") == "getConfig" {
		body, ok := d.tables[q.Get("name")]
		if !ok {
			w.WriteHeader(400)
			w.Write([]byte("Error\r\nBad Request!\r\n"))
			return
		}
		w.Write([]byte(body))
		return
	}
	if r.URL.Path == "/cgi-bin/encode.cgi" {
		if d.caps == "" {
			w.WriteHeader(400)
			w.Write([]byte("Error\r\nBad Request!\r\n"))
			return
		}
		w.Write([]byte(d.caps))
		return
	}
	d.mu.Lock()
	d.writes = append(d.writes, r.URL.RequestURI())
	d.mu.Unlock()
	if d.reply == "" {
		w.Write([]byte("OK\r\n"))
		return
	}
	w.Write([]byte(d.reply))
}

func newCfgDevice(t *testing.T) (*cfgDevice, drivers.Target) {
	tables := map[string]string{}
	for k, v := range cfgTables {
		tables[k] = v
	}
	d := &cfgDevice{tables: tables, caps: caps1}
	return d, serve(t, &authtest.Handler{User: user, Pass: pass, Next: d})
}

func (d *cfgDevice) wantWrites(t *testing.T, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(d.writes, want) {
		t.Fatalf("writes:\n got %q\nwant %q", d.writes, want)
	}
	d.writes = nil
}

var ctx = context.Background()

func TestNetworkConfig(t *testing.T) {
	d, tg := newCfgDevice(t)
	dr := dahua.Driver{}
	got, err := dr.Network(ctx, tg)
	if err != nil {
		t.Fatal(err)
	}
	want := drivers.NetConfig{Address: "192.0.2.108", Mask: "255.255.255.0", Gateway: "192.0.2.1",
		DNS1: "192.0.2.53", DNS2: "198.51.100.53", MAC: "02:00:00:00:00:01", MTU: 1500}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	got.Address, got.DNS2 = "192.0.2.20", ""
	if err := dr.SetNetwork(ctx, tg, got); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig&Network.eth1.DhcpEnable=false"+
		"&Network.eth1.IPAddress=192.0.2.20&Network.eth1.SubnetMask=255.255.255.0"+
		"&Network.eth1.DefaultGateway=192.0.2.1&Network.eth1.DnsServers[0]=192.0.2.53")

	if err := dr.SetNetwork(ctx, tg, drivers.NetConfig{DHCP: true}); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig&Network.eth1.DhcpEnable=true")

	if err := dr.SetNetwork(ctx, tg, drivers.NetConfig{Address: "192.0.2.300", Mask: "255.255.255.0"}); err == nil {
		t.Fatal("bad address accepted")
	}
	d.wantWrites(t)

	d.reply = "Error\r\n"
	if err := dr.SetNetwork(ctx, tg, want); err == nil || errors.Is(err, drivers.ErrUnsupported) {
		t.Fatalf("refused write: %v", err)
	}

	delete(d.tables, "Network")
	if _, err := dr.Network(ctx, tg); !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatalf("no table: %v", err)
	}
}

func TestPortConfig(t *testing.T) {
	d, tg := newCfgDevice(t)
	dr := dahua.Driver{}
	got, err := dr.Ports(ctx, tg)
	if err != nil {
		t.Fatal(err)
	}
	if want := (drivers.PortConfig{HTTP: 80, RTSP: 554, SDK: 37777}); got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
	// HTTPS is not reported, so it is not written; the HTTP port goes last.
	if err := dr.SetPorts(ctx, tg, drivers.PortConfig{HTTP: 8080, HTTPS: 8443, RTSP: 5540, SDK: 0}); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t,
		"/cgi-bin/configManager.cgi?action=setConfig&RTSP.Port=5540",
		"/cgi-bin/configManager.cgi?action=setConfig&Web.Port=8080")

	// Older firmware: ports in the Network table.
	delete(d.tables, "DVRIP")
	delete(d.tables, "Web")
	d.tables["Network"] += "table.Network.HttpPort=81\r\ntable.Network.HttpsPort=443\r\ntable.Network.TCPPort=37778\r\n"
	got, err = dr.Ports(ctx, tg)
	if err != nil || got != (drivers.PortConfig{HTTP: 81, HTTPS: 443, RTSP: 554, SDK: 37778}) {
		t.Fatalf("network ports %+v %v", got, err)
	}
	if err := dr.SetPorts(ctx, tg, drivers.PortConfig{HTTP: 82, HTTPS: 444, SDK: 37777}); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig&Network.TCPPort=37777&Network.HttpsPort=444&Network.HttpPort=82")

	if err := dr.SetPorts(ctx, tg, drivers.PortConfig{HTTP: 70000}); err == nil {
		t.Fatal("out of range accepted")
	}
	d.tables = map[string]string{}
	if _, err := dr.Ports(ctx, tg); !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatalf("no tables: %v", err)
	}
}

func TestDeviceNameAndTitle(t *testing.T) {
	d, tg := newCfgDevice(t)
	dr := dahua.Driver{}
	if n, err := dr.DeviceName(ctx, tg); err != nil || n != "Kho Hang" {
		t.Fatalf("%q %v", n, err)
	}
	if err := dr.SetDeviceName(ctx, tg, "Kho & Bãi"); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig&General.MachineName=Kho%20%26%20B%C3%A3i")

	if s, err := dr.ChannelTitle(ctx, tg, 2); err != nil || s != "Kho = Warehouse" {
		t.Fatalf("%q %v", s, err)
	}
	if err := dr.SetChannelTitle(ctx, tg, 2, "Cổng sau=2"); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig&ChannelTitle[1].Name=C%E1%BB%95ng%20sau%3D2")
	if _, err := dr.ChannelTitle(ctx, tg, 5); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatal(err)
	}
	if err := dr.SetChannelTitle(ctx, tg, 0, "x"); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatal(err)
	}
	d.wantWrites(t)

	delete(d.tables, "General")
	if _, err := dr.DeviceName(ctx, tg); !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestTimeConfig(t *testing.T) {
	d, tg := newCfgDevice(t)
	dr := dahua.Driver{}
	got, err := dr.TimeConfig(ctx, tg)
	if err != nil {
		t.Fatal(err)
	}
	want := drivers.TimeConfig{NTPEnabled: true, NTPServer: "pool.ntp.org", NTPPort: 123, NTPIntervalMin: 60,
		OffsetSec: 7 * 3600, HasOffset: true, HasDST: true}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}

	got.NTPServer, got.OffsetSec, got.DST = "192.0.2.123", 5*3600+45*60, true
	if err := dr.SetTimeConfig(ctx, tg, got); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t,
		"/cgi-bin/configManager.cgi?action=setConfig&NTP.Enable=true&NTP.Address=192.0.2.123&NTP.Port=123&NTP.UpdatePeriod=60&NTP.TimeZone=9",
		"/cgi-bin/configManager.cgi?action=setConfig&Locales.DSTEnable=true")

	// Offset with no zone in the table: refused, nothing written.
	got.OffsetSec = 7*3600 + 15*60
	if err := dr.SetTimeConfig(ctx, tg, got); err == nil {
		t.Fatal("odd offset accepted")
	}
	d.wantWrites(t)

	// A device without Locales and with an unknown zone index.
	delete(d.tables, "Locales")
	d.tables["NTP"] = "table.NTP.Enable=false\r\ntable.NTP.TimeZone=99\r\n"
	got, err = dr.TimeConfig(ctx, tg)
	if err != nil || got.HasDST || got.HasOffset || got.NTPEnabled {
		t.Fatalf("%+v %v", got, err)
	}
	if err := dr.SetTimeConfig(ctx, tg, got); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig&NTP.Enable=false")

	delete(d.tables, "NTP")
	if _, err := dr.TimeConfig(ctx, tg); !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestZoneTable(t *testing.T) {
	cases := []struct {
		idx    string
		offset int
	}{
		{"0", 0}, {"4", 3*3600 + 1800}, {"8", 5*3600 + 1800}, {"12", 7 * 3600}, {"13", 8 * 3600},
		{"19", 13 * 3600}, {"20", -3600}, {"23", -(3*3600 + 1800)}, {"25", -5 * 3600}, {"32", -12 * 3600},
	}
	for _, c := range cases {
		d, tg := newCfgDevice(t)
		d.tables["NTP"] = "table.NTP.Enable=true\r\ntable.NTP.TimeZone=" + c.idx + "\r\n"
		got, err := dahua.Driver{}.TimeConfig(ctx, tg)
		if err != nil || !got.HasOffset || got.OffsetSec != c.offset {
			t.Fatalf("index %s: %+v %v", c.idx, got, err)
		}
		if err := (dahua.Driver{}).SetTimeConfig(ctx, tg, got); err != nil {
			t.Fatal(err)
		}
		if w := d.writes[0]; !strings.HasSuffix(w, "&NTP.TimeZone="+c.idx) {
			t.Fatalf("offset %d wrote %s", c.offset, w)
		}
	}
}

func TestEncoding(t *testing.T) {
	d, tg := newCfgDevice(t)
	dr := dahua.Driver{}
	got, err := dr.Encoding(ctx, tg, 1)
	if err != nil {
		t.Fatal(err)
	}
	wantMain := drivers.StreamConfig{Codec: "h265", Width: 2560, Height: 1440, FPS: 25, BitrateKbps: 4096, BitrateMode: "vbr", GOP: 50}
	wantSub := drivers.StreamConfig{Codec: "h264", Width: 704, Height: 576, FPS: 15, BitrateKbps: 512, BitrateMode: "cbr", GOP: 30}
	if got.Main != wantMain || got.Sub != wantSub {
		t.Fatalf("got %+v / %+v", got.Main, got.Sub)
	}
	wantMO := &drivers.StreamOptions{Codecs: []string{"h264", "h265", "mjpeg"},
		Resolutions: []drivers.Size{{W: 2560, H: 1440}, {W: 1920, H: 1080}}, MaxFPS: 25, MinKbps: 1024, MaxKbps: 8192}
	wantSO := &drivers.StreamOptions{Codecs: []string{"h264", "mjpeg"},
		Resolutions: []drivers.Size{{W: 704, H: 576}, {W: 352, H: 288}}, MaxFPS: 15, MinKbps: 32, MaxKbps: 1024}
	if !reflect.DeepEqual(got.MainOptions, wantMO) || !reflect.DeepEqual(got.SubOptions, wantSO) {
		t.Fatalf("options %+v / %+v", got.MainOptions, got.SubOptions)
	}

	// Sub stays H.264: its "H.264H" is not overwritten.
	got.Main.Codec, got.Main.Width, got.Main.Height, got.Main.BitrateMode = "h264", 1920, 1080, "cbr"
	got.Sub.FPS = 10
	if err := dr.SetEncoding(ctx, tg, 1, got); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig"+
		"&Encode[0].MainFormat[0].Video.Compression=H.264&Encode[0].MainFormat[0].Video.Width=1920"+
		"&Encode[0].MainFormat[0].Video.Height=1080&Encode[0].MainFormat[0].Video.FPS=25"+
		"&Encode[0].MainFormat[0].Video.BitRate=4096&Encode[0].MainFormat[0].Video.BitRateControl=CBR"+
		"&Encode[0].MainFormat[0].Video.GOP=50"+
		"&Encode[0].ExtraFormat[0].Video.Width=704&Encode[0].ExtraFormat[0].Video.Height=576"+
		"&Encode[0].ExtraFormat[0].Video.FPS=10&Encode[0].ExtraFormat[0].Video.BitRate=512"+
		"&Encode[0].ExtraFormat[0].Video.BitRateControl=CBR&Encode[0].ExtraFormat[0].Video.GOP=30")

	// Channel 2 has only a main codec and no caps: no options, no sub write.
	d.caps = ""
	got, err = dr.Encoding(ctx, tg, 2)
	if err != nil || got.MainOptions != nil || got.Main.Codec != "h264" {
		t.Fatalf("%+v %v", got, err)
	}
	if err := dr.SetEncoding(ctx, tg, 2, drivers.EncodeConfig{Main: drivers.StreamConfig{FPS: 12}, Sub: drivers.StreamConfig{FPS: 5}}); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/configManager.cgi?action=setConfig&Encode[1].MainFormat[0].Video.FPS=12")

	if err := dr.SetEncoding(ctx, tg, 1, drivers.EncodeConfig{Main: drivers.StreamConfig{Codec: "vp9"}}); err == nil {
		t.Fatal("unknown codec accepted")
	}
	if _, err := dr.Encoding(ctx, tg, 3); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatal(err)
	}
	delete(d.tables, "Encode")
	if _, err := dr.Encoding(ctx, tg, 1); !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatal(err)
	}
	d.wantWrites(t)
}

func TestChangePasswordAndReboot(t *testing.T) {
	d, tg := newCfgDevice(t)
	dr := dahua.Driver{}
	if err := dr.ChangePassword(ctx, tg, "New Pass&1"); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/userManager.cgi?action=modifyPassword&name=admin&pwd=New%20Pass%261&pwdOld=Test%23Pass%3A1")

	d.reply = "Error\r\nBad Request!\r\n"
	err := dr.ChangePassword(ctx, tg, "weak")
	if err == nil || strings.Contains(err.Error(), "weak") || strings.Contains(err.Error(), pass) {
		t.Fatalf("refused password: %v", err)
	}
	d.writes = nil

	d.reply = ""
	if err := dr.Reboot(ctx, tg); err != nil {
		t.Fatal(err)
	}
	d.wantWrites(t, "/cgi-bin/magicBox.cgi?action=reboot")

	tg.Creds.Password = "wrong"
	if err := dr.Reboot(ctx, tg); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("wrong password: %v", err)
	}
}
