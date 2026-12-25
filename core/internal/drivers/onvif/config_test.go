package onvif_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/onvif"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// soapFake answers by the first element of the SOAP body. resp holds the
// inner XML of the response body; a missing action gets ActionNotSupported.
type soapFake struct {
	t    *testing.T
	resp map[string]string
	mu   sync.Mutex
	got  map[string][]string // action -> request bodies
	seq  []string
}

var actionRE = regexp.MustCompile(`<s:Body><([A-Za-z]+)`)

func (f *soapFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	m := actionRE.FindStringSubmatch(string(b))
	action := ""
	if m != nil {
		action = m[1]
	}
	f.mu.Lock()
	if f.got == nil {
		f.got = map[string][]string{}
	}
	f.got[action] = append(f.got[action], string(b))
	f.seq = append(f.seq, action)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/soap+xml; charset=utf-8")
	inner, ok := f.resp[action]
	if !ok {
		w.WriteHeader(400)
		io.WriteString(w, fx(f.t, "fault_action_not_supported.xml"))
		return
	}
	io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><SOAP-ENV:Envelope xmlns:SOAP-ENV="http://www.w3.org/2003/05/soap-envelope"`+
		` xmlns:tt="http://www.onvif.org/ver10/schema" xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl">`+
		`<SOAP-ENV:Body>`+inner+`</SOAP-ENV:Body></SOAP-ENV:Envelope>`)
}

func (f *soapFake) req(t *testing.T, action string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.got[action]) == 0 {
		t.Fatalf("no %s request (got %v)", action, f.seq)
	}
	return f.got[action][len(f.got[action])-1]
}

func (f *soapFake) count(action string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got[action])
}

func newFake(t *testing.T, resp map[string]string) (*soapFake, drivers.Target) {
	t.Helper()
	f := &soapFake{t: t, resp: resp}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	return f, drivers.Target{Host: host, Port: p, Creds: model.Credentials{Username: user, Password: pass}}
}

func contains(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("request lacks %q:\n%s", w, body)
		}
	}
}

func lacks(t *testing.T, body string, bad ...string) {
	t.Helper()
	for _, w := range bad {
		if strings.Contains(body, w) {
			t.Errorf("request has %q:\n%s", w, body)
		}
	}
}

const (
	ifacesStatic = `<tds:GetNetworkInterfacesResponse><tds:NetworkInterfaces token="eth0"><tt:Enabled>true</tt:Enabled>` +
		`<tt:Info><tt:Name>eth0</tt:Name><tt:HwAddress>02:00:00:00:00:01</tt:HwAddress><tt:MTU>1500</tt:MTU></tt:Info>` +
		`<tt:IPv4><tt:Enabled>true</tt:Enabled><tt:Config><tt:Manual><tt:Address>192.168.1.64</tt:Address><tt:PrefixLength>24</tt:PrefixLength></tt:Manual>` +
		`<tt:DHCP>false</tt:DHCP></tt:Config></tt:IPv4></tds:NetworkInterfaces></tds:GetNetworkInterfacesResponse>`
	ifacesDHCP = `<tds:GetNetworkInterfacesResponse><tds:NetworkInterfaces token="eth0"><tt:Enabled>true</tt:Enabled>` +
		`<tt:IPv4><tt:Enabled>true</tt:Enabled><tt:Config><tt:FromDHCP><tt:Address>10.0.5.20</tt:Address><tt:PrefixLength>20</tt:PrefixLength></tt:FromDHCP>` +
		`<tt:DHCP>true</tt:DHCP></tt:Config></tt:IPv4></tds:NetworkInterfaces></tds:GetNetworkInterfacesResponse>`
	gateway  = `<tds:GetNetworkDefaultGatewayResponse><tds:NetworkGateway><tt:IPv4Address>192.168.1.1</tt:IPv4Address></tds:NetworkGateway></tds:GetNetworkDefaultGatewayResponse>`
	dnsMan   = `<tds:GetDNSResponse><tds:DNSInformation><tt:FromDHCP>false</tt:FromDHCP><tt:SearchDomain>lan</tt:SearchDomain><tt:DNSManual><tt:Type>IPv4</tt:Type><tt:IPv4Address>192.168.1.1</tt:IPv4Address></tt:DNSManual><tt:DNSManual><tt:Type>IPv4</tt:Type><tt:IPv4Address>192.168.1.2</tt:IPv4Address></tt:DNSManual></tds:DNSInformation></tds:GetDNSResponse>`
	dnsDHCP  = `<tds:GetDNSResponse><tds:DNSInformation><tt:FromDHCP>true</tt:FromDHCP><tt:DNSFromDHCP><tt:Type>IPv4</tt:Type><tt:IPv4Address>10.0.0.53</tt:IPv4Address></tt:DNSFromDHCP></tds:DNSInformation></tds:GetDNSResponse>`
	empty    = `<x/>`
	setIfOK  = `<tds:SetNetworkInterfacesResponse><tds:RebootNeeded>false</tds:RebootNeeded></tds:SetNetworkInterfacesResponse>`
	setIfRB  = `<tds:SetNetworkInterfacesResponse><tds:RebootNeeded>true</tds:RebootNeeded></tds:SetNetworkInterfacesResponse>`
	rebootOK = `<tds:SystemRebootResponse><tds:Message>Rebooting</tds:Message></tds:SystemRebootResponse>`
)

func TestNetworkStatic(t *testing.T) {
	f, tg := newFake(t, map[string]string{
		"GetNetworkInterfaces": ifacesStatic, "GetNetworkDefaultGateway": gateway, "GetDNS": dnsMan,
		"SetDNS": empty, "SetNetworkDefaultGateway": empty, "SetNetworkInterfaces": setIfOK, "SystemReboot": rebootOK,
	})
	d := onvif.Driver{}
	c, err := d.Network(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := drivers.NetConfig{Address: "192.168.1.64", Mask: "255.255.255.0", Gateway: "192.168.1.1",
		DNS1: "192.168.1.1", DNS2: "192.168.1.2", MAC: "02:00:00:00:00:01", MTU: 1500}
	if c != want {
		t.Fatalf("got %+v\nwant %+v", c, want)
	}

	c.Address, c.Mask, c.Gateway, c.DNS1, c.DNS2 = "192.168.2.70", "255.255.254.0", "192.168.2.1", "192.168.2.1", ""
	if err := d.SetNetwork(context.Background(), tg, c); err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SetNetworkInterfaces"), `<InterfaceToken>eth0</InterfaceToken>`,
		`<tt:Manual><tt:Address>192.168.2.70</tt:Address><tt:PrefixLength>23</tt:PrefixLength></tt:Manual>`, `<tt:DHCP>false</tt:DHCP>`)
	contains(t, f.req(t, "SetNetworkDefaultGateway"), `<IPv4Address>192.168.2.1</IPv4Address>`)
	dns := f.req(t, "SetDNS")
	contains(t, dns, `<FromDHCP>false</FromDHCP>`, `<SearchDomain>lan</SearchDomain>`,
		`<DNSManual><tt:Type>IPv4</tt:Type><tt:IPv4Address>192.168.2.1</tt:IPv4Address></DNSManual>`)
	lacks(t, dns, "192.168.1.2")
	if f.count("SystemReboot") != 0 {
		t.Fatal("rebooted without RebootNeeded")
	}
	// The address is written last.
	if f.seq[len(f.seq)-1] != "SetNetworkInterfaces" {
		t.Fatalf("order %v", f.seq)
	}

	c.Mask = "255.0.255.0"
	if err := d.SetNetwork(context.Background(), tg, c); err == nil {
		t.Fatal("bad mask accepted")
	}
}

func TestNetworkDHCPAndRebootNeeded(t *testing.T) {
	f, tg := newFake(t, map[string]string{
		"GetNetworkInterfaces": ifacesDHCP, "GetDNS": dnsDHCP,
		"SetDNS": empty, "SetNetworkInterfaces": setIfRB, "SystemReboot": rebootOK,
	})
	d := onvif.Driver{}
	c, err := d.Network(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	want := drivers.NetConfig{DHCP: true, Address: "10.0.5.20", Mask: "255.255.240.0", DNS1: "10.0.0.53"}
	if c != want {
		t.Fatalf("got %+v\nwant %+v", c, want)
	}
	if err := d.SetNetwork(context.Background(), tg, c); err != nil {
		t.Fatal(err)
	}
	si := f.req(t, "SetNetworkInterfaces")
	contains(t, si, `<tt:DHCP>true</tt:DHCP>`)
	lacks(t, si, `<tt:Manual>`)
	contains(t, f.req(t, "SetDNS"), `<FromDHCP>true</FromDHCP>`)
	lacks(t, f.req(t, "SetDNS"), `DNSManual`)
	if f.count("SetNetworkDefaultGateway") != 0 {
		t.Fatal("gateway written with DHCP")
	}
	if f.count("SystemReboot") != 1 || f.seq[len(f.seq)-1] != "SystemReboot" {
		t.Fatalf("RebootNeeded did not reboot: %v", f.seq)
	}

	// DHCP with a manual DNS server.
	c.DNS1 = "192.168.9.9"
	if err := d.SetNetwork(context.Background(), tg, c); err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SetDNS"), `<FromDHCP>false</FromDHCP>`, `<tt:IPv4Address>192.168.9.9</tt:IPv4Address>`)
}

func TestPorts(t *testing.T) {
	f, tg := newFake(t, map[string]string{
		"GetNetworkProtocols": `<tds:GetNetworkProtocolsResponse>` +
			`<tds:NetworkProtocols><tt:Name>HTTP</tt:Name><tt:Enabled>true</tt:Enabled><tt:Port>80</tt:Port></tds:NetworkProtocols>` +
			`<tds:NetworkProtocols><tt:Name>HTTPS</tt:Name><tt:Enabled>false</tt:Enabled><tt:Port>443</tt:Port></tds:NetworkProtocols>` +
			`<tds:NetworkProtocols><tt:Name>RTSP</tt:Name><tt:Enabled>true</tt:Enabled><tt:Port>554</tt:Port><tt:Port>8554</tt:Port></tds:NetworkProtocols>` +
			`</tds:GetNetworkProtocolsResponse>`,
		"SetNetworkProtocols": empty,
	})
	d := onvif.Driver{}
	p, err := d.Ports(context.Background(), tg)
	if err != nil {
		t.Fatal(err)
	}
	if p != (drivers.PortConfig{HTTP: 80, HTTPS: 443, RTSP: 554}) {
		t.Fatalf("%+v", p)
	}
	if err := d.SetPorts(context.Background(), tg, drivers.PortConfig{HTTP: 8080, RTSP: 10554}); err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SetNetworkProtocols"),
		`<NetworkProtocols><tt:Name>HTTP</tt:Name><tt:Enabled>true</tt:Enabled><tt:Port>8080</tt:Port></NetworkProtocols>`,
		`<NetworkProtocols><tt:Name>HTTPS</tt:Name><tt:Enabled>false</tt:Enabled><tt:Port>443</tt:Port></NetworkProtocols>`,
		`<tt:Name>RTSP</tt:Name><tt:Enabled>true</tt:Enabled><tt:Port>10554</tt:Port><tt:Port>8554</tt:Port>`)
}

func sysTime(typ, dst, tz string) string {
	return `<tds:GetSystemDateAndTimeResponse><tds:SystemDateAndTime><tt:DateTimeType>` + typ + `</tt:DateTimeType>` +
		`<tt:DaylightSavings>` + dst + `</tt:DaylightSavings><tt:TimeZone><tt:TZ>` + strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(tz) + `</tt:TZ></tt:TimeZone>` +
		`<tt:UTCDateTime><tt:Date><tt:Year>2026</tt:Year><tt:Month>3</tt:Month><tt:Day>1</tt:Day></tt:Date>` +
		`<tt:Time><tt:Hour>1</tt:Hour><tt:Minute>2</tt:Minute><tt:Second>3</tt:Second></tt:Time></tt:UTCDateTime>` +
		`</tds:SystemDateAndTime></tds:GetSystemDateAndTimeResponse>`
}

func TestTimeConfig(t *testing.T) {
	for _, tc := range []struct {
		tz   string
		off  int
		okTZ bool
	}{
		{"CST-8", 8 * 3600, true},
		{"UTC-07:00", 7 * 3600, true},
		{"<+0530>-5:30", 5*3600 + 1800, true},
		{"EST5EDT,M3.2.0,M11.1.0", -5 * 3600, true},
		{"GMT", 0, true},
		{"", 0, false},
	} {
		_, tg := newFake(t, map[string]string{
			"GetSystemDateAndTime": sysTime("NTP", "false", tc.tz),
			"GetNTP": `<tds:GetNTPResponse><tds:NTPInformation><tt:FromDHCP>false</tt:FromDHCP>` +
				`<tt:NTPManual><tt:Type>DNS</tt:Type><tt:DNSname>pool.ntp.org</tt:DNSname></tt:NTPManual></tds:NTPInformation></tds:GetNTPResponse>`,
		})
		c, err := onvif.Driver{}.TimeConfig(context.Background(), tg)
		if err != nil {
			t.Fatal(err)
		}
		want := drivers.TimeConfig{NTPEnabled: true, NTPServer: "pool.ntp.org", OffsetSec: tc.off, HasOffset: tc.okTZ, HasDST: true}
		if c != want {
			t.Errorf("%q: got %+v want %+v", tc.tz, c, want)
		}
	}
}

func TestSetTimeConfig(t *testing.T) {
	f, tg := newFake(t, map[string]string{
		"GetSystemDateAndTime": sysTime("Manual", "false", "EST5EDT,M3.2.0,M11.1.0"),
		"GetNTP":               `<tds:GetNTPResponse><tds:NTPInformation><tt:FromDHCP>false</tt:FromDHCP></tds:NTPInformation></tds:GetNTPResponse>`,
		"SetNTP":               empty, "SetSystemDateAndTime": empty,
	})
	d := onvif.Driver{}
	// NTP by IPv4, zone UTC+7 -> POSIX west-positive "UTC-07:00".
	err := d.SetTimeConfig(context.Background(), tg, drivers.TimeConfig{NTPEnabled: true, NTPServer: "192.168.1.1", OffsetSec: 7 * 3600, HasOffset: true, DST: false})
	if err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SetNTP"), `<FromDHCP>false</FromDHCP>`, `<NTPManual><tt:Type>IPv4</tt:Type><tt:IPv4Address>192.168.1.1</tt:IPv4Address></NTPManual>`)
	st := f.req(t, "SetSystemDateAndTime")
	contains(t, st, `<DateTimeType>NTP</DateTimeType>`, `<DaylightSavings>false</DaylightSavings>`, `<TimeZone><tt:TZ>UTC-07:00</tt:TZ></TimeZone>`)
	lacks(t, st, `UTCDateTime`)

	// NTP by DNS name; unchanged offset keeps the device's TZ (with its DST rule).
	err = d.SetTimeConfig(context.Background(), tg, drivers.TimeConfig{NTPEnabled: true, NTPServer: "time.example.test", OffsetSec: -5 * 3600, HasOffset: true, DST: true})
	if err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SetNTP"), `<tt:Type>DNS</tt:Type><tt:DNSname>time.example.test</tt:DNSname>`)
	contains(t, f.req(t, "SetSystemDateAndTime"), `<tt:TZ>EST5EDT,M3.2.0,M11.1.0</tt:TZ>`, `<DaylightSavings>true</DaylightSavings>`)

	// Manual, UTC-3:30 -> "UTC+03:30", with a UTCDateTime.
	n := f.count("SetNTP")
	err = d.SetTimeConfig(context.Background(), tg, drivers.TimeConfig{OffsetSec: -(3*3600 + 1800), HasOffset: true})
	if err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SetSystemDateAndTime"), `<DateTimeType>Manual</DateTimeType>`, `<tt:TZ>UTC+03:30</tt:TZ>`, `<UTCDateTime><tt:Date><tt:Year>`)
	if f.count("SetNTP") != n {
		t.Fatal("SetNTP sent for manual time without a server")
	}
}

const (
	profiles2 = `<trt:GetProfilesResponse>` +
		`<trt:Profiles token="Profile_1"><tt:Name>main</tt:Name><tt:VideoSourceConfiguration token="VSC_1"><tt:SourceToken>VS_1</tt:SourceToken></tt:VideoSourceConfiguration>` +
		`<tt:VideoEncoderConfiguration token="VEC_1"><tt:Encoding>H264</tt:Encoding></tt:VideoEncoderConfiguration></trt:Profiles>` +
		`<trt:Profiles token="Profile_2"><tt:Name>sub</tt:Name><tt:VideoSourceConfiguration token="VSC_1"><tt:SourceToken>VS_1</tt:SourceToken></tt:VideoSourceConfiguration>` +
		`<tt:VideoEncoderConfiguration token="VEC_2"><tt:Encoding>H264</tt:Encoding></tt:VideoEncoderConfiguration></trt:Profiles>` +
		`</trt:GetProfilesResponse>`
	vec1 = `<tt:Name>VEC_1</tt:Name><tt:UseCount>1</tt:UseCount><tt:Encoding>H264</tt:Encoding><tt:Resolution><tt:Width>1920</tt:Width><tt:Height>1080</tt:Height></tt:Resolution>` +
		`<tt:Quality>4</tt:Quality><tt:RateControl><tt:FrameRateLimit>25</tt:FrameRateLimit><tt:EncodingInterval>1</tt:EncodingInterval><tt:BitrateLimit>4096</tt:BitrateLimit></tt:RateControl>` +
		`<tt:H264><tt:GovLength>50</tt:GovLength><tt:H264Profile>High</tt:H264Profile></tt:H264>` +
		`<tt:Multicast><tt:Address><tt:Type>IPv4</tt:Type><tt:IPv4Address>239.0.0.1</tt:IPv4Address></tt:Address><tt:Port>5000</tt:Port><tt:TTL>5</tt:TTL><tt:AutoStart>false</tt:AutoStart></tt:Multicast>` +
		`<tt:SessionTimeout>PT30S</tt:SessionTimeout>`
	vec2 = `<tt:Name>VEC_2</tt:Name><tt:UseCount>1</tt:UseCount><tt:Encoding>H264</tt:Encoding><tt:Resolution><tt:Width>640</tt:Width><tt:Height>360</tt:Height></tt:Resolution>` +
		`<tt:Quality>3</tt:Quality><tt:RateControl><tt:FrameRateLimit>15</tt:FrameRateLimit><tt:EncodingInterval>1</tt:EncodingInterval><tt:BitrateLimit>512</tt:BitrateLimit></tt:RateControl>` +
		`<tt:H264><tt:GovLength>30</tt:GovLength><tt:H264Profile>Main</tt:H264Profile></tt:H264><tt:SessionTimeout>PT60S</tt:SessionTimeout>`
	vecOpts = `<trt:GetVideoEncoderConfigurationOptionsResponse><trt:Options>` +
		`<tt:QualityRange><tt:Min>1</tt:Min><tt:Max>6</tt:Max></tt:QualityRange>` +
		`<tt:JPEG><tt:ResolutionsAvailable><tt:Width>640</tt:Width><tt:Height>360</tt:Height></tt:ResolutionsAvailable><tt:FrameRateRange><tt:Min>1</tt:Min><tt:Max>15</tt:Max></tt:FrameRateRange></tt:JPEG>` +
		`<tt:H264><tt:ResolutionsAvailable><tt:Width>1920</tt:Width><tt:Height>1080</tt:Height></tt:ResolutionsAvailable>` +
		`<tt:ResolutionsAvailable><tt:Width>1280</tt:Width><tt:Height>720</tt:Height></tt:ResolutionsAvailable>` +
		`<tt:GovLengthRange><tt:Min>1</tt:Min><tt:Max>100</tt:Max></tt:GovLengthRange><tt:FrameRateRange><tt:Min>1</tt:Min><tt:Max>25</tt:Max></tt:FrameRateRange>` +
		`<tt:H264ProfilesSupported>Main</tt:H264ProfilesSupported><tt:H264ProfilesSupported>High</tt:H264ProfilesSupported></tt:H264>` +
		`<tt:Extension><tt:H264><tt:BitrateRange><tt:Min>256</tt:Min><tt:Max>8192</tt:Max></tt:BitrateRange></tt:H264></tt:Extension>` +
		`</trt:Options></trt:GetVideoEncoderConfigurationOptionsResponse>`
)

// encFake answers GetVideoEncoderConfiguration by token.
type encFake struct{ *soapFake }

func (e encFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	s := string(b)
	if strings.Contains(s, "<GetVideoEncoderConfiguration ") {
		tok, inner := "VEC_1", vec1
		if strings.Contains(s, "<ConfigurationToken>VEC_2<") {
			tok, inner = "VEC_2", vec2
		}
		e.resp["GetVideoEncoderConfiguration"] = `<trt:GetVideoEncoderConfigurationResponse><trt:Configuration token="` + tok + `">` + inner + `</trt:Configuration></trt:GetVideoEncoderConfigurationResponse>`
	}
	r.Body = io.NopCloser(strings.NewReader(s))
	e.soapFake.ServeHTTP(w, r)
}

func TestEncoding(t *testing.T) {
	f := &soapFake{t: t, resp: map[string]string{
		"GetProfiles": profiles2, "GetVideoEncoderConfigurationOptions": vecOpts, "SetVideoEncoderConfiguration": empty,
	}}
	srv := httptest.NewServer(encFake{f})
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	tg := drivers.Target{Host: host, Port: p, Creds: model.Credentials{Username: user, Password: pass}}
	d := onvif.Driver{}

	c, err := d.Encoding(context.Background(), tg, 1)
	if err != nil {
		t.Fatal(err)
	}
	wantMain := drivers.StreamConfig{Codec: "h264", Width: 1920, Height: 1080, FPS: 25, BitrateKbps: 4096, GOP: 50}
	wantSub := drivers.StreamConfig{Codec: "h264", Width: 640, Height: 360, FPS: 15, BitrateKbps: 512, GOP: 30}
	if c.Main != wantMain || c.Sub != wantSub {
		t.Fatalf("got %+v / %+v", c.Main, c.Sub)
	}
	wantOpts := &drivers.StreamOptions{Codecs: []string{"h264", "mjpeg"}, Resolutions: []drivers.Size{{W: 1920, H: 1080}, {W: 1280, H: 720}},
		MaxFPS: 25, MinKbps: 256, MaxKbps: 8192, MaxGOP: 100}
	if !reflect.DeepEqual(c.MainOptions, wantOpts) {
		t.Fatalf("options %+v", c.MainOptions)
	}
	contains(t, f.req(t, "GetVideoEncoderConfigurationOptions"), `<ConfigurationToken>VEC_2</ConfigurationToken><ProfileToken>Profile_2</ProfileToken>`)

	c.Main.Width, c.Main.Height, c.Main.FPS, c.Main.BitrateKbps, c.Main.GOP = 1280, 720, 20, 2048, 40
	c.Sub.Codec = "mjpeg"
	if err := d.SetEncoding(context.Background(), tg, 1, c); err != nil {
		t.Fatal(err)
	}
	bodies := f.got["SetVideoEncoderConfiguration"]
	if len(bodies) != 2 {
		t.Fatalf("%d sets", len(bodies))
	}
	contains(t, bodies[0], `<Configuration token="VEC_1">`, `<tt:Encoding>H264</tt:Encoding>`,
		`<tt:Resolution><tt:Width>1280</tt:Width><tt:Height>720</tt:Height></tt:Resolution>`, `<tt:Quality>4</tt:Quality>`,
		`<tt:FrameRateLimit>20</tt:FrameRateLimit><tt:EncodingInterval>1</tt:EncodingInterval><tt:BitrateLimit>2048</tt:BitrateLimit>`,
		`<tt:H264><tt:GovLength>40</tt:GovLength><tt:H264Profile>High</tt:H264Profile></tt:H264>`,
		`<tt:IPv4Address>239.0.0.1</tt:IPv4Address></tt:Address><tt:Port>5000</tt:Port><tt:TTL>5</tt:TTL>`,
		`<tt:SessionTimeout>PT30S</tt:SessionTimeout></Configuration><ForcePersistence>true</ForcePersistence>`)
	contains(t, bodies[1], `<Configuration token="VEC_2">`, `<tt:Encoding>JPEG</tt:Encoding>`,
		`<tt:Multicast><tt:Address><tt:Type>IPv4</tt:Type><tt:IPv4Address>0.0.0.0</tt:IPv4Address>`)
	lacks(t, bodies[1], `<tt:H264>`)

	// Out of range values are refused before anything is written.
	n := len(f.got["SetVideoEncoderConfiguration"])
	for _, bad := range []drivers.StreamConfig{
		{Width: 3840, Height: 2160}, {FPS: 30}, {GOP: 200}, {BitrateKbps: 100}, {Codec: "h265"},
	} {
		if err := d.SetEncoding(context.Background(), tg, 1, drivers.EncodeConfig{Main: bad}); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	if len(f.got["SetVideoEncoderConfiguration"]) != n {
		t.Fatal("invalid value written")
	}
	if _, err := d.Encoding(context.Background(), tg, 2); !errors.Is(err, drivers.ErrNoChannel) {
		t.Fatal(err)
	}
}

func TestChannelTitleOSD(t *testing.T) {
	f, tg := newFake(t, map[string]string{
		"GetProfiles": profiles2,
		"GetOSDs": `<trt:GetOSDsResponse>` +
			`<trt:OSDs token="OSD_DATE"><tt:VideoSourceConfigurationToken>VSC_1</tt:VideoSourceConfigurationToken><tt:Type>Text</tt:Type>` +
			`<tt:Position><tt:Type>UpperRight</tt:Type></tt:Position><tt:TextString><tt:Type>DateAndTime</tt:Type></tt:TextString></trt:OSDs>` +
			`<trt:OSDs token="OSD_NAME"><tt:VideoSourceConfigurationToken>VSC_1</tt:VideoSourceConfigurationToken><tt:Type>Text</tt:Type>` +
			`<tt:Position><tt:Type>Custom</tt:Type><tt:Pos x="-0.9" y="-0.8"/></tt:Position>` +
			`<tt:TextString><tt:Type>Plain</tt:Type><tt:FontSize>32</tt:FontSize><tt:FontColor Transparent="0"><tt:Color X="255" Y="255" Z="255" Colorspace="http://www.onvif.org/ver10/colorspace/RGB"/></tt:FontColor>` +
			`<tt:PlainText>Cổng trước</tt:PlainText></tt:TextString></trt:OSDs></trt:GetOSDsResponse>`,
		"SetOSD": empty,
	})
	d := onvif.Driver{}
	title, err := d.ChannelTitle(context.Background(), tg, 1)
	if err != nil || title != "Cổng trước" {
		t.Fatalf("%q %v", title, err)
	}
	contains(t, f.req(t, "GetOSDs"), `<ConfigurationToken>VSC_1</ConfigurationToken>`)
	if err := d.SetChannelTitle(context.Background(), tg, 1, "Kho <A&B>"); err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SetOSD"), `<OSD token="OSD_NAME">`, `<tt:VideoSourceConfigurationToken>VSC_1</tt:VideoSourceConfigurationToken><tt:Type>Text</tt:Type>`,
		`<tt:Position><tt:Type>Custom</tt:Type><tt:Pos x="-0.9" y="-0.8"/></tt:Position>`, `<tt:FontSize>32</tt:FontSize>`,
		`<tt:FontColor Transparent="0"><tt:Color X="255" Y="255" Z="255" Colorspace="http://www.onvif.org/ver10/colorspace/RGB"/></tt:FontColor>`,
		`<tt:PlainText>Kho &lt;A&amp;B&gt;</tt:PlainText>`)
}

func TestUnsupportedFaults(t *testing.T) {
	_, tg := newFake(t, map[string]string{"GetProfiles": profiles2})
	d := onvif.Driver{}
	if _, err := d.ChannelTitle(context.Background(), tg, 1); !errors.Is(err, drivers.ErrUnsupported) {
		t.Errorf("OSD: %v", err)
	}
	if _, err := d.Ports(context.Background(), tg); !errors.Is(err, drivers.ErrUnsupported) {
		t.Errorf("ports: %v", err)
	}
	if _, err := d.Network(context.Background(), tg); !errors.Is(err, drivers.ErrUnsupported) {
		t.Errorf("network: %v", err)
	}
}

func TestChangePasswordKeepsLevel(t *testing.T) {
	f, tg := newFake(t, map[string]string{
		"GetUsers": `<tds:GetUsersResponse><tds:User><tt:Username>operator1</tt:Username><tt:UserLevel>Operator</tt:UserLevel></tds:User>` +
			`<tds:User><tt:Username>admin</tt:Username><tt:UserLevel>Administrator</tt:UserLevel></tds:User></tds:GetUsersResponse>`,
		"SetUsers": empty,
	})
	if err := (onvif.Driver{}).ChangePassword(context.Background(), tg, "New&Pass<1>"); err != nil {
		t.Fatal(err)
	}
	b := f.req(t, "SetUsers")
	contains(t, b, `<User><tt:Username>admin</tt:Username><tt:Password>New&amp;Pass&lt;1&gt;</tt:Password><tt:UserLevel>Administrator</tt:UserLevel></User>`)
	lacks(t, b, "operator1")

	tg.Creds.Username = "nobody"
	if err := (onvif.Driver{}).ChangePassword(context.Background(), tg, "x"); err == nil {
		t.Fatal("unknown user accepted")
	}
}

func TestReboot(t *testing.T) {
	f, tg := newFake(t, map[string]string{"SystemReboot": rebootOK})
	if err := (onvif.Driver{}).Reboot(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	contains(t, f.req(t, "SystemReboot"), `<SystemReboot xmlns="http://www.onvif.org/ver10/device/wsdl"/>`)
}
