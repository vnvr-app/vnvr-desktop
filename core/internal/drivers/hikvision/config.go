package hikvision

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

// Device configuration over ISAPI.
//
// Every setter reads the ISAPI document, changes only the elements it owns
// and PUTs the document back, so elements this driver does not know (and
// newer firmware adds) are preserved. A PUT is accepted when the HTTP status
// is 2xx and the ResponseStatus statusCode is 1 (OK) or 7 (Reboot Required).
// "Reboot required" is reported as success (nil): the device has saved the
// value and applies it after its next restart, which the UI offers through
// Reboot.
var (
	_ drivers.NetworkConfigurer = Driver{}
	_ drivers.PortConfigurer    = Driver{}
	_ drivers.NameConfigurer    = Driver{}
	_ drivers.ChannelTitler     = Driver{}
	_ drivers.TimeConfigurer    = Driver{}
	_ drivers.Encoder           = Driver{}
	_ drivers.PasswordChanger   = Driver{}
	_ drivers.Rebooter          = Driver{}
)

const (
	isapiIface     = "/ISAPI/System/Network/interfaces/1"
	isapiAdmin     = "/ISAPI/Security/adminAccesses"
	isapiDevInfo   = "/ISAPI/System/deviceInfo"
	isapiTime      = "/ISAPI/System/time"
	isapiNTP       = "/ISAPI/System/time/ntpServers/1"
	isapiUsers     = "/ISAPI/Security/users"
	isapiReboot    = "/ISAPI/System/reboot"
	isapiProxyChan = "/ISAPI/ContentMgmt/InputProxy/channels/"
	isapiVideoIn   = "/ISAPI/System/Video/inputs/channels/"
)

// ---- network ----

type netIfaceDoc struct {
	IP struct {
		Addressing string `xml:"addressingType"`
		Address    string `xml:"ipAddress"`
		Mask       string `xml:"subnetMask"`
		Gateway    string `xml:"DefaultGateway>ipAddress"`
		DNS1       string `xml:"PrimaryDNS>ipAddress"`
		DNS2       string `xml:"SecondaryDNS>ipAddress"`
	} `xml:"IPAddress"`
	Link struct {
		MAC string `xml:"MACAddress"`
		MTU int    `xml:"MTU"`
	} `xml:"Link"`
}

// Network reads /ISAPI/System/Network/interfaces/1 (IPAddress and Link).
// [CẦN KIỂM CHỨNG] recorders with two NICs or bonding: interface 1 is
// assumed to be the LAN the installer reaches the device on.
func (Driver) Network(ctx context.Context, t drivers.Target) (drivers.NetConfig, error) {
	var d netIfaceDoc
	if err := getXML(ctx, httpauth.Client(t), t, isapiIface, &d); err != nil {
		return drivers.NetConfig{}, err
	}
	return drivers.NetConfig{
		DHCP:    strings.EqualFold(strings.TrimSpace(d.IP.Addressing), "dynamic"),
		Address: strings.TrimSpace(d.IP.Address),
		Mask:    strings.TrimSpace(d.IP.Mask),
		Gateway: strings.TrimSpace(d.IP.Gateway),
		DNS1:    strings.TrimSpace(d.IP.DNS1),
		DNS2:    strings.TrimSpace(d.IP.DNS2),
		MAC:     strings.TrimSpace(d.Link.MAC),
		MTU:     d.Link.MTU,
	}, nil
}

// SetNetwork writes addressingType, the static address, mask, gateway and
// DNS into the interface document and PUTs it back. An empty DNS field is
// left as the device has it. After an address change the device answers on
// the new address (usually after it returns statusCode 7 and restarts its
// network stack); the reply to this PUT may then never arrive.
// [CẦN KIỂM CHỨNG] whether firmware keeps manual DNS while DHCP is on (some
// models have a separate "auto DNS" switch this driver does not touch).
func (Driver) SetNetwork(ctx context.Context, t drivers.Target, c drivers.NetConfig) error {
	if !c.DHCP {
		for _, v := range []string{c.Address, c.Mask} {
			if !isIPv4(v) {
				return fmt.Errorf("hikvision: invalid IPv4 address %q", v)
			}
		}
		if c.Gateway != "" && !isIPv4(c.Gateway) {
			return fmt.Errorf("hikvision: invalid gateway %q", c.Gateway)
		}
	}
	for _, v := range []string{c.DNS1, c.DNS2} {
		if v != "" && !isIPv4(v) {
			return fmt.Errorf("hikvision: invalid DNS %q", v)
		}
	}
	cl := httpauth.Client(t)
	doc, err := getRaw(ctx, cl, t, isapiIface)
	if err != nil {
		return err
	}
	mode := "static"
	if c.DHCP {
		mode = "dynamic"
	}
	edits := []edit{{mode, []string{"IPAddress", "addressingType"}}}
	if !c.DHCP {
		edits = append(edits,
			edit{c.Address, []string{"IPAddress", "ipAddress"}},
			edit{c.Mask, []string{"IPAddress", "subnetMask"}})
		if c.Gateway != "" {
			edits = append(edits, edit{c.Gateway, []string{"IPAddress", "DefaultGateway", "ipAddress"}})
		}
	}
	if c.DNS1 != "" {
		edits = append(edits, edit{c.DNS1, []string{"IPAddress", "PrimaryDNS", "ipAddress"}})
	}
	if c.DNS2 != "" {
		edits = append(edits, edit{c.DNS2, []string{"IPAddress", "SecondaryDNS", "ipAddress"}})
	}
	if doc, err = applyEdits(doc, edits); err != nil {
		return err
	}
	return putDoc(ctx, cl, t, isapiIface, doc)
}

func isIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() != nil
}

// ---- ports ----

type adminAccessDoc struct {
	Protocols []struct {
		Protocol string `xml:"protocol"`
		Port     int    `xml:"portNo"`
	} `xml:"AdminAccessProtocol"`
}

// portField maps an AdminAccessProtocol protocol to its PortConfig field.
func portField(c *drivers.PortConfig, protocol string) *int {
	switch strings.ToUpper(strings.TrimSpace(protocol)) {
	case "HTTP":
		return &c.HTTP
	case "HTTPS":
		return &c.HTTPS
	case "RTSP":
		return &c.RTSP
	case "DEV_MANAGE": // the SDK / "server" port, 8000 by default
		return &c.SDK
	}
	return nil
}

// Ports reads /ISAPI/Security/adminAccesses.
func (Driver) Ports(ctx context.Context, t drivers.Target) (drivers.PortConfig, error) {
	var d adminAccessDoc
	if err := getXML(ctx, httpauth.Client(t), t, isapiAdmin, &d); err != nil {
		return drivers.PortConfig{}, err
	}
	var pc drivers.PortConfig
	for _, p := range d.Protocols {
		if f := portField(&pc, p.Protocol); f != nil && *f == 0 {
			*f = p.Port
		}
	}
	return pc, nil
}

// SetPorts changes portNo of each listed protocol whose port differs and
// PUTs the whole list back. After an HTTP or HTTPS change the device answers
// on the new port, so the caller must store it in the device's Target.
// [CẦN KIỂM CHỨNG] some recorders restart services (statusCode 7) and
// refuse ports below 1024 other than the defaults.
func (Driver) SetPorts(ctx context.Context, t drivers.Target, c drivers.PortConfig) error {
	for _, p := range []int{c.HTTP, c.HTTPS, c.RTSP, c.SDK} {
		if p < 0 || p > 65535 {
			return fmt.Errorf("hikvision: invalid port %d", p)
		}
	}
	cl := httpauth.Client(t)
	doc, err := getRaw(ctx, cl, t, isapiAdmin)
	if err != nil {
		return err
	}
	changed := false
	doc, err = editChildren(doc, "AdminAccessProtocol", func(block []byte) ([]byte, error) {
		var p struct {
			Protocol string `xml:"protocol"`
			Port     int    `xml:"portNo"`
		}
		if err := xml.Unmarshal(block, &p); err != nil {
			return nil, err
		}
		want := portField(&c, p.Protocol)
		if want == nil || *want == 0 || *want == p.Port {
			return block, nil
		}
		changed = true
		return setText(block, strconv.Itoa(*want), "portNo")
	})
	if err != nil || !changed {
		return err
	}
	return putDoc(ctx, cl, t, isapiAdmin, doc)
}

// ---- device name ----

// DeviceName reads deviceName from /ISAPI/System/deviceInfo.
func (Driver) DeviceName(ctx context.Context, t drivers.Target) (string, error) {
	var di deviceInfo
	if err := getXML(ctx, httpauth.Client(t), t, isapiDevInfo, &di); err != nil {
		return "", err
	}
	return strings.TrimSpace(di.DeviceName), nil
}

// SetDeviceName changes only deviceName in /ISAPI/System/deviceInfo.
// [CẦN KIỂM CHỨNG] the length limit (32 bytes on the web UI of most models);
// the device refuses longer names with statusCode 6.
func (Driver) SetDeviceName(ctx context.Context, t drivers.Target, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("hikvision: empty device name")
	}
	cl := httpauth.Client(t)
	doc, err := getRaw(ctx, cl, t, isapiDevInfo)
	if err != nil {
		return err
	}
	if doc, err = setText(doc, name, "deviceName"); err != nil {
		return err
	}
	return putDoc(ctx, cl, t, isapiDevInfo, doc)
}

// ---- channel title ----

// titleDoc finds the document holding a channel's name, the way channels()
// does: an IP channel of a recorder is an InputProxy channel; a camera (or
// an analog input of a DVR) is a video input.
func titleDoc(ctx context.Context, c *http.Client, t drivers.Target, channel int) (string, []byte, error) {
	if channel < 1 || channel > maxChannel {
		return "", nil, drivers.ErrNoChannel
	}
	n := strconv.Itoa(channel)
	for _, p := range []string{isapiProxyChan + n, isapiVideoIn + n} {
		doc, err := getRaw(ctx, c, t, p)
		if err == nil {
			return p, doc, nil
		}
		if !errors.Is(err, drivers.ErrUnsupported) {
			return "", nil, err
		}
	}
	return "", nil, drivers.ErrUnsupported
}

// ChannelTitle reads <name> of InputProxy/channels/{id} on a recorder, or of
// System/Video/inputs/channels/{id} on a camera.
func (Driver) ChannelTitle(ctx context.Context, t drivers.Target, channel int) (string, error) {
	_, doc, err := titleDoc(ctx, httpauth.Client(t), t, channel)
	if err != nil {
		return "", err
	}
	var d struct {
		Name string `xml:"name"`
	}
	if err := xml.Unmarshal(doc, &d); err != nil {
		return "", fmt.Errorf("hikvision: bad channel XML: %w", err)
	}
	return strings.TrimSpace(d.Name), nil
}

// SetChannelTitle changes <name> in the same document and PUTs it back.
// [CẦN KIỂM CHỨNG] (1) an InputProxy PUT carries sourceInputPortDescriptor
// back without the camera password (the GET does not return it); recorders
// tested by others keep the stored password, but a firmware could reconnect
// the channel or ask for it. (2) on cameras the OSD text may come from
// overlays/channelNameOverlay instead of the video input name on some
// models; this driver writes only the video input name.
func (Driver) SetChannelTitle(ctx context.Context, t drivers.Target, channel int, title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("hikvision: empty channel title")
	}
	cl := httpauth.Client(t)
	path, doc, err := titleDoc(ctx, cl, t, channel)
	if err != nil {
		return err
	}
	if doc, err = setText(doc, title, "name"); err != nil {
		return err
	}
	return putDoc(ctx, cl, t, path, doc)
}

// ---- time ----

type timeDoc struct {
	Mode  string `xml:"timeMode"`
	Local string `xml:"localTime"`
	Zone  string `xml:"timeZone"`
}

type ntpDoc struct {
	Format   string `xml:"addressingFormatType"`
	Host     string `xml:"hostName"`
	IP       string `xml:"ipAddress"`
	Port     int    `xml:"portNo"`
	Interval int    `xml:"synchronizeInterval"`
}

// ISAPI zones are POSIX TZ strings with seconds: "CST-7:00:00" is UTC+7,
// "CST+5:30:00" is UTC-5:30. A DST part may follow, e.g.
// "CST+5:00:00DST01:00:00,M3.2.0/02:00:00,M11.1.0/02:00:00".
// [CẦN KIỂM CHỨNG] the exact DST suffix grammar across firmware.
var zoneRe = regexp.MustCompile(`^([A-Za-z]{3,}|<[^>]*>)([+-]?)(\d{1,2})(?::(\d{1,2}))?(?::(\d{1,2}))?(.*)$`)

// parseZone returns the zone's name, its offset east of UTC in seconds and
// its DST part ("" when none).
func parseZone(s string) (name string, offsetSec int, dst string, ok bool) {
	m := zoneRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", 0, "", false
	}
	h, _ := strconv.Atoi(m[3])
	mi, _ := strconv.Atoi(m[4])
	se, _ := strconv.Atoi(m[5])
	west := h*3600 + mi*60 + se
	if m[2] == "-" {
		west = -west
	}
	return m[1], -west, strings.TrimSpace(m[6]), true
}

// formatZone is the inverse of parseZone, in the device's own style
// ("CST-7:00:00", "CST+3:30:00"). [CẦN KIỂM CHỨNG] UTC itself is written
// "CST+0:00:00".
func formatZone(name string, offsetSec int, dst string) string {
	sign := "+"
	west := -offsetSec
	if west < 0 {
		sign, west = "-", -west
	}
	if name == "" {
		name = "CST"
	}
	return fmt.Sprintf("%s%s%d:%02d:%02d%s", name, sign, west/3600, west%3600/60, west%60, dst)
}

// TimeConfig reads /ISAPI/System/time and /ISAPI/System/time/ntpServers/1.
// HasDST is true only when the zone carries a DST rule: the driver can turn
// that rule off (and back on within the same session) but has no rule to
// invent for a zone that never had one.
func (Driver) TimeConfig(ctx context.Context, t drivers.Target) (drivers.TimeConfig, error) {
	cl := httpauth.Client(t)
	var td timeDoc
	if err := getXML(ctx, cl, t, isapiTime, &td); err != nil {
		return drivers.TimeConfig{}, err
	}
	tc := drivers.TimeConfig{NTPEnabled: strings.EqualFold(strings.TrimSpace(td.Mode), "NTP")}
	if _, off, dst, ok := parseZone(td.Zone); ok {
		tc.OffsetSec, tc.HasOffset = off, true
		tc.DST, tc.HasDST = dst != "", dst != ""
	}
	var nd ntpDoc
	switch err := getXML(ctx, cl, t, isapiNTP, &nd); {
	case err == nil:
		host, ip := strings.TrimSpace(nd.Host), strings.TrimSpace(nd.IP)
		if strings.EqualFold(strings.TrimSpace(nd.Format), "ipaddress") && ip != "" || host == "" {
			tc.NTPServer = ip
		} else {
			tc.NTPServer = host
		}
		tc.NTPPort, tc.NTPIntervalMin = nd.Port, nd.Interval
	case !errors.Is(err, drivers.ErrUnsupported):
		return drivers.TimeConfig{}, err
	}
	return tc, nil
}

// SetTimeConfig first writes the NTP server (so a switch to NTP syncs with
// the new one), then timeMode and timeZone. localTime is sent back as the
// instant the device reported, moved on by the time spent since, in the new
// zone, so the clock does not jump. A DST rule is kept when DST stays on and
// dropped when it is turned off.
// [CẦN KIỂM CHỨNG] whether every firmware accepts localTime in NTP mode and
// a timeZone change in the same PUT as a mode change.
func (Driver) SetTimeConfig(ctx context.Context, t drivers.Target, c drivers.TimeConfig) error {
	cl := httpauth.Client(t)
	if srv := strings.TrimSpace(c.NTPServer); srv != "" {
		if c.NTPPort < 0 || c.NTPPort > 65535 {
			return fmt.Errorf("hikvision: invalid NTP port %d", c.NTPPort)
		}
		doc, err := getRaw(ctx, cl, t, isapiNTP)
		if err != nil {
			return err
		}
		var edits []edit
		if ip := net.ParseIP(srv); ip != nil {
			edits = append(edits, edit{"ipaddress", []string{"addressingFormatType"}}, edit{srv, []string{"ipAddress"}})
		} else {
			edits = append(edits, edit{"hostname", []string{"addressingFormatType"}}, edit{srv, []string{"hostName"}})
		}
		if c.NTPPort > 0 {
			edits = append(edits, edit{strconv.Itoa(c.NTPPort), []string{"portNo"}})
		}
		if c.NTPIntervalMin > 0 {
			edits = append(edits, edit{strconv.Itoa(c.NTPIntervalMin), []string{"synchronizeInterval"}})
		}
		if doc, err = applyEdits(doc, edits); err != nil {
			return err
		}
		if err := putDoc(ctx, cl, t, isapiNTP, doc); err != nil {
			return err
		}
	}

	doc, err := getRaw(ctx, cl, t, isapiTime)
	if err != nil {
		return err
	}
	readAt := time.Now()
	var td timeDoc
	if err := xml.Unmarshal(doc, &td); err != nil {
		return fmt.Errorf("hikvision: bad XML from %s: %w", isapiTime, err)
	}
	var edits []edit
	mode := strings.TrimSpace(td.Mode)
	switch {
	case c.NTPEnabled:
		mode = "NTP"
	case strings.EqualFold(mode, "NTP") || mode == "":
		mode = "manual"
	}
	edits = append(edits, edit{mode, []string{"timeMode"}})
	if c.HasOffset {
		if c.OffsetSec < -12*3600 || c.OffsetSec > 14*3600 {
			return fmt.Errorf("hikvision: invalid UTC offset %d", c.OffsetSec)
		}
		name, _, dst, _ := parseZone(td.Zone)
		if !c.DST {
			dst = ""
		}
		edits = append(edits, edit{formatZone(name, c.OffsetSec, dst), []string{"timeZone"}})
		lt := strings.TrimSpace(td.Local)
		if tm, err := time.Parse(time.RFC3339, lt); err == nil && !strings.HasSuffix(lt, "Z") {
			now := tm.Add(time.Since(readAt)).In(time.FixedZone("", c.OffsetSec))
			edits = append(edits, edit{now.Format("2006-01-02T15:04:05-07:00"), []string{"localTime"}})
		}
	}
	if doc, err = applyEdits(doc, edits); err != nil {
		return err
	}
	return putDoc(ctx, cl, t, isapiTime, doc)
}

// ---- encoding ----

type streamDoc struct {
	Video struct {
		Codec   string `xml:"videoCodecType"`
		Width   int    `xml:"videoResolutionWidth"`
		Height  int    `xml:"videoResolutionHeight"`
		Control string `xml:"videoQualityControlType"`
		CBR     int    `xml:"constantBitRate"`
		VBRCap  int    `xml:"vbrUpperCap"`
		FPS     int    `xml:"maxFrameRate"` // fps × 100
		GOP     int    `xml:"GovLength"`
	} `xml:"Video"`
}

type capVal struct {
	Opt string `xml:"opt,attr"`
	Min string `xml:"min,attr"`
	Max string `xml:"max,attr"`
}

type streamCapsDoc struct {
	Video struct {
		Codec  capVal `xml:"videoCodecType"`
		Width  capVal `xml:"videoResolutionWidth"`
		Height capVal `xml:"videoResolutionHeight"`
		CBR    capVal `xml:"constantBitRate"`
		VBRCap capVal `xml:"vbrUpperCap"`
		FPS    capVal `xml:"maxFrameRate"`
		GOP    capVal `xml:"GovLength"`
	} `xml:"Video"`
}

func streamCodec(s string) string {
	if c := codec(s); c != "" {
		return c
	}
	if strings.Contains(strings.ToUpper(s), "JPEG") {
		return "mjpeg"
	}
	return ""
}

func isapiCodec(c string) string {
	switch strings.ToLower(c) {
	case "h264":
		return "H.264"
	case "h265":
		return "H.265"
	case "mjpeg":
		return "MJPEG"
	}
	return ""
}

func toStream(d streamDoc) drivers.StreamConfig {
	v := d.Video
	s := drivers.StreamConfig{
		Codec:  streamCodec(v.Codec),
		Width:  v.Width,
		Height: v.Height,
		FPS:    v.FPS / 100,
		GOP:    v.GOP,
	}
	if strings.EqualFold(strings.TrimSpace(v.Control), "CBR") {
		s.BitrateMode, s.BitrateKbps = "cbr", v.CBR
	} else if strings.EqualFold(strings.TrimSpace(v.Control), "VBR") {
		s.BitrateMode, s.BitrateKbps = "vbr", v.VBRCap
		if s.BitrateKbps == 0 {
			s.BitrateKbps = v.CBR
		}
	}
	return s
}

func ints(opt string) []int {
	var out []int
	for _, f := range strings.Split(opt, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(f)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func atoi(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }

// toOptions reads a capabilities document. Width and height opt lists are
// paired by position. [CẦN KIỂM CHỨNG] the pairing on models that list
// resolutions only as a separate "ResolutionList" element.
func toOptions(d streamCapsDoc) *drivers.StreamOptions {
	v := d.Video
	o := &drivers.StreamOptions{}
	seen := map[string]bool{}
	for _, f := range strings.Split(v.Codec.Opt, ",") {
		if c := streamCodec(f); c != "" && !seen[c] {
			seen[c] = true
			o.Codecs = append(o.Codecs, c)
		}
	}
	if ws, hs := ints(v.Width.Opt), ints(v.Height.Opt); len(ws) > 0 && len(ws) == len(hs) {
		for i := range ws {
			o.Resolutions = append(o.Resolutions, drivers.Size{W: ws[i], H: hs[i]})
		}
	}
	for _, f := range ints(v.FPS.Opt) {
		o.MaxFPS = max(o.MaxFPS, f/100)
	}
	if o.MaxFPS == 0 {
		o.MaxFPS = atoi(v.FPS.Max) / 100
	}
	for _, c := range []capVal{v.CBR, v.VBRCap} {
		if mn := atoi(c.Min); mn > 0 && (o.MinKbps == 0 || mn < o.MinKbps) {
			o.MinKbps = mn
		}
		o.MaxKbps = max(o.MaxKbps, atoi(c.Max))
	}
	o.MaxGOP = atoi(v.GOP.Max)
	if len(o.Codecs) == 0 && len(o.Resolutions) == 0 && o.MaxFPS == 0 && o.MaxKbps == 0 && o.MaxGOP == 0 {
		return nil
	}
	return o
}

func streamPath(channel, kind int) string {
	return "/ISAPI/Streaming/channels/" + strconv.Itoa(channel*100+kind)
}

// Encoding reads /ISAPI/Streaming/channels/{ch}01 and {ch}02 and their
// /capabilities. A missing sub stream leaves Sub empty.
func (Driver) Encoding(ctx context.Context, t drivers.Target, channel int) (drivers.EncodeConfig, error) {
	if channel < 1 || channel > maxChannel {
		return drivers.EncodeConfig{}, drivers.ErrNoChannel
	}
	cl := httpauth.Client(t)
	var ec drivers.EncodeConfig
	for kind := 1; kind <= 2; kind++ {
		var sd streamDoc
		err := getXML(ctx, cl, t, streamPath(channel, kind), &sd)
		if err != nil {
			if kind == 2 && errors.Is(err, drivers.ErrUnsupported) {
				break
			}
			return drivers.EncodeConfig{}, err
		}
		var opts *drivers.StreamOptions
		var caps streamCapsDoc
		if err := getXML(ctx, cl, t, streamPath(channel, kind)+"/capabilities", &caps); err == nil {
			opts = toOptions(caps)
		} else if !errors.Is(err, drivers.ErrUnsupported) {
			return drivers.EncodeConfig{}, err
		}
		if kind == 1 {
			ec.Main, ec.MainOptions = toStream(sd), opts
		} else {
			ec.Sub, ec.SubOptions = toStream(sd), opts
		}
	}
	return ec, nil
}

func streamEdits(s drivers.StreamConfig) ([]edit, error) {
	var e []edit
	add := func(v string, path ...string) { e = append(e, edit{v, append([]string{"Video"}, path...)}) }
	if s.Codec != "" {
		c := isapiCodec(s.Codec)
		if c == "" {
			return nil, fmt.Errorf("hikvision: unknown codec %q", s.Codec)
		}
		add(c, "videoCodecType")
	}
	if s.Width > 0 && s.Height > 0 {
		add(strconv.Itoa(s.Width), "videoResolutionWidth")
		add(strconv.Itoa(s.Height), "videoResolutionHeight")
	}
	if s.FPS > 0 {
		add(strconv.Itoa(s.FPS*100), "maxFrameRate")
	}
	switch strings.ToLower(s.BitrateMode) {
	case "cbr":
		add("CBR", "videoQualityControlType")
		if s.BitrateKbps > 0 {
			add(strconv.Itoa(s.BitrateKbps), "constantBitRate")
		}
	case "vbr":
		add("VBR", "videoQualityControlType")
		if s.BitrateKbps > 0 {
			add(strconv.Itoa(s.BitrateKbps), "vbrUpperCap")
		}
	case "":
	default:
		return nil, fmt.Errorf("hikvision: unknown bitrate mode %q", s.BitrateMode)
	}
	if s.GOP > 0 {
		add(strconv.Itoa(s.GOP), "GovLength")
	}
	return e, nil
}

// SetEncoding writes the main stream and, when the device has one and the
// caller filled it, the sub stream.
// [CẦN KIỂM CHỨNG] with H.264+/H.265+ (smart codec) on, firmware ignores or
// refuses bitrate and GOP; switching codec may also need H264Profile /
// H265Profile, which are kept as the device has them.
func (Driver) SetEncoding(ctx context.Context, t drivers.Target, channel int, c drivers.EncodeConfig) error {
	if channel < 1 || channel > maxChannel {
		return drivers.ErrNoChannel
	}
	cl := httpauth.Client(t)
	for kind, s := range map[int]drivers.StreamConfig{1: c.Main, 2: c.Sub} {
		if kind == 2 && s == (drivers.StreamConfig{}) {
			continue
		}
		edits, err := streamEdits(s)
		if err != nil {
			return err
		}
		p := streamPath(channel, kind)
		doc, err := getRaw(ctx, cl, t, p)
		if err != nil {
			return err
		}
		if doc, err = applyEdits(doc, edits); err != nil {
			return err
		}
		if err := putDoc(ctx, cl, t, p, doc); err != nil {
			return err
		}
	}
	return nil
}

// ---- password and reboot ----

// ChangePassword finds the id of t.Creds.Username in /ISAPI/Security/users
// and PUTs that User element back to /ISAPI/Security/users/{id} with
// <password> (new) and <loginPassword> (current), which newer firmware
// requires to change the logged-in user's own password.
// [CẦN KIỂM CHỨNG] older firmware that does not know loginPassword is
// expected to ignore it; a firmware refusing it would answer statusCode 6.
func (Driver) ChangePassword(ctx context.Context, t drivers.Target, newPassword string) error {
	if newPassword == "" {
		return errors.New("hikvision: empty password")
	}
	cl := httpauth.Client(t)
	doc, err := getRaw(ctx, cl, t, isapiUsers)
	if err != nil {
		return err
	}
	var body []byte
	id := ""
	_, err = editChildren(doc, "User", func(block []byte) ([]byte, error) {
		var u struct {
			ID   string `xml:"id"`
			Name string `xml:"userName"`
		}
		if xml.Unmarshal(block, &u) != nil || id != "" || strings.TrimSpace(u.Name) != t.Creds.Username {
			return block, nil
		}
		id = strings.TrimSpace(u.ID)
		b, err := applyEdits(block, []edit{
			{newPassword, []string{"password"}},
			{t.Creds.Password, []string{"loginPassword"}},
		})
		body = b
		return block, err
	})
	if err != nil {
		return err
	}
	if id == "" || strings.ContainsAny(id, "/?#") {
		return fmt.Errorf("hikvision: user not found in %s", isapiUsers)
	}
	return putDoc(ctx, cl, t, isapiUsers+"/"+id, withRootAttrs(doc, body))
}

// Reboot sends PUT /ISAPI/System/reboot.
func (Driver) Reboot(ctx context.Context, t drivers.Target) error {
	return putDoc(ctx, httpauth.Client(t), t, isapiReboot, nil)
}

// ---- HTTP helpers ----

func getRaw(ctx context.Context, c *http.Client, t drivers.Target, path string) ([]byte, error) {
	r, err := httpauth.Get(ctx, c, httpauth.BaseURL(t, 80)+path)
	if err != nil {
		return nil, err
	}
	if err := check(r); err != nil {
		return nil, err
	}
	return r.Body, nil
}

// putDoc PUTs body and checks both the HTTP status and the ResponseStatus.
// statusCode 7 (Reboot Required) is success: the value is saved.
func putDoc(ctx context.Context, c *http.Client, t drivers.Target, path string, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, httpauth.BaseURL(t, 80)+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/xml")
	}
	r, err := httpauth.Do(c, req)
	if err != nil {
		return err
	}
	var rs responseStatus
	parsed := xml.Unmarshal(r.Body, &rs) == nil && rs.XMLName.Local == "ResponseStatus"
	if parsed && strings.EqualFold(rs.SubStatusCode, "notSupport") {
		return drivers.ErrUnsupported
	}
	if r.Status == http.StatusBadRequest && parsed {
		return fmt.Errorf("hikvision: %s refused: %s (%s)", path, strings.TrimSpace(rs.StatusString), strings.TrimSpace(rs.SubStatusCode))
	}
	if err := check(r); err != nil {
		return err
	}
	if parsed && rs.StatusCode != 0 && rs.StatusCode != 1 && rs.StatusCode != 7 {
		return fmt.Errorf("hikvision: %s refused: status %d %s (%s)", path, rs.StatusCode, strings.TrimSpace(rs.StatusString), strings.TrimSpace(rs.SubStatusCode))
	}
	return nil
}

// ---- XML editing that keeps unknown elements ----

// span is one element in a document: open is "<" of its start tag, inner
// the first byte after the start tag, close "<" of its end tag, end the first
// byte after it. A self-closing element has inner == close == end.
type span struct{ open, inner, close, end int }

func (s span) selfClosing(doc []byte) bool {
	return s.inner == s.end && s.inner >= 2 && string(doc[s.inner-2:s.inner]) == "/>"
}

// findPath finds the first element at path below the root (by local names;
// an empty path is the root).
func findPath(doc []byte, path ...string) (span, bool) {
	var found span
	ok := false
	walk(doc, func(stack []string, s span) bool {
		if len(stack) == len(path)+1 && equalNames(stack[1:], path) {
			found, ok = s, true
			return false
		}
		return true
	})
	return found, ok
}

// walk calls f for every element when its end tag is read, with the names
// from the root down to it. f returns false to stop.
func walk(doc []byte, f func(stack []string, s span) bool) {
	d := xml.NewDecoder(bytes.NewReader(doc))
	var names []string
	var spans []span
	for {
		before := int(d.InputOffset())
		tok, err := d.Token()
		if err != nil {
			return
		}
		switch e := tok.(type) {
		case xml.StartElement:
			names = append(names, e.Name.Local)
			spans = append(spans, span{open: before, inner: int(d.InputOffset())})
		case xml.EndElement:
			n := len(names) - 1
			s := spans[n]
			s.close, s.end = before, int(d.InputOffset())
			if !f(names, s) {
				return
			}
			names, spans = names[:n], spans[:n]
		}
	}
}

func equalNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func escape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func splice(doc []byte, from, to int, s string) []byte {
	out := make([]byte, 0, len(doc)+len(s))
	out = append(out, doc[:from]...)
	out = append(out, s...)
	return append(out, doc[to:]...)
}

// setText sets the text of the element at path, creating it (and missing
// parents) at the end of its nearest existing ancestor.
// [CẦN KIỂM CHỨNG] strict firmware that validates element order: created
// elements go last in their parent.
func setText(doc []byte, value string, path ...string) ([]byte, error) {
	v := escape(value)
	if s, ok := findPath(doc, path...); ok {
		if s.selfClosing(doc) {
			name := path[len(path)-1]
			return splice(doc, s.open, s.end, "<"+name+">"+v+"</"+name+">"), nil
		}
		return splice(doc, s.inner, s.close, v), nil
	}
	for k := len(path) - 1; k >= 0; k-- {
		parent, ok := findPath(doc, path[:k]...)
		if !ok {
			continue
		}
		nested := v
		for i := len(path) - 1; i >= k; i-- {
			nested = "<" + path[i] + ">" + nested + "</" + path[i] + ">"
		}
		if parent.selfClosing(doc) {
			if k == 0 {
				break
			}
			name := path[k-1]
			return splice(doc, parent.open, parent.end, "<"+name+">"+nested+"</"+name+">"), nil
		}
		return splice(doc, parent.close, parent.close, nested), nil
	}
	return nil, errors.New("hikvision: cannot edit XML document")
}

type edit struct {
	value string
	path  []string
}

func applyEdits(doc []byte, edits []edit) ([]byte, error) {
	var err error
	for _, e := range edits {
		if doc, err = setText(doc, e.value, e.path...); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

// editChildren rewrites each child of the root named name with f.
func editChildren(doc []byte, name string, f func(block []byte) ([]byte, error)) ([]byte, error) {
	var blocks []span
	walk(doc, func(stack []string, s span) bool {
		if len(stack) == 2 && stack[1] == name {
			blocks = append(blocks, s)
		}
		return true
	})
	for i := len(blocks) - 1; i >= 0; i-- {
		s := blocks[i]
		nb, err := f(doc[s.open:s.end:s.end])
		if err != nil {
			return nil, err
		}
		doc = splice(doc, s.open, s.end, string(nb))
	}
	return doc, nil
}

var attrsRe = regexp.MustCompile(`^<[^\s>/]+([^>]*?)/?>$`)

// withRootAttrs gives a block cut out of a list the root's attributes
// (version and the ISAPI namespace) when it has none of its own.
func withRootAttrs(doc, block []byte) []byte {
	root, ok := findPath(doc)
	if !ok {
		return block
	}
	m := attrsRe.FindSubmatch(doc[root.open:root.inner])
	if m == nil || len(bytes.TrimSpace(m[1])) == 0 {
		return block
	}
	b, ok := findPath(block)
	if !ok {
		return block
	}
	if bm := attrsRe.FindSubmatch(block[b.open:b.inner]); bm == nil || len(bytes.TrimSpace(bm[1])) > 0 {
		return block
	}
	end := b.inner - 1
	if block[end-1] == '/' {
		end--
	}
	return splice(block, end, end, " "+string(bytes.TrimSpace(m[1])))
}
