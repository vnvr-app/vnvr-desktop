package hikvision_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
)

// Fixtures use documentation addresses (RFC 5737), the documentation MAC
// range (RFC 7042) and made-up passwords.

const ns = `version="2.0" xmlns="http://www.isapi.org/ver20/XMLSchema"`

func xr(body string) authtest.Reply {
	return authtest.Reply{ContentType: "application/xml", Body: []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + body)}
}

var (
	okReply     = xr(`<ResponseStatus ` + ns + `><statusCode>1</statusCode><statusString>OK</statusString><subStatusCode>ok</subStatusCode></ResponseStatus>`)
	rebootReply = xr(`<ResponseStatus ` + ns + `><statusCode>7</statusCode><statusString>Reboot Required</statusString><subStatusCode>rebootRequired</subStatusCode></ResponseStatus>`)
)

const ifaceXML = `<NetworkInterface ` + ns + `>
<id>1</id>
<IPAddress>
<ipVersion>dual</ipVersion>
<addressingType>static</addressingType>
<ipAddress>192.0.2.64</ipAddress>
<subnetMask>255.255.255.0</subnetMask>
<ipv6Address>::</ipv6Address>
<DefaultGateway><ipAddress>192.0.2.1</ipAddress></DefaultGateway>
<PrimaryDNS><ipAddress>192.0.2.53</ipAddress></PrimaryDNS>
<Ipv6Mode><ipV6AddressingType>ra</ipV6AddressingType></Ipv6Mode>
</IPAddress>
<Link>
<MACAddress>00:00:5e:00:53:01</MACAddress>
<autoNegotiation>true</autoNegotiation>
<MTU min="1280" max="1500">1500</MTU>
</Link>
</NetworkInterface>`

const adminXML = `<AdminAccessProtocolList ` + ns + `>
<AdminAccessProtocol><id>1</id><enabled>true</enabled><protocol>HTTP</protocol><portNo>80</portNo></AdminAccessProtocol>
<AdminAccessProtocol><id>2</id><enabled>true</enabled><protocol>HTTPS</protocol><portNo>443</portNo></AdminAccessProtocol>
<AdminAccessProtocol><id>3</id><enabled>true</enabled><protocol>DEV_MANAGE</protocol><portNo>8000</portNo></AdminAccessProtocol>
<AdminAccessProtocol><id>4</id><enabled>true</enabled><protocol>RTSP</protocol><portNo>554</portNo></AdminAccessProtocol>
<AdminAccessProtocol><id>5</id><enabled>false</enabled><protocol>WebSocket</protocol><portNo>7681</portNo></AdminAccessProtocol>
</AdminAccessProtocolList>`

const devInfoXML = `<DeviceInfo ` + ns + `>
<deviceName>Old &amp; Name</deviceName>
<deviceID>test-device-id</deviceID>
<model>DS-TEST</model>
<serialNumber>TESTSERIAL0001</serialNumber>
</DeviceInfo>`

func cfgServer(t *testing.T, files authtest.Files, reply authtest.Reply) (*putLog, drivers.Target) {
	pl := &putLog{files: files, puts: map[string]string{}, reply: reply}
	return pl, serve(t, &authtest.Handler{User: user, Pass: pass, Next: pl})
}

func text(t *testing.T, doc, name string) string {
	t.Helper()
	m := regexp.MustCompile(`<` + name + `(?:\s[^>]*)?>([^<]*)</` + name + `>`).FindStringSubmatch(doc)
	if m == nil {
		t.Fatalf("no <%s> in %q", name, doc)
	}
	return m[1]
}

func TestNetwork(t *testing.T) {
	pl, tg := cfgServer(t, authtest.Files{"/ISAPI/System/Network/interfaces/1": xr(ifaceXML)}, rebootReply)
	d := hikvision.Driver{}
	nc, err := d.Network(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := drivers.NetConfig{Address: "192.0.2.64", Mask: "255.255.255.0", Gateway: "192.0.2.1", DNS1: "192.0.2.53", MAC: "00:00:5e:00:53:01", MTU: 1500}
	if nc != want {
		t.Fatalf("got %+v", nc)
	}
	nc.Address, nc.Gateway, nc.DNS1, nc.DNS2 = "192.0.2.70", "192.0.2.254", "198.51.100.1", "198.51.100.2"
	if err := d.SetNetwork(context.Background(), tg, nc); err != nil {
		t.Fatal(err) // statusCode 7 is success
	}
	body := pl.puts["/ISAPI/System/Network/interfaces/1"]
	for _, s := range []string{
		"<addressingType>static</addressingType>",
		"<ipAddress>192.0.2.70</ipAddress>",
		"<DefaultGateway><ipAddress>192.0.2.254</ipAddress></DefaultGateway>",
		"<PrimaryDNS><ipAddress>198.51.100.1</ipAddress></PrimaryDNS>",
		"<SecondaryDNS><ipAddress>198.51.100.2</ipAddress></SecondaryDNS></IPAddress>", // created
		"<Ipv6Mode><ipV6AddressingType>ra</ipV6AddressingType></Ipv6Mode>",             // kept
		`<MTU min="1280" max="1500">1500</MTU>`,
	} {
		if !strings.Contains(body, s) {
			t.Errorf("PUT lacks %s:\n%s", s, body)
		}
	}

	if err := d.SetNetwork(context.Background(), tg, drivers.NetConfig{DHCP: true}); err != nil {
		t.Fatal(err)
	}
	body = pl.puts["/ISAPI/System/Network/interfaces/1"]
	if text(t, body, "addressingType") != "dynamic" || !strings.Contains(body, "<ipAddress>192.0.2.64</ipAddress>") {
		t.Errorf("dhcp PUT %s", body)
	}
	if err := d.SetNetwork(context.Background(), tg, drivers.NetConfig{Address: "nope", Mask: "255.255.255.0"}); err == nil {
		t.Error("accepted a bad address")
	}
}

func TestPorts(t *testing.T) {
	pl, tg := cfgServer(t, authtest.Files{"/ISAPI/Security/adminAccesses": xr(adminXML)}, okReply)
	d := hikvision.Driver{}
	pc, err := d.Ports(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if pc != (drivers.PortConfig{HTTP: 80, HTTPS: 443, RTSP: 554, SDK: 8000}) {
		t.Fatalf("got %+v", pc)
	}
	if err := d.SetPorts(context.Background(), tg, pc); err != nil || len(pl.puts) != 0 {
		t.Fatalf("unchanged ports sent a PUT: %v %v", err, pl.puts)
	}
	if err := d.SetPorts(context.Background(), tg, drivers.PortConfig{HTTP: 8080, RTSP: 10554, SDK: 8000}); err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(
		"<protocol>HTTP</protocol><portNo>80<", "<protocol>HTTP</protocol><portNo>8080<",
		"<protocol>RTSP</protocol><portNo>554<", "<protocol>RTSP</protocol><portNo>10554<",
	).Replace(string(xr(adminXML).Body))
	if got := pl.puts["/ISAPI/Security/adminAccesses"]; got != want {
		t.Errorf("PUT\n%s\nwant\n%s", got, want)
	}
}

func TestDeviceName(t *testing.T) {
	pl, tg := cfgServer(t, authtest.Files{"/ISAPI/System/deviceInfo": xr(devInfoXML)}, okReply)
	d := hikvision.Driver{}
	n, err := d.DeviceName(context.Background(), tg)
	if err != nil || n != "Old & Name" {
		t.Fatalf("%q %v", n, err)
	}
	if err := d.SetDeviceName(context.Background(), tg, "Kho <2>"); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(string(xr(devInfoXML).Body), "Old &amp; Name", "Kho &lt;2&gt;", 1)
	if got := pl.puts["/ISAPI/System/deviceInfo"]; got != want {
		t.Errorf("PUT %s", got)
	}
}

func TestChannelTitleNVR(t *testing.T) {
	files := authtest.Files{
		"/ISAPI/ContentMgmt/InputProxy/channels/3": xr(`<InputProxyChannel ` + ns + `><id>3</id><name>Cong</name>` +
			`<sourceInputPortDescriptor><proxyProtocol>HIKVISION</proxyProtocol><ipAddress>192.0.2.13</ipAddress><userName>admin</userName></sourceInputPortDescriptor></InputProxyChannel>`),
	}
	pl, tg := cfgServer(t, files, okReply)
	d := hikvision.Driver{}
	if n, err := d.ChannelTitle(context.Background(), tg, 3); err != nil || n != "Cong" {
		t.Fatalf("%q %v", n, err)
	}
	if err := d.SetChannelTitle(context.Background(), tg, 3, "Cổng chính"); err != nil {
		t.Fatal(err)
	}
	got := pl.puts["/ISAPI/ContentMgmt/InputProxy/channels/3"]
	if !strings.Contains(got, "<name>Cổng chính</name><sourceInputPortDescriptor><proxyProtocol>HIKVISION") || len(pl.puts) != 1 {
		t.Errorf("puts %v", pl.puts)
	}
	if _, err := d.ChannelTitle(context.Background(), tg, 9); !errors.Is(err, drivers.ErrUnsupported) {
		t.Errorf("missing channel: %v", err)
	}
	if _, err := d.ChannelTitle(context.Background(), tg, 0); !errors.Is(err, drivers.ErrNoChannel) {
		t.Errorf("channel 0: %v", err)
	}
}

func TestChannelTitleCamera(t *testing.T) {
	files := authtest.Files{
		"/ISAPI/ContentMgmt/InputProxy/channels/1": withStatus(fx(t, "notsupport.xml"), 403),
		"/ISAPI/System/Video/inputs/channels/1": xr(`<VideoInputChannel ` + ns + `><id>1</id><inputPort>1</inputPort>` +
			`<videoInputEnabled>true</videoInputEnabled><name>Camera 01</name></VideoInputChannel>`),
	}
	pl, tg := cfgServer(t, files, okReply)
	d := hikvision.Driver{}
	if n, err := d.ChannelTitle(context.Background(), tg, 1); err != nil || n != "Camera 01" {
		t.Fatalf("%q %v", n, err)
	}
	if err := d.SetChannelTitle(context.Background(), tg, 1, "San"); err != nil {
		t.Fatal(err)
	}
	got := pl.puts["/ISAPI/System/Video/inputs/channels/1"]
	if !strings.Contains(got, "<videoInputEnabled>true</videoInputEnabled><name>San</name>") || len(pl.puts) != 1 {
		t.Errorf("puts %v", pl.puts)
	}
}

func timeFiles(zone, mode string) authtest.Files {
	return authtest.Files{
		"/ISAPI/System/time": xr(`<Time ` + ns + `><timeMode>` + mode + `</timeMode><localTime>2026-12-17T10:05:06+07:00</localTime><timeZone>` + zone + `</timeZone></Time>`),
		"/ISAPI/System/time/ntpServers/1": xr(`<NTPServer ` + ns + `><id>1</id><addressingFormatType>hostname</addressingFormatType>` +
			`<hostName>pool.ntp.example</hostName><portNo>123</portNo><synchronizeInterval>1440</synchronizeInterval></NTPServer>`),
	}
}

func TestTimeConfigZones(t *testing.T) {
	for _, c := range []struct {
		zone string
		off  int
		dst  bool
	}{
		{"CST-7:00:00", 7 * 3600, false},
		{"CST-5:30:00", 5*3600 + 30*60, false},
		{"CST+5:00:00", -5 * 3600, false},
		{"CST+3:30:00", -(3*3600 + 30*60), false},
		{"CST-9:30:00", 9*3600 + 30*60, false},
		{"CST+0:00:00", 0, false},
		{"CST+5:00:00DST01:00:00,M3.2.0/02:00:00,M11.1.0/02:00:00", -5 * 3600, true},
	} {
		_, tg := cfgServer(t, timeFiles(c.zone, "NTP"), okReply)
		tc, err := hikvision.Driver{}.TimeConfig(context.Background(), tg)
		if err != nil {
			t.Fatal(err)
		}
		if !tc.HasOffset || tc.OffsetSec != c.off || tc.DST != c.dst || tc.HasDST != c.dst {
			t.Errorf("%s: %+v", c.zone, tc)
		}
		if !tc.NTPEnabled || tc.NTPServer != "pool.ntp.example" || tc.NTPPort != 123 || tc.NTPIntervalMin != 1440 {
			t.Errorf("%s ntp: %+v", c.zone, tc)
		}
	}
}

func TestSetTimeConfig(t *testing.T) {
	d := hikvision.Driver{}
	for _, c := range []struct {
		off      int
		zone     string
		local    string
		startDST string
		dst      bool
	}{
		{7 * 3600, "CST-7:00:00", "+07:00", "", false},
		{-(3*3600 + 30*60), "CST+3:30:00", "-03:30", "", false},
		{5*3600 + 45*60, "CST-5:45:00", "+05:45", "", false},
		{-5 * 3600, "CST+5:00:00DST01:00:00,M3.2.0/02:00:00,M11.1.0/02:00:00", "-05:00", "CST+5:00:00DST01:00:00,M3.2.0/02:00:00,M11.1.0/02:00:00", true},
		{-5 * 3600, "CST+5:00:00", "-05:00", "CST+5:00:00DST01:00:00,M3.2.0/02:00:00,M11.1.0/02:00:00", false},
	} {
		start := "CST-7:00:00"
		if c.startDST != "" {
			start = c.startDST
		}
		pl, tg := cfgServer(t, timeFiles(start, "manual"), okReply)
		err := d.SetTimeConfig(context.Background(), tg, drivers.TimeConfig{
			NTPEnabled: true, NTPServer: "192.0.2.123", NTPPort: 123, NTPIntervalMin: 60,
			OffsetSec: c.off, HasOffset: true, DST: c.dst, HasDST: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		body := pl.puts["/ISAPI/System/time"]
		if text(t, body, "timeZone") != c.zone || text(t, body, "timeMode") != "NTP" {
			t.Errorf("%d: PUT %s", c.off, body)
		}
		lt, err := time.Parse(time.RFC3339, text(t, body, "localTime"))
		if err != nil || !strings.HasSuffix(text(t, body, "localTime"), c.local) {
			t.Errorf("%d: localTime %s", c.off, body)
		} else if was := time.Date(2026, 12, 17, 3, 5, 6, 0, time.UTC); lt.Sub(was) < 0 || lt.Sub(was) > 5*time.Second {
			t.Errorf("%d: clock moved: %v", c.off, lt)
		}
		ntp := pl.puts["/ISAPI/System/time/ntpServers/1"]
		if text(t, ntp, "addressingFormatType") != "ipaddress" || text(t, ntp, "ipAddress") != "192.0.2.123" ||
			text(t, ntp, "synchronizeInterval") != "60" || text(t, ntp, "hostName") != "pool.ntp.example" {
			t.Errorf("ntp PUT %s", ntp)
		}
	}

	// Turning NTP off makes it manual and leaves the NTP server alone.
	pl, tg := cfgServer(t, timeFiles("CST-7:00:00", "NTP"), okReply)
	if err := d.SetTimeConfig(context.Background(), tg, drivers.TimeConfig{OffsetSec: 7 * 3600, HasOffset: true}); err != nil {
		t.Fatal(err)
	}
	if text(t, pl.puts["/ISAPI/System/time"], "timeMode") != "manual" || pl.puts["/ISAPI/System/time/ntpServers/1"] != "" {
		t.Errorf("puts %v", pl.puts)
	}
	// A host name switches the addressing format.
	pl, tg = cfgServer(t, timeFiles("CST-7:00:00", "NTP"), okReply)
	if err := d.SetTimeConfig(context.Background(), tg, drivers.TimeConfig{NTPEnabled: true, NTPServer: "time.example"}); err != nil {
		t.Fatal(err)
	}
	ntp := pl.puts["/ISAPI/System/time/ntpServers/1"]
	if text(t, ntp, "addressingFormatType") != "hostname" || text(t, ntp, "hostName") != "time.example" || text(t, ntp, "synchronizeInterval") != "1440" {
		t.Errorf("ntp PUT %s", ntp)
	}
	if text(t, pl.puts["/ISAPI/System/time"], "timeZone") != "CST-7:00:00" {
		t.Errorf("zone changed without HasOffset: %s", pl.puts["/ISAPI/System/time"])
	}
}

func streamXML(id, codec, w, h, ctl, fps string) string {
	return `<StreamingChannel ` + ns + `><id>` + id + `</id><channelName>Camera 01</channelName><enabled>true</enabled>` +
		`<Transport><ControlProtocolList><ControlProtocol><streamingTransport>RTSP</streamingTransport></ControlProtocol></ControlProtocolList></Transport>` +
		`<Video><enabled>true</enabled><videoInputChannelID>1</videoInputChannelID><videoCodecType>` + codec + `</videoCodecType>` +
		`<videoScanType>progressive</videoScanType><videoResolutionWidth>` + w + `</videoResolutionWidth><videoResolutionHeight>` + h + `</videoResolutionHeight>` +
		`<videoQualityControlType>` + ctl + `</videoQualityControlType><constantBitRate>2048</constantBitRate><fixedQuality>60</fixedQuality>` +
		`<vbrUpperCap>4096</vbrUpperCap><vbrLowerCap>32</vbrLowerCap><maxFrameRate>` + fps + `</maxFrameRate><keyFrameInterval>2000</keyFrameInterval>` +
		`<GovLength>50</GovLength><H265Profile>Main</H265Profile></Video><Audio><enabled>false</enabled></Audio></StreamingChannel>`
}

const capsXML = `<StreamingChannel ` + ns + `><id>101</id><Video>` +
	`<videoCodecType opt="H.264,H.265,H.264+">H.265</videoCodecType>` +
	`<videoResolutionWidth opt="2560,1920,1280">1920</videoResolutionWidth>` +
	`<videoResolutionHeight opt="1440,1080,720">1080</videoResolutionHeight>` +
	`<constantBitRate min="32" max="16384">2048</constantBitRate><vbrUpperCap min="32" max="16384">4096</vbrUpperCap>` +
	`<maxFrameRate opt="2500,2000,1500,1000,600,100,50">2500</maxFrameRate><GovLength min="1" max="400">50</GovLength></Video></StreamingChannel>`

func TestEncoding(t *testing.T) {
	files := authtest.Files{
		"/ISAPI/Streaming/channels/101":              xr(streamXML("101", "H.265", "1920", "1080", "VBR", "2500")),
		"/ISAPI/Streaming/channels/101/capabilities": xr(capsXML),
		"/ISAPI/Streaming/channels/102":              xr(streamXML("102", "H.264", "640", "480", "CBR", "1500")),
	}
	pl, tg := cfgServer(t, files, okReply)
	d := hikvision.Driver{}
	ec, err := d.Encoding(context.Background(), tg, 1)
	if err != nil {
		t.Fatal(err)
	}
	if ec.Main != (drivers.StreamConfig{Codec: "h265", Width: 1920, Height: 1080, FPS: 25, BitrateKbps: 4096, BitrateMode: "vbr", GOP: 50}) {
		t.Errorf("main %+v", ec.Main)
	}
	if ec.Sub != (drivers.StreamConfig{Codec: "h264", Width: 640, Height: 480, FPS: 15, BitrateKbps: 2048, BitrateMode: "cbr", GOP: 50}) {
		t.Errorf("sub %+v", ec.Sub)
	}
	o := ec.MainOptions
	if o == nil || strings.Join(o.Codecs, ",") != "h264,h265" || len(o.Resolutions) != 3 || o.Resolutions[0] != (drivers.Size{W: 2560, H: 1440}) ||
		o.MaxFPS != 25 || o.MinKbps != 32 || o.MaxKbps != 16384 || o.MaxGOP != 400 {
		t.Errorf("options %+v", o)
	}
	if ec.SubOptions != nil {
		t.Errorf("sub options %+v", ec.SubOptions)
	}

	ec.Main = drivers.StreamConfig{Codec: "h264", Width: 1280, Height: 720, FPS: 20, BitrateKbps: 3072, BitrateMode: "cbr", GOP: 40}
	ec.Sub.BitrateMode, ec.Sub.BitrateKbps = "vbr", 512
	if err := d.SetEncoding(context.Background(), tg, 1, ec); err != nil {
		t.Fatal(err)
	}
	m := pl.puts["/ISAPI/Streaming/channels/101"]
	for name, want := range map[string]string{"videoCodecType": "H.264", "videoResolutionWidth": "1280", "videoResolutionHeight": "720",
		"maxFrameRate": "2000", "videoQualityControlType": "CBR", "constantBitRate": "3072", "vbrUpperCap": "4096", "GovLength": "40",
		"H265Profile": "Main", "streamingTransport": "RTSP"} {
		if got := text(t, m, name); got != want {
			t.Errorf("main %s = %q, want %q", name, got, want)
		}
	}
	s := pl.puts["/ISAPI/Streaming/channels/102"]
	if text(t, s, "videoQualityControlType") != "VBR" || text(t, s, "vbrUpperCap") != "512" || text(t, s, "constantBitRate") != "2048" || text(t, s, "maxFrameRate") != "1500" {
		t.Errorf("sub PUT %s", s)
	}
	if err := d.SetEncoding(context.Background(), tg, 1, drivers.EncodeConfig{Main: drivers.StreamConfig{Codec: "vp9"}}); err == nil {
		t.Error("accepted an unknown codec")
	}
}

func TestEncodingNoSubStream(t *testing.T) {
	_, tg := cfgServer(t, authtest.Files{"/ISAPI/Streaming/channels/201": xr(streamXML("201", "H.264", "1920", "1080", "CBR", "2500"))}, okReply)
	ec, err := hikvision.Driver{}.Encoding(context.Background(), tg, 2)
	if err != nil || ec.Main.Codec != "h264" || ec.Sub != (drivers.StreamConfig{}) || ec.MainOptions != nil {
		t.Fatalf("%+v %v", ec, err)
	}
}

func TestChangePassword(t *testing.T) {
	users := xr(`<UserList ` + ns + `>` +
		`<User><id>1</id><userName>root</userName><userLevel>Administrator</userLevel></User>` +
		`<User><id>3</id><userName>` + user + `</userName><userLevel>Operator</userLevel><bondIpAddressList/></User></UserList>`)
	pl, tg := cfgServer(t, authtest.Files{"/ISAPI/Security/users": users}, okReply)
	if err := (hikvision.Driver{}).ChangePassword(context.Background(), tg, "New<Pass>&1"); err != nil {
		t.Fatal(err)
	}
	got := pl.puts["/ISAPI/Security/users/3"]
	want := `<User ` + ns + `><id>3</id><userName>admin</userName><userLevel>Operator</userLevel><bondIpAddressList/>` +
		`<password>New&lt;Pass&gt;&amp;1</password><loginPassword>Test#Pass:1</loginPassword></User>`
	if got != want || len(pl.puts) != 1 {
		t.Errorf("PUT\n%s\nwant\n%s", got, want)
	}

	tg.Creds.Username = "nobody"
	if err := (hikvision.Driver{}).ChangePassword(context.Background(), tg, "x"); err == nil {
		t.Error("unknown user accepted")
	}
}

func TestPutRefusedAndUnsupported(t *testing.T) {
	bad := xr(`<ResponseStatus ` + ns + `><statusCode>6</statusCode><statusString>Invalid Content</statusString><subStatusCode>badParameters</subStatusCode></ResponseStatus>`)
	bad.Status = 400
	_, tg := cfgServer(t, authtest.Files{"/ISAPI/System/deviceInfo": xr(devInfoXML)}, bad)
	err := hikvision.Driver{}.SetDeviceName(context.Background(), tg, "x")
	if err == nil || !strings.Contains(err.Error(), "badParameters") {
		t.Errorf("err %v", err)
	}
	_, tg = cfgServer(t, authtest.Files{}, okReply)
	if _, err := (hikvision.Driver{}).Ports(context.Background(), tg); !errors.Is(err, drivers.ErrUnsupported) {
		t.Errorf("404: %v", err)
	}
}

func TestReboot(t *testing.T) {
	pl, tg := cfgServer(t, authtest.Files{}, okReply)
	if err := (hikvision.Driver{}).Reboot(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	if _, ok := pl.puts["/ISAPI/System/reboot"]; !ok {
		t.Errorf("puts %v", pl.puts)
	}
}
