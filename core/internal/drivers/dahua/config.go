package dahua

// Device configuration over configManager.cgi.
//
// Sources for the key names (see also core/testdata/dahua/README.md):
//   - Dahua HTTP API for IPC & SD v1.40 (2014) and HTTP API V3.35 (2023):
//     configManager.cgi getConfig/setConfig, magicBox.cgi reboot,
//     userManager.cgi modifyPassword, encode.cgi getConfigCaps.
//   - python-amcrest (src/amcrest/{network,system,user_management,video}.py):
//     NTP.Address/Enable/Port/TimeZone/UpdatePeriod, modifyPassword
//     name/pwd/pwdOld, encode.cgi?action=getConfigCaps&channel=N.
//   - NOC project Dahua.DH.get_interfaces: table.Network.DefaultInterface
//     names the interface; Network.<if>.{IPAddress,SubnetMask,MTU,PhysicalAddress}.
//   - Field scripts that write Network.eth0.*, General.MachineName,
//     Locales.DSTEnable, NTP.* and Encode[n].{Main,Extra}Format[0].Video.*
//     (BitRateControl=CBR|VBR, GOP) and call magicBox.cgi?action=reboot.
//
// Every write is one setConfig request with all the keys of one table, so a
// change of address does not leave the device half configured. The device
// answers "OK", or "Error" when it refuses a key or a value.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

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

// kv is one setConfig key and value, kept in order.
type kv struct{ k, v string }

// getTable reads configManager.cgi?action=getConfig&name=<name>. A device
// that does not know the table answers 400 "Error" (ErrUnsupported from
// check); one that answers without any table.<name> key is treated the same.
func getTable(ctx context.Context, c *http.Client, t drivers.Target, name string) (map[string]string, error) {
	m, err := getKV(ctx, c, t, "/cgi-bin/configManager.cgi?action=getConfig&name="+name)
	if err != nil {
		return nil, err
	}
	prefix := "table." + name
	for k := range m {
		if strings.HasPrefix(k, prefix) {
			return m, nil
		}
	}
	return nil, drivers.ErrUnsupported
}

// cgiEscape escapes a value for a Dahua query: like url.QueryEscape but with
// a space as %20 (the API's examples; '+' would be taken literally by some
// firmware). [CẦN KIỂM CHỨNG] firmware that decodes '+' as a space.
func cgiEscape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// cgiKey escapes a key but keeps the brackets of "DnsServers[0]" literal,
// as every published client sends them.
func cgiKey(s string) string {
	e := cgiEscape(s)
	return strings.NewReplacer("%5B", "[", "%5D", "]").Replace(e)
}

// cgiCall runs a write action whose success answer is "OK".
func cgiCall(ctx context.Context, t drivers.Target, path string, params []kv, what string) error {
	var b strings.Builder
	b.WriteString(path)
	for i, p := range params {
		if i == 0 {
			b.WriteByte('?')
		} else {
			b.WriteByte('&')
		}
		b.WriteString(cgiKey(p.k))
		b.WriteByte('=')
		b.WriteString(cgiEscape(p.v))
	}
	r, err := httpauth.Get(ctx, httpauth.Client(t), httpauth.BaseURL(t, 80)+b.String())
	if err != nil {
		return err
	}
	if err := check(r); err != nil {
		if errors.Is(err, drivers.ErrUnsupported) {
			// 400 or an "Error" body: the device refused a key or a value.
			return fmt.Errorf("dahua: device refused %s", what)
		}
		return err
	}
	if !strings.HasPrefix(strings.TrimSpace(string(r.Body)), "OK") {
		return fmt.Errorf("dahua: device did not accept %s", what)
	}
	return nil
}

// setConfig writes keys with configManager.cgi?action=setConfig&k=v&...
func setConfig(ctx context.Context, t drivers.Target, what string, pairs []kv) error {
	if len(pairs) == 0 {
		return nil
	}
	return cgiCall(ctx, t, "/cgi-bin/configManager.cgi", append([]kv{{"action", "setConfig"}}, pairs...), what)
}

func atoi(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }

// ---- Network ----

// netIface returns the interface DefaultInterface names; eth0 when the
// device does not say.
func netIface(m map[string]string) string {
	if v := strings.TrimSpace(m["table.Network.DefaultInterface"]); v != "" {
		return v
	}
	return "eth0"
}

// Network implements drivers.NetworkConfigurer: getConfig&name=Network,
// fields of Network.<DefaultInterface>.
func (Driver) Network(ctx context.Context, t drivers.Target) (drivers.NetConfig, error) {
	m, err := getTable(ctx, httpauth.Client(t), t, "Network")
	if err != nil {
		return drivers.NetConfig{}, err
	}
	p := "table.Network." + netIface(m) + "."
	if _, ok := m[p+"IPAddress"]; !ok {
		return drivers.NetConfig{}, drivers.ErrUnsupported
	}
	return drivers.NetConfig{
		DHCP:    isTrue(m[p+"DhcpEnable"]),
		Address: m[p+"IPAddress"],
		Mask:    m[p+"SubnetMask"],
		Gateway: m[p+"DefaultGateway"],
		DNS1:    m[p+"DnsServers[0]"],
		DNS2:    m[p+"DnsServers[1]"],
		MAC:     m[p+"PhysicalAddress"],
		MTU:     atoi(m[p+"MTU"]),
	}, nil
}

// SetNetwork writes DhcpEnable, the static address (when DHCP is off) and
// the DNS servers in one setConfig. The device moves to the new address
// at once or after a few seconds; the answer may be lost when it does.
// [CẦN KIỂM CHỨNG] the v1.40 examples spell the write key "NetWork."; reads
// and field scripts use "Network.", which is what is sent here.
func (Driver) SetNetwork(ctx context.Context, t drivers.Target, c drivers.NetConfig) error {
	m, err := getTable(ctx, httpauth.Client(t), t, "Network")
	if err != nil {
		return err
	}
	p := "Network." + netIface(m) + "."
	pairs := []kv{{p + "DhcpEnable", strconv.FormatBool(c.DHCP)}}
	if !c.DHCP {
		if !isIPv4(c.Address) || !isIPv4(c.Mask) {
			return fmt.Errorf("dahua: a static address needs an IPv4 address and mask")
		}
		if c.Gateway != "" && !isIPv4(c.Gateway) {
			return fmt.Errorf("dahua: gateway %q is not an IPv4 address", c.Gateway)
		}
		pairs = append(pairs, kv{p + "IPAddress", c.Address}, kv{p + "SubnetMask", c.Mask})
		if c.Gateway != "" {
			pairs = append(pairs, kv{p + "DefaultGateway", c.Gateway})
		}
	}
	for i, d := range []string{c.DNS1, c.DNS2} {
		if d == "" {
			continue
		}
		if !isIPv4(d) {
			return fmt.Errorf("dahua: DNS %q is not an IPv4 address", d)
		}
		pairs = append(pairs, kv{p + "DnsServers[" + strconv.Itoa(i) + "]", d})
	}
	return setConfig(ctx, t, "network settings", pairs)
}

func isIPv4(s string) bool {
	ip := net.ParseIP(strings.TrimSpace(s))
	return ip != nil && ip.To4() != nil
}

// ---- Ports ----

// portKey is where one port lives: the table to read and the key in it.
type portKey struct{ table, key string }

// portKeys lists, per field, the places a port may be, first match wins.
// RTSP.Port is documented (v1.40 5.9.1). The others are
// [CẦN KIỂM CHỨNG]: the public HTTP API documents no HTTP-port table; the
// names follow Dahua's config export ("DVRIP" TCPPort 37777, "Web" Port 80,
// "Https" Port 443) with older "Network.TCPPort/HttpPort/HttpsPort" as a
// fallback. Only a key the device reports is ever written, so a wrong guess
// reads as "not reported" (0) instead of writing a bogus key.
// Network.SSLPort / DVRIP.SSLPort is the SDK's own SSL port (37779), not
// HTTPS, and is not used.
var portKeys = map[string][]portKey{
	"sdk":   {{"DVRIP", "TCPPort"}, {"Network", "TCPPort"}},
	"http":  {{"Web", "Port"}, {"Network", "HttpPort"}},
	"https": {{"Https", "Port"}, {"Network", "HttpsPort"}},
	"rtsp":  {{"RTSP", "Port"}},
}

// portTables is the read order; it is also the write order, with Web last
// because the HTTP port is the one this request travels on.
var portTables = []string{"RTSP", "DVRIP", "Network", "Https", "Web"}

// readPorts returns the port of each field that is reported and the key it
// was found under.
func readPorts(ctx context.Context, t drivers.Target) (map[string]int, map[string]portKey, error) {
	c := httpauth.Client(t)
	tables := map[string]map[string]string{}
	for _, name := range portTables {
		m, err := getTable(ctx, c, t, name)
		if errors.Is(err, drivers.ErrUnsupported) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		tables[name] = m
	}
	vals, where := map[string]int{}, map[string]portKey{}
	for field, cands := range portKeys {
		for _, pk := range cands {
			v, ok := tables[pk.table]["table."+pk.table+"."+pk.key]
			if n := atoi(v); ok && n > 0 {
				vals[field], where[field] = n, pk
				break
			}
		}
	}
	if len(vals) == 0 {
		return nil, nil, drivers.ErrUnsupported
	}
	return vals, where, nil
}

// Ports implements drivers.PortConfigurer.
func (Driver) Ports(ctx context.Context, t drivers.Target) (drivers.PortConfig, error) {
	v, _, err := readPorts(ctx, t)
	if err != nil {
		return drivers.PortConfig{}, err
	}
	return drivers.PortConfig{HTTP: v["http"], HTTPS: v["https"], RTSP: v["rtsp"], SDK: v["sdk"]}, nil
}

// SetPorts writes each non-zero port the device reports, one setConfig per
// table, the HTTP port last. Dahua recorders apply port changes after a
// restart (the device restarts on its own on most firmware).
// [CẦN KIỂM CHỨNG] which models restart by themselves.
func (Driver) SetPorts(ctx context.Context, t drivers.Target, c drivers.PortConfig) error {
	want := map[string]int{"http": c.HTTP, "https": c.HTTPS, "rtsp": c.RTSP, "sdk": c.SDK}
	for f, p := range want {
		if p < 0 || p > 65535 {
			return fmt.Errorf("dahua: %s port %d out of range", f, p)
		}
	}
	_, where, err := readPorts(ctx, t)
	if err != nil {
		return err
	}
	byTable := map[string][]kv{}
	for _, f := range []string{"rtsp", "sdk", "https", "http"} {
		pk, ok := where[f]
		if !ok || want[f] == 0 {
			continue
		}
		byTable[pk.table] = append(byTable[pk.table], kv{pk.table + "." + pk.key, strconv.Itoa(want[f])})
	}
	for _, name := range portTables {
		if err := setConfig(ctx, t, "ports", byTable[name]); err != nil {
			return err
		}
	}
	return nil
}

// ---- Name ----

// DeviceName implements drivers.NameConfigurer: General.MachineName.
func (Driver) DeviceName(ctx context.Context, t drivers.Target) (string, error) {
	m, err := getTable(ctx, httpauth.Client(t), t, "General")
	if err != nil {
		return "", err
	}
	v, ok := m["table.General.MachineName"]
	if !ok {
		return "", drivers.ErrUnsupported
	}
	return v, nil
}

// SetDeviceName writes General.MachineName. [CẦN KIỂM CHỨNG] the length
// limit and characters the firmware accepts (the web UI allows letters,
// digits, '-' and '_'); the device answers "Error" to a name it refuses.
func (Driver) SetDeviceName(ctx context.Context, t drivers.Target, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("dahua: empty device name")
	}
	return setConfig(ctx, t, "device name", []kv{{"General.MachineName", name}})
}

// ---- Channel title ----

// ChannelTitle implements drivers.ChannelTitler: ChannelTitle[n-1].Name.
func (Driver) ChannelTitle(ctx context.Context, t drivers.Target, channel int) (string, error) {
	if channel < 1 || channel > maxChannel {
		return "", drivers.ErrNoChannel
	}
	m, err := getTable(ctx, httpauth.Client(t), t, "ChannelTitle")
	if err != nil {
		return "", err
	}
	v, ok := m["table.ChannelTitle["+strconv.Itoa(channel-1)+"].Name"]
	if !ok {
		return "", drivers.ErrNoChannel
	}
	return v, nil
}

// SetChannelTitle writes ChannelTitle[n-1].Name. On a recorder the title is
// the recorder's own; [CẦN KIỂM CHỨNG] whether it is pushed to the camera's
// OSD as well.
func (d Driver) SetChannelTitle(ctx context.Context, t drivers.Target, channel int, title string) error {
	if _, err := d.ChannelTitle(ctx, t, channel); err != nil {
		return err
	}
	return setConfig(ctx, t, "channel title", []kv{{"ChannelTitle[" + strconv.Itoa(channel-1) + "].Name", title}})
}

// ---- Time ----

// dahuaZones is Dahua's NTP.TimeZone table: index -> UTC offset in minutes.
// Indexes 0-32 are confirmed by an open-source deployment that writes them
// (SmartYard-Server hw/ip/camera/dahua/dahua.php) and by the web UI list
// (GMT+00:00 .. GMT+13:00, then GMT-01:00 .. GMT-12:00). Vietnam (UTC+7) is 12.
var dahuaZones = []int{
	0, 60, 120, 180, 210, 240, 270, 300, 330, 345, // 0-9: +00:00 .. +05:45
	360, 390, 420, 480, 540, 570, 600, 660, 720, 780, // 10-19: +06:00 .. +13:00
	-60, -120, -180, -210, -240, -300, -360, -420, -480, -540, // 20-29: -01:00 .. -09:00
	-600, -660, -720, // 30-32: -10:00 .. -12:00
}

// dahuaZonesExtra are later additions of the NetSDK zone enum:
// [CẦN KIỂM CHỨNG] from memory of the SDK header, not from a document. They
// are used only to read; SetTimeConfig never writes them.
var dahuaZonesExtra = map[int]int{
	33: -270, // GMT-04:30
	34: 630,  // GMT+10:30
	35: 840,  // GMT+14:00
	36: -570, // GMT-09:30
	37: 510,  // GMT+08:30
	38: 525,  // GMT+08:45
	39: 765,  // GMT+12:45
}

// zoneOffset maps a TimeZone index to seconds east of UTC.
func zoneOffset(idx int) (int, bool) {
	if idx >= 0 && idx < len(dahuaZones) {
		return dahuaZones[idx] * 60, true
	}
	if m, ok := dahuaZonesExtra[idx]; ok {
		return m * 60, true
	}
	return 0, false
}

// zoneIndex maps seconds east of UTC to a confirmed TimeZone index.
func zoneIndex(offsetSec int) (int, bool) {
	if offsetSec%60 != 0 {
		return 0, false
	}
	for i, m := range dahuaZones {
		if m*60 == offsetSec {
			return i, true
		}
	}
	return 0, false
}

// TimeConfig implements drivers.TimeConfigurer: getConfig&name=NTP and,
// when present, Locales.DSTEnable. NTP.UpdatePeriod is in minutes.
// [CẦN KIỂM CHỨNG] the unit on recorders (python-amcrest and field scripts
// treat it as minutes). Newer firmware also has NTP.TimeZoneDesc (a city
// name); it is left alone.
func (Driver) TimeConfig(ctx context.Context, t drivers.Target) (drivers.TimeConfig, error) {
	c := httpauth.Client(t)
	m, err := getTable(ctx, c, t, "NTP")
	if err != nil {
		return drivers.TimeConfig{}, err
	}
	tc := drivers.TimeConfig{
		NTPEnabled:     isTrue(m["table.NTP.Enable"]),
		NTPServer:      m["table.NTP.Address"],
		NTPPort:        atoi(m["table.NTP.Port"]),
		NTPIntervalMin: atoi(m["table.NTP.UpdatePeriod"]),
	}
	if v, ok := m["table.NTP.TimeZone"]; ok {
		if idx, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			tc.OffsetSec, tc.HasOffset = zoneOffset(idx)
		}
	}
	loc, err := getTable(ctx, c, t, "Locales")
	switch {
	case err == nil:
		if v, ok := loc["table.Locales.DSTEnable"]; ok {
			tc.DST, tc.HasDST = isTrue(v), true
		}
	case !errors.Is(err, drivers.ErrUnsupported):
		return drivers.TimeConfig{}, err
	}
	return tc, nil
}

// SetTimeConfig writes NTP.* in one setConfig, then Locales.DSTEnable when
// the device has it. The DST start/end rules are left as the device has
// them. A zone offset outside the confirmed table is refused.
func (Driver) SetTimeConfig(ctx context.Context, t drivers.Target, c drivers.TimeConfig) error {
	pairs := []kv{{"NTP.Enable", strconv.FormatBool(c.NTPEnabled)}}
	if c.NTPServer != "" {
		pairs = append(pairs, kv{"NTP.Address", c.NTPServer})
	}
	if c.NTPPort > 0 {
		if c.NTPPort > 65535 {
			return fmt.Errorf("dahua: NTP port %d out of range", c.NTPPort)
		}
		pairs = append(pairs, kv{"NTP.Port", strconv.Itoa(c.NTPPort)})
	}
	if c.NTPIntervalMin > 0 {
		pairs = append(pairs, kv{"NTP.UpdatePeriod", strconv.Itoa(c.NTPIntervalMin)})
	}
	if c.HasOffset {
		idx, ok := zoneIndex(c.OffsetSec)
		if !ok {
			return fmt.Errorf("dahua: the device has no time zone for UTC offset %+d s", c.OffsetSec)
		}
		pairs = append(pairs, kv{"NTP.TimeZone", strconv.Itoa(idx)})
	}
	if err := setConfig(ctx, t, "time settings", pairs); err != nil {
		return err
	}
	if c.HasDST {
		return setConfig(ctx, t, "daylight saving", []kv{{"Locales.DSTEnable", strconv.FormatBool(c.DST)}})
	}
	return nil
}

// ---- Encoder ----

// Stream sections of Encode[n]: MainFormat[0] is the main (regular
// recording) stream, ExtraFormat[0] the first sub stream.
const (
	mainFmt  = "MainFormat[0]"
	extraFmt = "ExtraFormat[0]"
)

func encCodec(s string) string {
	if c := codec(s); c != "" {
		return c
	}
	if u := strings.ToUpper(s); strings.Contains(u, "MJPG") || strings.Contains(u, "MJPEG") {
		return "mjpeg"
	}
	return ""
}

// compression maps our codec to Dahua's Compression value.
func compression(codec string) (string, bool) {
	switch codec {
	case "h264":
		return "H.264", true
	case "h265":
		return "H.265", true
	case "mjpeg":
		return "MJPG", true
	}
	return "", false
}

func readStream(m map[string]string, p string) drivers.StreamConfig {
	return drivers.StreamConfig{
		Codec:       encCodec(m[p+"Compression"]),
		Width:       atoi(m[p+"Width"]),
		Height:      atoi(m[p+"Height"]),
		FPS:         int(parseFloat(m[p+"FPS"])),
		BitrateKbps: atoi(m[p+"BitRate"]),
		BitrateMode: strings.ToLower(strings.TrimSpace(m[p+"BitRateControl"])),
		GOP:         atoi(m[p+"GOP"]),
	}
}

func parseFloat(s string) float64 { f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64); return f }

// encodeTable reads Encode and checks the channel has a main stream.
func encodeTable(ctx context.Context, c *http.Client, t drivers.Target, channel int) (map[string]string, error) {
	if channel < 1 || channel > maxChannel {
		return nil, drivers.ErrNoChannel
	}
	m, err := getTable(ctx, c, t, "Encode")
	if err != nil {
		return nil, err
	}
	if _, ok := m[encPrefix(channel, mainFmt)+"Compression"]; !ok {
		return nil, drivers.ErrNoChannel
	}
	return m, nil
}

func encPrefix(channel int, section string) string {
	return "table.Encode[" + strconv.Itoa(channel-1) + "]." + section + ".Video."
}

// Encoding implements drivers.Encoder: getConfig&name=Encode, then
// encode.cgi?action=getConfigCaps&channel=N for the options when the device
// has it.
func (Driver) Encoding(ctx context.Context, t drivers.Target, channel int) (drivers.EncodeConfig, error) {
	c := httpauth.Client(t)
	m, err := encodeTable(ctx, c, t, channel)
	if err != nil {
		return drivers.EncodeConfig{}, err
	}
	ec := drivers.EncodeConfig{
		Main: readStream(m, encPrefix(channel, mainFmt)),
		Sub:  readStream(m, encPrefix(channel, extraFmt)),
	}
	// [CẦN KIỂM CHỨNG] the channel base of getConfigCaps: v1.40 and
	// python-amcrest use channel=1 for the first channel.
	caps, err := getKV(ctx, c, t, "/cgi-bin/encode.cgi?action=getConfigCaps&channel="+strconv.Itoa(channel))
	switch {
	case err == nil:
		ec.MainOptions = streamOptions(caps, mainFmt)
		ec.SubOptions = streamOptions(caps, extraFmt)
	case !errors.Is(err, drivers.ErrUnsupported):
		return drivers.EncodeConfig{}, err
	}
	return ec, nil
}

// streamOptions reads caps[.N].<section>.Video.{CompressionTypes,
// ResolutionTypes,FPSMax,BitRateOptions,GOPMax}. Shape per the HTTP API
// getConfigCaps example; [CẦN KIỂM CHỨNG] GOPMax and the "caps[N]." prefix
// on recorders. nil when nothing is reported.
func streamOptions(caps map[string]string, section string) *drivers.StreamOptions {
	field := func(name string) string {
		want := section + ".Video." + name
		for k, v := range caps {
			if strings.HasPrefix(k, "caps") && strings.HasSuffix(k, "."+want) {
				return v
			}
		}
		return ""
	}
	o := &drivers.StreamOptions{}
	seen := map[string]bool{}
	for _, s := range splitList(field("CompressionTypes")) {
		if c := encCodec(s); c != "" && !seen[c] {
			seen[c] = true
			o.Codecs = append(o.Codecs, c)
		}
	}
	seenSize := map[drivers.Size]bool{}
	for _, s := range splitList(field("ResolutionTypes")) {
		if sz, ok := resolution(s); ok && !seenSize[sz] {
			seenSize[sz] = true
			o.Resolutions = append(o.Resolutions, sz)
		}
	}
	sort.SliceStable(o.Resolutions, func(i, j int) bool {
		return o.Resolutions[i].W*o.Resolutions[i].H > o.Resolutions[j].W*o.Resolutions[j].H
	})
	o.MaxFPS = int(parseFloat(field("FPSMax")))
	if br := splitList(field("BitRateOptions")); len(br) == 2 {
		o.MinKbps, o.MaxKbps = atoi(br[0]), atoi(br[1])
	}
	o.MaxGOP = atoi(field("GOPMax"))
	if len(o.Codecs) == 0 && len(o.Resolutions) == 0 && o.MaxFPS == 0 && o.MaxKbps == 0 && o.MaxGOP == 0 {
		return nil
	}
	return o
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// namedResolutions are Dahua's resolution names (PAL sizes for D1/CIF/960H,
// the standard in Vietnam). [CẦN KIỂM CHỨNG] the exact list per firmware;
// "WxH" values are parsed directly and unknown names are skipped.
var namedResolutions = map[string][2]int{
	"QCIF": {176, 144}, "CIF": {352, 288}, "HD1": {704, 288}, "D1": {704, 576},
	"960H": {960, 576}, "QVGA": {320, 240}, "VGA": {640, 480}, "SVGA": {800, 600},
	"XVGA": {1024, 768}, "720P": {1280, 720}, "1_3M": {1280, 960}, "1.3M": {1280, 960},
	"SXGA": {1280, 1024}, "UXGA": {1600, 1200}, "1080P": {1920, 1080}, "3M": {2048, 1536},
	"1440P": {2560, 1440}, "4M": {2688, 1520}, "5M": {2592, 1944}, "6M": {3072, 2048},
	"8M": {3840, 2160}, "4K": {3840, 2160}, "2160P": {3840, 2160},
}

func resolution(s string) (drivers.Size, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if sz, ok := namedResolutions[s]; ok {
		return drivers.Size{W: sz[0], H: sz[1]}, true
	}
	w, h, ok := strings.Cut(s, "X")
	if !ok {
		w, h, ok = strings.Cut(s, "*")
	}
	if ok && atoi(w) > 0 && atoi(h) > 0 {
		return drivers.Size{W: atoi(w), H: atoi(h)}, true
	}
	return drivers.Size{}, false
}

// writeStream adds the setConfig keys of one stream: non-zero fields only.
// Compression is written only when the codec changes, so a device set to
// "H.264H" (high profile) keeps its value when the user leaves H.264.
func writeStream(cur map[string]string, channel int, section string, s drivers.StreamConfig) ([]kv, error) {
	read := encPrefix(channel, section)
	w := "Encode[" + strconv.Itoa(channel-1) + "]." + section + ".Video."
	var out []kv
	if s.Codec != "" && s.Codec != encCodec(cur[read+"Compression"]) {
		v, ok := compression(s.Codec)
		if !ok {
			return nil, fmt.Errorf("dahua: unknown codec %q", s.Codec)
		}
		out = append(out, kv{w + "Compression", v})
	}
	add := func(k string, n int) {
		if n > 0 {
			out = append(out, kv{w + k, strconv.Itoa(n)})
		}
	}
	add("Width", s.Width)
	add("Height", s.Height)
	add("FPS", s.FPS)
	add("BitRate", s.BitrateKbps)
	switch s.BitrateMode {
	case "":
	case "cbr", "vbr":
		out = append(out, kv{w + "BitRateControl", strings.ToUpper(s.BitrateMode)})
	default:
		return nil, fmt.Errorf("dahua: unknown bitrate mode %q", s.BitrateMode)
	}
	add("GOP", s.GOP)
	return out, nil
}

// SetEncoding writes the main and sub stream of a channel in one setConfig.
// A recorder passes the change on to its camera; [CẦN KIỂM CHỨNG] the delay
// and whether every camera brand behind a recorder accepts it. A sub stream
// that the device does not have is not written.
func (Driver) SetEncoding(ctx context.Context, t drivers.Target, channel int, c drivers.EncodeConfig) error {
	cur, err := encodeTable(ctx, httpauth.Client(t), t, channel)
	if err != nil {
		return err
	}
	pairs, err := writeStream(cur, channel, mainFmt, c.Main)
	if err != nil {
		return err
	}
	if _, ok := cur[encPrefix(channel, extraFmt)+"Compression"]; ok {
		sub, err := writeStream(cur, channel, extraFmt, c.Sub)
		if err != nil {
			return err
		}
		pairs = append(pairs, sub...)
	}
	return setConfig(ctx, t, "encoder settings", pairs)
}

// ---- Password, reboot ----

// ChangePassword implements drivers.PasswordChanger:
// userManager.cgi?action=modifyPassword&name=<user>&pwd=<new>&pwdOld=<old>.
// The device answers "Error" when the new password breaks its rules.
// [CẦN KIỂM CHỨNG] firmware that refuses this call for the admin account
// (newer ones want the RPC2 encrypted variant); the error then says so.
func (Driver) ChangePassword(ctx context.Context, t drivers.Target, newPassword string) error {
	if newPassword == "" {
		return fmt.Errorf("dahua: empty password")
	}
	return cgiCall(ctx, t, "/cgi-bin/userManager.cgi", []kv{
		{"action", "modifyPassword"},
		{"name", t.Creds.Username},
		{"pwd", newPassword},
		{"pwdOld", t.Creds.Password},
	}, "the new password")
}

// Reboot implements drivers.Rebooter: magicBox.cgi?action=reboot. The device
// answers "OK" and restarts (about 1-2 minutes for a recorder).
func (Driver) Reboot(ctx context.Context, t drivers.Target) error {
	return cgiCall(ctx, t, "/cgi-bin/magicBox.cgi", []kv{{"action", "reboot"}}, "reboot")
}
