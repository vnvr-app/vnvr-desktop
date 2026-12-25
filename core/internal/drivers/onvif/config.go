package onvif

// Device configuration over ONVIF Device Management (devicemgmt.wsdl, ONVIF
// Core spec) and Media (media.wsdl, Media1). Every call is a plain SOAP
// request through session.call, so WS-UsernameToken, HTTP Digest and the
// fault mapping (ActionNotSupported, ter:NotSupported -> ErrUnsupported) are
// the same as for the rest of the driver.
//
// Not implemented, on purpose:
//   - NameConfigurer: ONVIF has no device-name setter. SetHostname changes the
//     DHCP/DNS host name, which is a network identifier with RFC 1123 rules
//     (no spaces, no Vietnamese letters) and is not what the camera shows as
//     its name, so mapping a display name onto it would surprise installers.
//   - Media2 (ver20/media): H.265 and CBR/VBR are only standard there. Media1
//     is what XMeye, Tapo, EZVIZ and Yoosee firmware implement most widely.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

var (
	_ drivers.NetworkConfigurer = Driver{}
	_ drivers.PortConfigurer    = Driver{}
	_ drivers.ChannelTitler     = Driver{}
	_ drivers.TimeConfigurer    = Driver{}
	_ drivers.Encoder           = Driver{}
	_ drivers.PasswordChanger   = Driver{}
	_ drivers.Rebooter          = Driver{}
)

const (
	tdsNS = "http://www.onvif.org/ver10/device/wsdl"
	trtNS = "http://www.onvif.org/ver10/media/wsdl"
	ttNS  = "http://www.onvif.org/ver10/schema"
)

// open is the opening tag of a request in the given service namespace, with
// tt declared for the schema types.
func open(op, ns string) string {
	return `<` + op + ` xmlns="` + ns + `" xmlns:tt="` + ttNS + `">`
}

func tt(name, value string) string {
	return `<tt:` + name + `>` + xmlEscape(value) + `</tt:` + name + `>`
}

// ---------------------------------------------------------------- network

type prefixAddr struct {
	Address      string `xml:"Address"`
	PrefixLength int    `xml:"PrefixLength"`
}

type netIface struct {
	Token   string `xml:"token,attr"`
	Enabled bool   `xml:"Enabled"`
	Info    *struct {
		HwAddress string `xml:"HwAddress"`
		MTU       int    `xml:"MTU"`
	} `xml:"Info"`
	IPv4 *struct {
		Enabled bool `xml:"Enabled"`
		Config  struct {
			Manual   []prefixAddr `xml:"Manual"`
			FromDHCP *prefixAddr  `xml:"FromDHCP"`
			DHCP     bool         `xml:"DHCP"`
		} `xml:"Config"`
	} `xml:"IPv4"`
}

type ipAddr struct {
	Type        string `xml:"Type"`
	IPv4Address string `xml:"IPv4Address"`
	IPv6Address string `xml:"IPv6Address"`
	DNSname     string `xml:"DNSname"`
}

func (a ipAddr) host() string {
	for _, s := range []string{a.IPv4Address, a.DNSname, a.IPv6Address} {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

func ipv4s(list []ipAddr) []string {
	var out []string
	for _, a := range list {
		if ip := net.ParseIP(strings.TrimSpace(a.IPv4Address)); ip != nil && ip.To4() != nil {
			out = append(out, ip.String())
		}
	}
	return out
}

type dnsInfo struct {
	FromDHCP     bool     `xml:"FromDHCP"`
	SearchDomain []string `xml:"SearchDomain"`
	DHCP         []ipAddr `xml:"DNSFromDHCP"`
	Manual       []ipAddr `xml:"DNSManual"`
}

// mainIface picks the first enabled interface with IPv4.
func (s *session) mainIface() (netIface, error) {
	var r struct {
		Ifaces []netIface `xml:"Body>GetNetworkInterfacesResponse>NetworkInterfaces"`
	}
	if err := s.call(s.deviceURL, `<GetNetworkInterfaces xmlns="`+tdsNS+`"/>`, &r); err != nil {
		return netIface{}, err
	}
	for _, i := range r.Ifaces {
		if i.Enabled && i.IPv4 != nil {
			return i, nil
		}
	}
	for _, i := range r.Ifaces {
		if i.IPv4 != nil {
			return i, nil
		}
	}
	return netIface{}, fmt.Errorf("%w: no IPv4 interface", drivers.ErrUnsupported)
}

func (s *session) dns() (dnsInfo, error) {
	var r struct {
		Info dnsInfo `xml:"Body>GetDNSResponse>DNSInformation"`
	}
	err := s.call(s.deviceURL, `<GetDNS xmlns="`+tdsNS+`"/>`, &r)
	return r.Info, err
}

func prefixToMask(n int) string {
	if n <= 0 || n > 32 {
		return ""
	}
	return net.IP(net.CIDRMask(n, 32)).String()
}

func maskToPrefix(mask string) (int, error) {
	ip := net.ParseIP(strings.TrimSpace(mask)).To4()
	if ip == nil {
		return 0, fmt.Errorf("onvif: invalid subnet mask %q", mask)
	}
	ones, bits := net.IPMask(ip).Size()
	if bits != 32 || ones == 0 {
		return 0, fmt.Errorf("onvif: invalid subnet mask %q", mask)
	}
	return ones, nil
}

func validIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() != nil
}

// Network reads GetNetworkInterfaces, GetNetworkDefaultGateway and GetDNS.
func (Driver) Network(ctx context.Context, t drivers.Target) (drivers.NetConfig, error) {
	s := newSession(ctx, t)
	ifc, err := s.mainIface()
	if err != nil {
		return drivers.NetConfig{}, err
	}
	c := drivers.NetConfig{DHCP: ifc.IPv4.Config.DHCP}
	if ifc.Info != nil {
		c.MAC, c.MTU = strings.TrimSpace(ifc.Info.HwAddress), ifc.Info.MTU
	}
	addr := ifc.IPv4.Config.FromDHCP
	if !c.DHCP || addr == nil || addr.Address == "" {
		if len(ifc.IPv4.Config.Manual) > 0 {
			addr = &ifc.IPv4.Config.Manual[0]
		}
	}
	if addr != nil {
		c.Address, c.Mask = strings.TrimSpace(addr.Address), prefixToMask(addr.PrefixLength)
	}

	var gw struct {
		IPv4 []string `xml:"Body>GetNetworkDefaultGatewayResponse>NetworkGateway>IPv4Address"`
	}
	if err := s.call(s.deviceURL, `<GetNetworkDefaultGateway xmlns="`+tdsNS+`"/>`, &gw); err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return drivers.NetConfig{}, err
	}
	if len(gw.IPv4) > 0 {
		c.Gateway = strings.TrimSpace(gw.IPv4[0])
	}

	d, err := s.dns()
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return drivers.NetConfig{}, err
	}
	list := ipv4s(d.Manual)
	if d.FromDHCP {
		list = ipv4s(d.DHCP)
	}
	if len(list) > 0 {
		c.DNS1 = list[0]
	}
	if len(list) > 1 {
		c.DNS2 = list[1]
	}
	return c, nil
}

// SetNetwork writes DNS (SetDNS), the gateway (SetNetworkDefaultGateway, static
// only) and then the address (SetNetworkInterfaces) last, because that is the
// call that can move the device away from the address we talk to.
//
// SetNetworkInterfaces returns RebootNeeded. When it is true the new address
// only applies after a restart, so SetNetwork calls SystemReboot itself: the
// device then comes back on the new address after its boot time (often 30 to
// 90 s). The caller must reconnect on c.Address.
//
// DNS from DHCP: NetConfig has no separate flag, so with DHCP on and DNS
// fields empty or equal to what the DHCP server gave, FromDHCP stays true;
// anything else is written as DNSManual.
func (Driver) SetNetwork(ctx context.Context, t drivers.Target, c drivers.NetConfig) error {
	prefix := 0
	if !c.DHCP {
		if !validIPv4(c.Address) {
			return fmt.Errorf("onvif: invalid IPv4 address %q", c.Address)
		}
		var err error
		if prefix, err = maskToPrefix(c.Mask); err != nil {
			return err
		}
		if c.Gateway != "" && !validIPv4(c.Gateway) {
			return fmt.Errorf("onvif: invalid gateway %q", c.Gateway)
		}
	}
	var dnsList []string
	for _, d := range []string{c.DNS1, c.DNS2} {
		if d = strings.TrimSpace(d); d == "" {
			continue
		} else if !validIPv4(d) {
			return fmt.Errorf("onvif: invalid DNS server %q", d)
		}
		dnsList = append(dnsList, strings.TrimSpace(d))
	}

	s := newSession(ctx, t)
	ifc, err := s.mainIface()
	if err != nil {
		return err
	}

	// DNS.
	cur, err := s.dns()
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return err
	}
	if err == nil {
		fromDHCP := c.DHCP && (len(dnsList) == 0 || cur.FromDHCP && sameList(dnsList, ipv4s(cur.DHCP)))
		var b strings.Builder
		b.WriteString(open("SetDNS", tdsNS))
		fmt.Fprintf(&b, `<FromDHCP>%t</FromDHCP>`, fromDHCP)
		for _, sd := range cur.SearchDomain {
			if sd = strings.TrimSpace(sd); sd != "" {
				b.WriteString(`<SearchDomain>` + xmlEscape(sd) + `</SearchDomain>`)
			}
		}
		if !fromDHCP {
			for _, d := range dnsList {
				b.WriteString(`<DNSManual>` + tt("Type", "IPv4") + tt("IPv4Address", d) + `</DNSManual>`)
			}
		}
		b.WriteString(`</SetDNS>`)
		var out struct{}
		if err := s.call(s.deviceURL, b.String(), &out); err != nil {
			return fmt.Errorf("onvif: SetDNS: %w", err)
		}
	}

	// Gateway. [CẦN KIỂM CHỨNG] some firmware may reject a gateway outside
	// the current subnet before the new address is applied.
	if !c.DHCP && c.Gateway != "" {
		body := `<SetNetworkDefaultGateway xmlns="` + tdsNS + `"><IPv4Address>` + xmlEscape(strings.TrimSpace(c.Gateway)) + `</IPv4Address></SetNetworkDefaultGateway>`
		var out struct{}
		if err := s.call(s.deviceURL, body, &out); err != nil {
			return fmt.Errorf("onvif: SetNetworkDefaultGateway: %w", err)
		}
	}

	// Address.
	var b strings.Builder
	b.WriteString(open("SetNetworkInterfaces", tdsNS))
	b.WriteString(`<InterfaceToken>` + xmlEscape(ifc.Token) + `</InterfaceToken><NetworkInterface>`)
	b.WriteString(tt("Enabled", "true") + `<tt:IPv4>` + tt("Enabled", "true"))
	if !c.DHCP {
		b.WriteString(`<tt:Manual>` + tt("Address", strings.TrimSpace(c.Address)) + tt("PrefixLength", strconv.Itoa(prefix)) + `</tt:Manual>`)
	}
	b.WriteString(tt("DHCP", strconv.FormatBool(c.DHCP)) + `</tt:IPv4></NetworkInterface></SetNetworkInterfaces>`)
	var r struct {
		RebootNeeded bool `xml:"Body>SetNetworkInterfacesResponse>RebootNeeded"`
	}
	if err := s.call(s.deviceURL, b.String(), &r); err != nil {
		return fmt.Errorf("onvif: SetNetworkInterfaces: %w", err)
	}
	if r.RebootNeeded {
		return s.reboot()
	}
	return nil
}

func sameList(a, b []string) bool {
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- ports

type netProtocol struct {
	Name    string `xml:"Name"`
	Enabled bool   `xml:"Enabled"`
	Ports   []int  `xml:"Port"`
}

func (s *session) protocols() ([]netProtocol, error) {
	var r struct {
		P []netProtocol `xml:"Body>GetNetworkProtocolsResponse>NetworkProtocols"`
	}
	err := s.call(s.deviceURL, `<GetNetworkProtocols xmlns="`+tdsNS+`"/>`, &r)
	return r.P, err
}

// Ports reads GetNetworkProtocols. ONVIF has no vendor SDK port: SDK is 0.
func (Driver) Ports(ctx context.Context, t drivers.Target) (drivers.PortConfig, error) {
	ps, err := newSession(ctx, t).protocols()
	if err != nil {
		return drivers.PortConfig{}, err
	}
	var c drivers.PortConfig
	for _, p := range ps {
		if len(p.Ports) == 0 {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(p.Name)) {
		case "HTTP":
			c.HTTP = p.Ports[0]
		case "HTTPS":
			c.HTTPS = p.Ports[0]
		case "RTSP":
			c.RTSP = p.Ports[0]
		}
	}
	return c, nil
}

// SetPorts writes every protocol back with SetNetworkProtocols, replacing the
// first port of HTTP, HTTPS and RTSP when the new value is not 0 and keeping
// Enabled and any extra ports as read.
func (Driver) SetPorts(ctx context.Context, t drivers.Target, c drivers.PortConfig) error {
	for _, p := range []int{c.HTTP, c.HTTPS, c.RTSP} {
		if p < 0 || p > 65535 {
			return fmt.Errorf("onvif: invalid port %d", p)
		}
	}
	s := newSession(ctx, t)
	ps, err := s.protocols()
	if err != nil {
		return err
	}
	if len(ps) == 0 {
		return fmt.Errorf("%w: no network protocols", drivers.ErrUnsupported)
	}
	want := map[string]int{"HTTP": c.HTTP, "HTTPS": c.HTTPS, "RTSP": c.RTSP}
	var b strings.Builder
	b.WriteString(open("SetNetworkProtocols", tdsNS))
	for _, p := range ps {
		name := strings.TrimSpace(p.Name)
		ports := append([]int(nil), p.Ports...)
		if n := want[strings.ToUpper(name)]; n != 0 {
			if len(ports) == 0 {
				ports = []int{n}
			} else {
				ports[0] = n
			}
		}
		b.WriteString(`<NetworkProtocols>` + tt("Name", name) + tt("Enabled", strconv.FormatBool(p.Enabled)))
		for _, n := range ports {
			b.WriteString(tt("Port", strconv.Itoa(n)))
		}
		b.WriteString(`</NetworkProtocols>`)
	}
	b.WriteString(`</SetNetworkProtocols>`)
	var out struct{}
	return s.call(s.deviceURL, b.String(), &out)
}

// ---------------------------------------------------------------- time

type sysDateTime struct {
	Type            string   `xml:"DateTimeType"`
	DaylightSavings bool     `xml:"DaylightSavings"`
	TZ              string   `xml:"TimeZone>TZ"`
	UTC             dateTime `xml:"UTCDateTime"`
}

func (s *session) sysDateTime() (sysDateTime, error) {
	var r struct {
		D sysDateTime `xml:"Body>GetSystemDateAndTimeResponse>SystemDateAndTime"`
	}
	err := s.call(s.deviceURL, `<GetSystemDateAndTime xmlns="`+tdsNS+`"/>`, &r)
	return r.D, err
}

type ntpInfo struct {
	FromDHCP bool     `xml:"FromDHCP"`
	DHCP     []ipAddr `xml:"NTPFromDHCP"`
	Manual   []ipAddr `xml:"NTPManual"`
}

func (s *session) ntp() (ntpInfo, error) {
	var r struct {
		N ntpInfo `xml:"Body>GetNTPResponse>NTPInformation"`
	}
	err := s.call(s.deviceURL, `<GetNTP xmlns="`+tdsNS+`"/>`, &r)
	return r.N, err
}

func firstHost(list []ipAddr) string {
	for _, a := range list {
		if h := a.host(); h != "" {
			return h
		}
	}
	return ""
}

// parsePOSIX reads the UTC offset (east positive, seconds) of a POSIX TZ
// string: "CST-8", "UTC-07:00", "<+07>-7", "EST5EDT,M3.2.0,M11.1.0". POSIX
// counts west as positive. Some firmware puts an IANA name there instead
// ("Asia/Ho_Chi_Minh"); that is resolved with the system zone database.
// [CẦN KIỂM CHỨNG] which firmware sends IANA names.
func parsePOSIX(tz string) (int, bool) {
	s := strings.TrimSpace(tz)
	if s == "" {
		return 0, false
	}
	if strings.Contains(s, "/") && !strings.ContainsAny(s, ",<") {
		if loc, err := time.LoadLocation(s); err == nil {
			_, off := time.Now().In(loc).Zone()
			return off, true
		}
		return 0, false
	}
	i := 0
	if s[0] == '<' {
		j := strings.IndexByte(s, '>')
		if j < 0 {
			return 0, false
		}
		i = j + 1
	} else {
		for i < len(s) && (s[i] >= 'A' && s[i] <= 'Z' || s[i] >= 'a' && s[i] <= 'z') {
			i++
		}
	}
	if i == 0 {
		return 0, false
	}
	rest := s[i:]
	if rest == "" {
		name := strings.ToUpper(s)
		return 0, name == "UTC" || name == "GMT" || name == "Z" || name == "UCT"
	}
	sign := 1
	switch rest[0] {
	case '+':
		rest = rest[1:]
	case '-':
		sign, rest = -1, rest[1:]
	}
	end := 0
	for end < len(rest) && (rest[end] >= '0' && rest[end] <= '9' || rest[end] == ':') {
		end++
	}
	parts := strings.Split(rest[:end], ":")
	if parts[0] == "" || len(parts) > 3 {
		return 0, false
	}
	mult := []int{3600, 60, 1}
	west := 0
	for k, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || k > 0 && n > 59 || k == 0 && n > 24 {
			return 0, false
		}
		west += n * mult[k]
	}
	return -sign * west, true
}

// TimeConfig reads GetSystemDateAndTime (DateTimeType, DaylightSavings, TZ)
// and GetNTP. ONVIF has no NTP port or interval: both are 0.
func (Driver) TimeConfig(ctx context.Context, t drivers.Target) (drivers.TimeConfig, error) {
	s := newSession(ctx, t)
	d, err := s.sysDateTime()
	if err != nil {
		return drivers.TimeConfig{}, err
	}
	c := drivers.TimeConfig{
		NTPEnabled: strings.EqualFold(strings.TrimSpace(d.Type), "NTP"),
		DST:        d.DaylightSavings,
		HasDST:     true,
	}
	c.OffsetSec, c.HasOffset = parsePOSIX(d.TZ)
	n, err := s.ntp()
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return drivers.TimeConfig{}, err
	}
	c.NTPServer = firstHost(n.Manual)
	if n.FromDHCP {
		c.NTPServer = firstHost(n.DHCP)
	}
	return c, nil
}

// SetTimeConfig writes the NTP server with SetNTP (DNS name, IPv4 or IPv6),
// then SetSystemDateAndTime with DateTimeType NTP or Manual, DaylightSavings
// and the zone as a POSIX TZ. The device's own TZ string is kept when its
// offset did not change, so DST rules in it survive. In Manual mode the
// device's current UTC clock is sent back (ONVIF wants UTCDateTime there);
// use drivers.Clock (SetDeviceTime) to set the clock itself.
func (Driver) SetTimeConfig(ctx context.Context, t drivers.Target, c drivers.TimeConfig) error {
	s := newSession(ctx, t)
	cur, err := s.sysDateTime()
	if err != nil {
		return err
	}
	server := strings.TrimSpace(c.NTPServer)
	if c.NTPEnabled || server != "" {
		n, err := s.ntp()
		if err != nil && !(errors.Is(err, drivers.ErrUnsupported) && !c.NTPEnabled) {
			return fmt.Errorf("onvif: GetNTP: %w", err)
		}
		if err == nil {
			fromDHCP := n.FromDHCP && (server == "" || server == firstHost(n.DHCP))
			if !fromDHCP && server == "" {
				return fmt.Errorf("onvif: NTP server is empty")
			}
			var b strings.Builder
			b.WriteString(open("SetNTP", tdsNS))
			fmt.Fprintf(&b, `<FromDHCP>%t</FromDHCP>`, fromDHCP)
			if !fromDHCP {
				b.WriteString(`<NTPManual>`)
				ip := net.ParseIP(server)
				switch {
				case ip != nil && ip.To4() != nil:
					b.WriteString(tt("Type", "IPv4") + tt("IPv4Address", server))
				case ip != nil:
					b.WriteString(tt("Type", "IPv6") + tt("IPv6Address", server))
				default:
					b.WriteString(tt("Type", "DNS") + tt("DNSname", server))
				}
				b.WriteString(`</NTPManual>`)
			}
			b.WriteString(`</SetNTP>`)
			var out struct{}
			if err := s.call(s.deviceURL, b.String(), &out); err != nil {
				return fmt.Errorf("onvif: SetNTP: %w", err)
			}
		}
	}

	typ := "Manual"
	if c.NTPEnabled {
		typ = "NTP"
	}
	var b strings.Builder
	b.WriteString(open("SetSystemDateAndTime", tdsNS))
	b.WriteString(`<DateTimeType>` + typ + `</DateTimeType>`)
	fmt.Fprintf(&b, `<DaylightSavings>%t</DaylightSavings>`, c.DST)
	tz := strings.TrimSpace(cur.TZ)
	if c.HasOffset {
		if off, ok := parsePOSIX(tz); !ok || off != c.OffsetSec {
			tz = drivers.POSIXZone("UTC", c.OffsetSec)
		}
	}
	if tz != "" {
		b.WriteString(`<TimeZone>` + tt("TZ", tz) + `</TimeZone>`)
	}
	if !c.NTPEnabled {
		u := time.Now().Add(s.offset).UTC()
		fmt.Fprintf(&b, `<UTCDateTime><tt:Date><tt:Year>%d</tt:Year><tt:Month>%d</tt:Month><tt:Day>%d</tt:Day></tt:Date>`+
			`<tt:Time><tt:Hour>%d</tt:Hour><tt:Minute>%d</tt:Minute><tt:Second>%d</tt:Second></tt:Time></UTCDateTime>`,
			u.Year(), int(u.Month()), u.Day(), u.Hour(), u.Minute(), u.Second())
	}
	b.WriteString(`</SetSystemDateAndTime>`)
	var out struct{}
	return s.call(s.deviceURL, b.String(), &out)
}

// ---------------------------------------------------------------- encoder

// cfgProfile is the part of a media profile the config calls need (the
// driver's own profile type does not keep configuration tokens).
type cfgProfile struct {
	Token       string `xml:"token,attr"`
	VideoSource struct {
		Token       string `xml:"token,attr"`
		SourceToken string `xml:"SourceToken"`
	} `xml:"VideoSourceConfiguration"`
	Encoder *struct {
		Token string `xml:"token,attr"`
	} `xml:"VideoEncoderConfiguration"`
}

// streamProfiles maps channel 1 to its main and (when it shows the same video
// source) sub profile, as Channels does.
func (s *session) streamProfiles(channel int) (main, sub *cfgProfile, err error) {
	if channel != 1 {
		return nil, nil, drivers.ErrNoChannel
	}
	if err := s.media(); err != nil {
		return nil, nil, err
	}
	var r struct {
		P []cfgProfile `xml:"Body>GetProfilesResponse>Profiles"`
	}
	if err := s.call(s.mediaURL, `<GetProfiles xmlns="`+trtNS+`"/>`, &r); err != nil {
		return nil, nil, err
	}
	if len(r.P) == 0 {
		return nil, nil, fmt.Errorf("%w: no media profile", drivers.ErrUnsupported)
	}
	main = &r.P[0]
	if len(r.P) > 1 && r.P[1].VideoSource.SourceToken == main.VideoSource.SourceToken {
		sub = &r.P[1]
	}
	return main, sub, nil
}

type rng struct {
	Min int `xml:"Min"`
	Max int `xml:"Max"`
}

type videoEncoderConfig struct {
	Token      string `xml:"token,attr"`
	Name       string `xml:"Name"`
	UseCount   int    `xml:"UseCount"`
	Encoding   string `xml:"Encoding"`
	Resolution struct {
		Width  int `xml:"Width"`
		Height int `xml:"Height"`
	} `xml:"Resolution"`
	Quality     string `xml:"Quality"`
	RateControl *struct {
		FrameRateLimit   int `xml:"FrameRateLimit"`
		EncodingInterval int `xml:"EncodingInterval"`
		BitrateLimit     int `xml:"BitrateLimit"`
	} `xml:"RateControl"`
	MPEG4 *struct {
		GovLength int    `xml:"GovLength"`
		Profile   string `xml:"Mpeg4Profile"`
	} `xml:"MPEG4"`
	H264 *struct {
		GovLength int    `xml:"GovLength"`
		Profile   string `xml:"H264Profile"`
	} `xml:"H264"`
	Multicast *struct {
		Address   ipAddr `xml:"Address"`
		Port      int    `xml:"Port"`
		TTL       int    `xml:"TTL"`
		AutoStart bool   `xml:"AutoStart"`
	} `xml:"Multicast"`
	SessionTimeout string `xml:"SessionTimeout"`
}

type codecOptions struct {
	Resolutions []struct {
		Width  int `xml:"Width"`
		Height int `xml:"Height"`
	} `xml:"ResolutionsAvailable"`
	FrameRateRange *rng     `xml:"FrameRateRange"`
	GovLengthRange *rng     `xml:"GovLengthRange"`
	H264Profiles   []string `xml:"H264ProfilesSupported"`
}

type bitrateExt struct {
	BitrateRange *rng `xml:"BitrateRange"`
}

type videoEncoderOptions struct {
	JPEG  *codecOptions `xml:"JPEG"`
	MPEG4 *codecOptions `xml:"MPEG4"`
	H264  *codecOptions `xml:"H264"`
	Ext   struct {
		JPEG *bitrateExt `xml:"JPEG"`
		H264 *bitrateExt `xml:"H264"`
	} `xml:"Extension"`
}

// encodingName maps an ONVIF encoding to StreamConfig.Codec. Media1 only
// defines JPEG, MPEG4 and H264; "H265" is sent by some firmware anyway.
func encodingName(e string) string {
	switch strings.ToUpper(strings.TrimSpace(e)) {
	case "JPEG":
		return "mjpeg"
	case "H264":
		return "h264"
	case "H265", "HEVC":
		return "h265"
	case "MPEG4":
		return "mpeg4"
	}
	return strings.ToLower(e)
}

func (s *session) encoderConfig(token string) (videoEncoderConfig, error) {
	var r struct {
		C videoEncoderConfig `xml:"Body>GetVideoEncoderConfigurationResponse>Configuration"`
	}
	body := `<GetVideoEncoderConfiguration xmlns="` + trtNS + `"><ConfigurationToken>` + xmlEscape(token) + `</ConfigurationToken></GetVideoEncoderConfiguration>`
	err := s.call(s.mediaURL, body, &r)
	return r.C, err
}

func (s *session) encoderOptions(cfgToken, profileToken string) (videoEncoderOptions, error) {
	var r struct {
		O videoEncoderOptions `xml:"Body>GetVideoEncoderConfigurationOptionsResponse>Options"`
	}
	body := `<GetVideoEncoderConfigurationOptions xmlns="` + trtNS + `"><ConfigurationToken>` + xmlEscape(cfgToken) +
		`</ConfigurationToken><ProfileToken>` + xmlEscape(profileToken) + `</ProfileToken></GetVideoEncoderConfigurationOptions>`
	err := s.call(s.mediaURL, body, &r)
	return r.O, err
}

func (c videoEncoderConfig) stream() drivers.StreamConfig {
	sc := drivers.StreamConfig{Codec: encodingName(c.Encoding), Width: c.Resolution.Width, Height: c.Resolution.Height}
	if c.RateControl != nil {
		sc.FPS, sc.BitrateKbps = c.RateControl.FrameRateLimit, c.RateControl.BitrateLimit
	}
	switch {
	case c.H264 != nil:
		sc.GOP = c.H264.GovLength
	case c.MPEG4 != nil:
		sc.GOP = c.MPEG4.GovLength
	}
	return sc
}

// streamOptions turns the options for the current codec into StreamOptions.
func (o videoEncoderOptions) streamOptions(current string) *drivers.StreamOptions {
	so := &drivers.StreamOptions{}
	if o.H264 != nil {
		so.Codecs = append(so.Codecs, "h264")
	}
	if current == "h265" {
		so.Codecs = append(so.Codecs, "h265")
	}
	if o.JPEG != nil {
		so.Codecs = append(so.Codecs, "mjpeg")
	}
	co, br := o.H264, o.Ext.H264
	switch current {
	case "mjpeg":
		co, br = o.JPEG, o.Ext.JPEG
	case "mpeg4":
		co, br = o.MPEG4, nil
	}
	if co != nil {
		for _, r := range co.Resolutions {
			so.Resolutions = append(so.Resolutions, drivers.Size{W: r.Width, H: r.Height})
		}
		if co.FrameRateRange != nil {
			so.MaxFPS = co.FrameRateRange.Max
		}
		if co.GovLengthRange != nil {
			so.MaxGOP = co.GovLengthRange.Max
		}
	}
	if br != nil && br.BitrateRange != nil {
		so.MinKbps, so.MaxKbps = br.BitrateRange.Min, br.BitrateRange.Max
	}
	return so
}

// Encoding reads GetVideoEncoderConfiguration (and its options) of the main
// profile and of the sub profile. BitrateMode is "": Media1 has no CBR/VBR.
func (Driver) Encoding(ctx context.Context, t drivers.Target, channel int) (drivers.EncodeConfig, error) {
	s := newSession(ctx, t)
	main, sub, err := s.streamProfiles(channel)
	if err != nil {
		return drivers.EncodeConfig{}, err
	}
	if main.Encoder == nil {
		return drivers.EncodeConfig{}, fmt.Errorf("%w: no video encoder", drivers.ErrUnsupported)
	}
	var out drivers.EncodeConfig
	read := func(p *cfgProfile) (drivers.StreamConfig, *drivers.StreamOptions, error) {
		c, err := s.encoderConfig(p.Encoder.Token)
		if err != nil {
			return drivers.StreamConfig{}, nil, err
		}
		sc := c.stream()
		o, err := s.encoderOptions(p.Encoder.Token, p.Token)
		if err != nil {
			if errors.Is(err, drivers.ErrUnsupported) {
				return sc, nil, nil
			}
			return drivers.StreamConfig{}, nil, err
		}
		return sc, o.streamOptions(sc.Codec), nil
	}
	if out.Main, out.MainOptions, err = read(main); err != nil {
		return drivers.EncodeConfig{}, err
	}
	if sub != nil && sub.Encoder != nil {
		if out.Sub, out.SubOptions, err = read(sub); err != nil {
			return drivers.EncodeConfig{}, err
		}
	}
	return out, nil
}

// SetEncoding writes the main and sub encoder with SetVideoEncoderConfiguration
// (ForcePersistence=true). The current configuration is read first and sent
// back whole (Quality, Multicast, SessionTimeout as read); 0 fields keep the
// device value. Values are checked against GetVideoEncoderConfigurationOptions
// when the device reports them.
func (Driver) SetEncoding(ctx context.Context, t drivers.Target, channel int, c drivers.EncodeConfig) error {
	s := newSession(ctx, t)
	main, sub, err := s.streamProfiles(channel)
	if err != nil {
		return err
	}
	if main.Encoder == nil {
		return fmt.Errorf("%w: no video encoder", drivers.ErrUnsupported)
	}
	if err := s.setEncoder(main, c.Main); err != nil {
		return fmt.Errorf("onvif: main stream: %w", err)
	}
	if sub != nil && sub.Encoder != nil && sub.Encoder.Token != main.Encoder.Token {
		if err := s.setEncoder(sub, c.Sub); err != nil {
			return fmt.Errorf("onvif: sub stream: %w", err)
		}
	}
	return nil
}

func (s *session) setEncoder(p *cfgProfile, want drivers.StreamConfig) error {
	cur, err := s.encoderConfig(p.Encoder.Token)
	if err != nil {
		return err
	}
	opts, err := s.encoderOptions(p.Encoder.Token, p.Token)
	hasOpts := err == nil
	if err != nil && !errors.Is(err, drivers.ErrUnsupported) {
		return err
	}

	enc := strings.TrimSpace(cur.Encoding)
	codec := encodingName(enc)
	switch want.Codec {
	case "", codec:
	case "h264":
		enc, codec = "H264", "h264"
	case "mjpeg":
		enc, codec = "JPEG", "mjpeg"
	default:
		// H.265 is not a Media1 encoding; it can only be kept when the device
		// already reports it. [CẦN KIỂM CHỨNG] Media2 would be needed to switch.
		return fmt.Errorf("%w: codec %s over ONVIF Media1", drivers.ErrUnsupported, want.Codec)
	}
	if hasOpts && ((codec == "h264" && opts.H264 == nil) || (codec == "mjpeg" && opts.JPEG == nil)) {
		return fmt.Errorf("%w: codec %s", drivers.ErrUnsupported, codec)
	}

	w, h := cur.Resolution.Width, cur.Resolution.Height
	if want.Width > 0 && want.Height > 0 {
		w, h = want.Width, want.Height
	}
	fps, interval, kbps := 0, 1, 0
	if cur.RateControl != nil {
		fps, interval, kbps = cur.RateControl.FrameRateLimit, cur.RateControl.EncodingInterval, cur.RateControl.BitrateLimit
	}
	if interval <= 0 {
		interval = 1
	}
	if want.FPS > 0 {
		fps = want.FPS
	}
	if want.BitrateKbps > 0 {
		kbps = want.BitrateKbps
	}
	gov, h264Profile := 0, ""
	if cur.H264 != nil {
		gov, h264Profile = cur.H264.GovLength, cur.H264.Profile
	} else if cur.MPEG4 != nil {
		gov = cur.MPEG4.GovLength
	}
	if want.GOP > 0 {
		gov = want.GOP
	}

	if hasOpts {
		so := opts.streamOptions(codec)
		if len(so.Resolutions) > 0 && !hasSize(so.Resolutions, w, h) {
			return fmt.Errorf("onvif: resolution %dx%d not offered by the device", w, h)
		}
		if so.MaxFPS > 0 && fps > so.MaxFPS {
			return fmt.Errorf("onvif: %d fps above the device maximum %d", fps, so.MaxFPS)
		}
		if so.MaxGOP > 0 && gov > so.MaxGOP {
			return fmt.Errorf("onvif: GOP %d above the device maximum %d", gov, so.MaxGOP)
		}
		if so.MaxKbps > 0 && (kbps > so.MaxKbps || kbps < so.MinKbps) {
			return fmt.Errorf("onvif: bitrate %d kbps outside %d-%d", kbps, so.MinKbps, so.MaxKbps)
		}
		if h264Profile == "" && opts.H264 != nil && len(opts.H264.H264Profiles) > 0 {
			h264Profile = opts.H264.H264Profiles[0]
		}
	}
	if h264Profile == "" {
		h264Profile = "Main"
	}

	var b strings.Builder
	b.WriteString(open("SetVideoEncoderConfiguration", trtNS))
	b.WriteString(`<Configuration token="` + xmlEscape(cur.Token) + `">`)
	b.WriteString(tt("Name", cur.Name) + tt("UseCount", strconv.Itoa(cur.UseCount)) + tt("Encoding", enc))
	b.WriteString(`<tt:Resolution>` + tt("Width", strconv.Itoa(w)) + tt("Height", strconv.Itoa(h)) + `</tt:Resolution>`)
	q := strings.TrimSpace(cur.Quality)
	if q == "" {
		q = "5" // [CẦN KIỂM CHỨNG] mid value when the device reported none
	}
	b.WriteString(tt("Quality", q))
	b.WriteString(`<tt:RateControl>` + tt("FrameRateLimit", strconv.Itoa(fps)) + tt("EncodingInterval", strconv.Itoa(interval)) +
		tt("BitrateLimit", strconv.Itoa(kbps)) + `</tt:RateControl>`)
	switch codec {
	case "h264", "h265":
		// Non-standard H265 firmware keeps its GOP in the H264 element.
		// [CẦN KIỂM CHỨNG] for each such firmware.
		b.WriteString(`<tt:H264>` + tt("GovLength", strconv.Itoa(gov)) + tt("H264Profile", h264Profile) + `</tt:H264>`)
	case "mpeg4":
		prof := "SP"
		if cur.MPEG4 != nil && cur.MPEG4.Profile != "" {
			prof = cur.MPEG4.Profile
		}
		b.WriteString(`<tt:MPEG4>` + tt("GovLength", strconv.Itoa(gov)) + tt("Mpeg4Profile", prof) + `</tt:MPEG4>`)
	}
	// Multicast and SessionTimeout are required by the schema; send them back.
	mc := cur.Multicast
	addrType, addr := "IPv4", "0.0.0.0"
	port, ttl, auto := 0, 0, false
	if mc != nil {
		if mc.Address.Type != "" {
			addrType = mc.Address.Type
		}
		if a := mc.Address.host(); a != "" {
			addr = a
		}
		port, ttl, auto = mc.Port, mc.TTL, mc.AutoStart
	}
	addrField := "IPv4Address"
	if strings.EqualFold(addrType, "IPv6") {
		addrField = "IPv6Address"
	}
	b.WriteString(`<tt:Multicast><tt:Address>` + tt("Type", addrType) + tt(addrField, addr) + `</tt:Address>` +
		tt("Port", strconv.Itoa(port)) + tt("TTL", strconv.Itoa(ttl)) + tt("AutoStart", strconv.FormatBool(auto)) + `</tt:Multicast>`)
	st := strings.TrimSpace(cur.SessionTimeout)
	if st == "" {
		st = "PT60S"
	}
	b.WriteString(tt("SessionTimeout", st))
	b.WriteString(`</Configuration><ForcePersistence>true</ForcePersistence></SetVideoEncoderConfiguration>`)
	var out struct{}
	return s.call(s.mediaURL, b.String(), &out)
}

func hasSize(list []drivers.Size, w, h int) bool {
	for _, s := range list {
		if s.W == w && s.H == h {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- channel title (OSD)

type color struct {
	X          string `xml:"X,attr"`
	Y          string `xml:"Y,attr"`
	Z          string `xml:"Z,attr"`
	Colorspace string `xml:"Colorspace,attr"`
}

type osdColor struct {
	Transparent string `xml:"Transparent,attr"`
	Color       color  `xml:"Color"`
}

func (c *osdColor) xml(name string) string {
	if c == nil {
		return ""
	}
	attrs := ""
	if c.Transparent != "" {
		attrs = ` Transparent="` + xmlEscape(c.Transparent) + `"`
	}
	ca := ` X="` + xmlEscape(c.Color.X) + `" Y="` + xmlEscape(c.Color.Y) + `" Z="` + xmlEscape(c.Color.Z) + `"`
	if c.Color.Colorspace != "" {
		ca += ` Colorspace="` + xmlEscape(c.Color.Colorspace) + `"`
	}
	return `<tt:` + name + attrs + `><tt:Color` + ca + `/></tt:` + name + `>`
}

type osdConfig struct {
	Token    string `xml:"token,attr"`
	Source   string `xml:"VideoSourceConfigurationToken"`
	Type     string `xml:"Type"`
	Position struct {
		Type string `xml:"Type"`
		Pos  *struct {
			X string `xml:"x,attr"`
			Y string `xml:"y,attr"`
		} `xml:"Pos"`
	} `xml:"Position"`
	Text *struct {
		Type       string    `xml:"Type"`
		FontSize   string    `xml:"FontSize"`
		FontColor  *osdColor `xml:"FontColor"`
		Background *osdColor `xml:"BackgroundColor"`
		PlainText  string    `xml:"PlainText"`
	} `xml:"TextString"`
}

// titleOSD returns the first plain-text OSD of channel 1 (GetOSDs, Media 2.6+
// in the Media1 namespace). On XMeye-style cameras this is the channel title
// drawn on the picture. [CẦN KIỂM CHỨNG] per firmware, and which OSD a camera
// with several plain-text OSDs treats as its title.
func (s *session) titleOSD(channel int) (osdConfig, error) {
	main, _, err := s.streamProfiles(channel)
	if err != nil {
		return osdConfig{}, err
	}
	var r struct {
		OSDs []osdConfig `xml:"Body>GetOSDsResponse>OSDs"`
	}
	body := `<GetOSDs xmlns="` + trtNS + `"><ConfigurationToken>` + xmlEscape(main.VideoSource.Token) + `</ConfigurationToken></GetOSDs>`
	if err := s.call(s.mediaURL, body, &r); err != nil {
		return osdConfig{}, err
	}
	for _, o := range r.OSDs {
		if strings.EqualFold(o.Type, "Text") && o.Text != nil && strings.EqualFold(o.Text.Type, "Plain") {
			if o.Source == "" {
				o.Source = main.VideoSource.Token
			}
			return o, nil
		}
	}
	return osdConfig{}, fmt.Errorf("%w: no text OSD", drivers.ErrUnsupported)
}

// ChannelTitle reads the first plain-text OSD.
func (Driver) ChannelTitle(ctx context.Context, t drivers.Target, channel int) (string, error) {
	o, err := newSession(ctx, t).titleOSD(channel)
	if err != nil {
		return "", err
	}
	return o.Text.PlainText, nil
}

// SetChannelTitle rewrites the first plain-text OSD with SetOSD, keeping its
// position, font size and colours. It does not create an OSD (CreateOSD).
func (Driver) SetChannelTitle(ctx context.Context, t drivers.Target, channel int, title string) error {
	s := newSession(ctx, t)
	o, err := s.titleOSD(channel)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(open("SetOSD", trtNS))
	b.WriteString(`<OSD token="` + xmlEscape(o.Token) + `">`)
	b.WriteString(tt("VideoSourceConfigurationToken", o.Source) + tt("Type", "Text"))
	pt := o.Position.Type
	if pt == "" {
		pt = "UpperLeft"
	}
	b.WriteString(`<tt:Position>` + tt("Type", pt))
	if p := o.Position.Pos; p != nil {
		b.WriteString(`<tt:Pos x="` + xmlEscape(p.X) + `" y="` + xmlEscape(p.Y) + `"/>`)
	}
	b.WriteString(`</tt:Position><tt:TextString>` + tt("Type", "Plain"))
	if o.Text.FontSize != "" {
		b.WriteString(tt("FontSize", o.Text.FontSize))
	}
	b.WriteString(o.Text.FontColor.xml("FontColor") + o.Text.Background.xml("BackgroundColor"))
	b.WriteString(tt("PlainText", title) + `</tt:TextString></OSD></SetOSD>`)
	var out struct{}
	return s.call(s.mediaURL, b.String(), &out)
}

// ---------------------------------------------------------------- password, reboot

// ChangePassword calls GetUsers, then SetUsers for the account in t.Creds with
// the new password and the UserLevel it already has.
func (Driver) ChangePassword(ctx context.Context, t drivers.Target, newPassword string) error {
	if newPassword == "" {
		return fmt.Errorf("onvif: empty password")
	}
	s := newSession(ctx, t)
	var r struct {
		Users []struct {
			Username  string `xml:"Username"`
			UserLevel string `xml:"UserLevel"`
		} `xml:"Body>GetUsersResponse>User"`
	}
	if err := s.call(s.deviceURL, `<GetUsers xmlns="`+tdsNS+`"/>`, &r); err != nil {
		return err
	}
	level := ""
	for _, u := range r.Users {
		if u.Username == t.Creds.Username {
			level = strings.TrimSpace(u.UserLevel)
			break
		}
	}
	if level == "" {
		return fmt.Errorf("%w: user not listed by GetUsers", drivers.ErrUnsupported)
	}
	body := open("SetUsers", tdsNS) + `<User>` + tt("Username", t.Creds.Username) + tt("Password", newPassword) +
		tt("UserLevel", level) + `</User></SetUsers>`
	var out struct{}
	return s.call(s.deviceURL, body, &out)
}

// Reboot calls SystemReboot.
func (Driver) Reboot(ctx context.Context, t drivers.Target) error {
	return newSession(ctx, t).reboot()
}

func (s *session) reboot() error {
	var out struct{}
	if err := s.call(s.deviceURL, `<SystemReboot xmlns="`+tdsNS+`"/>`, &out); err != nil {
		return fmt.Errorf("onvif: SystemReboot: %w", err)
	}
	return nil
}
