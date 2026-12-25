package devtools

import (
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// Checks on a device configuration before it is written. Messages are English keys for the UI's
// t(); params fill their {placeholders}. ui/src/lib/device-config.ts has the
// same rules so the UI can flag a value while it is typed.

// Issue is one problem with a value. Errors block the write; warnings
// need the user to confirm (set with force).
type Issue struct {
	Field   string            `json:"field"`
	Message string            `json:"message"`
	Params  map[string]string `json:"params,omitempty"`
}

// Check is the result of checking a section.
type Check struct {
	OK       bool    `json:"ok"`
	Errors   []Issue `json:"errors"`
	Warnings []Issue `json:"warnings"`
}

// Blocked reports whether a write must wait: the check failed, or it has
// warnings the user has not accepted.
func (c Check) Blocked(force bool) bool {
	return !c.OK || (len(c.Warnings) > 0 && !force)
}

func (c *Check) err(field, msg string, kv ...string) {
	c.Errors = append(c.Errors, Issue{Field: field, Message: msg, Params: params(kv)})
}

func (c *Check) warn(field, msg string, kv ...string) {
	c.Warnings = append(c.Warnings, Issue{Field: field, Message: msg, Params: params(kv)})
}

func params(kv []string) map[string]string {
	if len(kv) == 0 {
		return nil
	}
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func (c *Check) done() Check {
	if c.Errors == nil {
		c.Errors = []Issue{}
	}
	if c.Warnings == nil {
		c.Warnings = []Issue{}
	}
	c.OK = len(c.Errors) == 0
	return *c
}

// IPv4 parses a dotted IPv4 address, ignoring spaces around it.
func IPv4(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(strings.TrimSpace(s))
	if err != nil || !a.Is4() {
		return netip.Addr{}, false
	}
	return a, true
}

// maskBits returns the prefix length of a contiguous IPv4 mask.
func maskBits(s string) (int, bool) {
	a, ok := IPv4(s)
	if !ok {
		return 0, false
	}
	b := a.As4()
	m := binary.BigEndian.Uint32(b[:])
	ones, size := net.IPMask(b[:]).Size()
	if size == 0 || ones == 0 || ones > 30 || m == 0 {
		return 0, false
	}
	return ones, true
}

// NetEnv is what the network check knows besides the values: the other
// devices' hosts, this computer's IPv4 networks, and whether an address
// already answers on the LAN.
type NetEnv struct {
	OtherHosts []string
	LocalNets  []netip.Prefix
	InUse      func(addr string) bool
}

// CheckNetwork checks a new network configuration against the old one.
func CheckNetwork(old, n drivers.NetConfig, env NetEnv) Check {
	var c Check
	if !n.DHCP {
		addr, okA := IPv4(n.Address)
		bits, okM := maskBits(n.Mask)
		if !okA {
			c.err("address", "Enter an IPv4 address, like 192.168.1.64.")
		}
		if !okM {
			c.err("mask", "Enter a valid subnet mask, like 255.255.255.0.")
		}
		if okA && okM {
			p := netip.PrefixFrom(addr, bits).Masked()
			last := lastAddr(p)
			switch {
			case addr.IsLoopback(), addr.IsMulticast(), addr.IsUnspecified(), addr.IsLinkLocalUnicast():
				c.err("address", "This address cannot be used by a device.")
			case addr == p.Addr() || addr == last:
				c.err("address", "This is the network or broadcast address of the subnet.")
			}
			if n.Gateway != "" {
				gw, ok := IPv4(n.Gateway)
				switch {
				case !ok:
					c.err("gateway", "Enter an IPv4 address, like 192.168.1.1.")
				case !p.Contains(gw):
					c.err("gateway", "The gateway must be in the same subnet as the address ({subnet}).", "subnet", p.String())
				case gw == addr:
					c.err("gateway", "The gateway cannot be the device's own address.")
				}
			} else {
				c.warn("gateway", "Without a gateway the device cannot reach the internet or other subnets.")
			}
			if addr.String() != old.Address {
				for _, h := range env.OtherHosts {
					if h == addr.String() {
						c.err("address", "Another device in VNVR already uses {address}.", "address", h)
					}
				}
				if env.InUse != nil && env.InUse(addr.String()) {
					c.warn("address", "Something on the network already answers at {address}. Two devices on one address both stop working.", "address", addr.String())
				}
			}
			if len(env.LocalNets) > 0 {
				reach := false
				for _, ln := range env.LocalNets {
					reach = reach || ln.Contains(addr)
				}
				if !reach {
					c.warn("address", "This computer is not on the {subnet} network, so VNVR will not reach the device at its new address.", "subnet", p.String())
				}
			}
		}
	} else if !old.DHCP {
		c.warn("dhcp", "With DHCP the router chooses the address and may change it. VNVR finds the device again by a LAN scan, which needs the computer on the same network.")
	}
	for _, f := range []struct{ name, v string }{{"dns1", n.DNS1}, {"dns2", n.DNS2}} {
		if f.v == "" {
			continue
		}
		if _, ok := IPv4(f.v); !ok {
			c.err(f.name, "Enter an IPv4 address, like 8.8.8.8.")
		}
	}
	if !n.DHCP && n.DNS1 == "" && n.DNS2 == "" {
		c.warn("dns1", "Without DNS the device cannot find servers by name (NTP time, cloud, e-mail).")
	}
	return c.done()
}

func lastAddr(p netip.Prefix) netip.Addr {
	b := p.Addr().As4()
	v := binary.BigEndian.Uint32(b[:]) | (1<<(32-p.Bits()) - 1)
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b)
}

// CheckPorts checks new service ports. A 0 port is left as it is.
func CheckPorts(old, n drivers.PortConfig) Check {
	var c Check
	seen := map[int]string{}
	for _, f := range []struct {
		name   string
		v, was int
	}{{"http", n.HTTP, old.HTTP}, {"https", n.HTTPS, old.HTTPS}, {"rtsp", n.RTSP, old.RTSP}, {"sdk", n.SDK, old.SDK}} {
		if f.v == 0 {
			// Unchanged: still taken, for the duplicate check.
			if f.was != 0 {
				if other, ok := seen[f.was]; ok {
					c.err(other, "This port is already used by {other}.", "other", strings.ToUpper(f.name))
				}
				seen[f.was] = f.name
			}
			continue
		}
		if f.v < 1 || f.v > 65535 {
			c.err(f.name, "Enter a port from 1 to 65535.")
			continue
		}
		if other, ok := seen[f.v]; ok {
			c.err(f.name, "This port is already used by {other}.", "other", strings.ToUpper(other))
		}
		seen[f.v] = f.name
		if f.v != f.was && f.name == "rtsp" {
			c.warn("rtsp", "VNVR and most apps play video on the RTSP port. After changing it, apps that use the old port stop showing video.")
		}
		if f.v != f.was && f.name == "http" {
			c.warn("http", "VNVR follows the device to the new web port. Other apps and bookmarks need the new port too.")
		}
	}
	return c.done()
}

// CheckTime checks a time configuration.
func CheckTime(n drivers.TimeConfig) Check {
	var c Check
	if n.NTPEnabled {
		s := strings.TrimSpace(n.NTPServer)
		if s == "" || strings.ContainsAny(s, " /\\@") || len(s) > 253 {
			c.err("ntpServer", "Enter a time server name or address, like pool.ntp.org.")
		}
		if n.NTPPort != 0 && (n.NTPPort < 1 || n.NTPPort > 65535) {
			c.err("ntpPort", "Enter a port from 1 to 65535.")
		}
		if n.NTPIntervalMin < 0 || n.NTPIntervalMin > 7*24*60 {
			c.err("ntpIntervalMin", "Enter an interval up to one week.")
		}
	}
	if n.HasOffset && (n.OffsetSec < -12*3600 || n.OffsetSec > 14*3600 || n.OffsetSec%900 != 0) {
		c.err("offsetSec", "Choose a time zone from the list.")
	}
	return c.done()
}

// CheckEncoding checks an encoder configuration against the options the
// device reported (missing options are not checked).
func CheckEncoding(n drivers.EncodeConfig, mainOpt, subOpt *drivers.StreamOptions) Check {
	var c Check
	checkStream(&c, "main", n.Main, mainOpt)
	checkStream(&c, "sub", n.Sub, subOpt)
	if n.Sub.Width*n.Sub.Height > n.Main.Width*n.Main.Height && n.Main.Width > 0 {
		c.warn("sub.resolution", "The sub stream is larger than the main stream. VNVR shows the sub stream in grids and on phones.")
	}
	if n.Sub.Codec == "h265" {
		c.warn("sub.codec", "Some browsers and phones cannot play H.265. H.264 on the sub stream plays everywhere.")
	}
	return c.done()
}

func checkStream(c *Check, name string, s drivers.StreamConfig, o *drivers.StreamOptions) {
	if s.FPS < 1 || s.FPS > 120 {
		c.err(name+".fps", "Enter a frame rate from 1 to {max}.", "max", "120")
	}
	if s.BitrateKbps < 16 || s.BitrateKbps > 65536 {
		c.err(name+".bitrate", "Enter a bitrate from {min} to {max} Kbps.", "min", "16", "max", "65536")
	}
	if s.GOP < 0 || s.GOP > 1000 {
		c.err(name+".gop", "Enter an I-frame interval up to 1000 frames.")
	}
	if s.BitrateMode != "" && s.BitrateMode != "cbr" && s.BitrateMode != "vbr" {
		c.err(name+".bitrateMode", "Choose constant or variable bitrate.")
	}
	if o == nil {
		return
	}
	if len(o.Codecs) > 0 && !slices.Contains(o.Codecs, s.Codec) {
		c.err(name+".codec", "The device does not offer this codec.")
	}
	if len(o.Resolutions) > 0 {
		found := false
		for _, r := range o.Resolutions {
			found = found || (r.W == s.Width && r.H == s.Height)
		}
		if !found {
			c.err(name+".resolution", "The device does not offer this resolution.")
		}
	}
	if o.MaxFPS > 0 && s.FPS > o.MaxFPS {
		c.err(name+".fps", "Enter a frame rate from 1 to {max}.", "max", strconv.Itoa(o.MaxFPS))
	}
	if o.MaxKbps > 0 && (s.BitrateKbps > o.MaxKbps || s.BitrateKbps < o.MinKbps) {
		c.err(name+".bitrate", "Enter a bitrate from {min} to {max} Kbps.", "min", strconv.Itoa(o.MinKbps), "max", strconv.Itoa(o.MaxKbps))
	}
	if o.MaxGOP > 0 && s.GOP > o.MaxGOP {
		c.err(name+".gop", "Enter an I-frame interval up to {max} frames.", "max", strconv.Itoa(o.MaxGOP))
	}
	if s.GOP > 0 && s.FPS > 0 && s.GOP > s.FPS*4 {
		c.warn(name+".gop", "A long I-frame interval makes live video and playback slower to start. About twice the frame rate is a good value.")
	}
}

// CheckName checks a device name.
func CheckName(s string) Check {
	var c Check
	if s == "" || utf8.RuneCountInString(s) > 32 || strings.ContainsAny(s, "&<>\"'\\") {
		c.err("name", "Use 1 to 32 characters, without & < > \" ' or \\.")
	}
	return c.done()
}

// CheckChannelTitle checks a channel title (the on-screen name).
func CheckChannelTitle(s string) Check {
	var c Check
	if s == "" || utf8.RuneCountInString(s) > 32 || strings.ContainsAny(s, "&<>\"\\") {
		c.err("channelTitle", "Use 1 to 32 characters, without & < > \" or \\.")
	}
	return c.done()
}

// PasswordProblem checks the rules most vendors enforce: 8 to 32
// characters, at least two kinds of letters, digits and symbols, and not
// the user name. It returns "" for a good password.
func PasswordProblem(pw, user string) string {
	n := utf8.RuneCountInString(pw)
	if n < 8 || n > 32 {
		return "Use 8 to 32 characters."
	}
	var lower, upper, digit, other bool
	for _, r := range pw {
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		case r > ' ' && r < 0x7f:
			other = true
		default:
			return "Use letters, digits and symbols from the keyboard, without spaces or accents."
		}
	}
	kinds := 0
	for _, b := range []bool{lower, upper, digit, other} {
		if b {
			kinds++
		}
	}
	if kinds < 2 {
		return "Mix at least two of: lower case, upper case, digits, symbols."
	}
	if user != "" && strings.Contains(strings.ToLower(pw), strings.ToLower(user)) {
		return "The password must not contain the user name."
	}
	return ""
}

// NormalizeNet trims the text fields of a network configuration.
func NormalizeNet(n drivers.NetConfig) drivers.NetConfig {
	n.Address, n.Mask, n.Gateway = strings.TrimSpace(n.Address), strings.TrimSpace(n.Mask), strings.TrimSpace(n.Gateway)
	n.DNS1, n.DNS2 = strings.TrimSpace(n.DNS1), strings.TrimSpace(n.DNS2)
	return n
}

// NormalizeMAC lower-cases a MAC address and drops its separators.
func NormalizeMAC(s string) string {
	return strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.ToLower(s))
}

// OtherMAC reports whether two MAC addresses are both known and differ:
// another device answers where the scanned one was.
func OtherMAC(have, want string) bool {
	return have != "" && want != "" && NormalizeMAC(have) != NormalizeMAC(want)
}
