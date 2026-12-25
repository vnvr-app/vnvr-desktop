package handover

import (
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A valid signature says who sent a package, not that its content is safe:
// the sender may be anyone holding the receive code. Every string that the
// receiver stores, shows or connects to is bounded and checked here, on both
// sides.

// Bounds of a payload, in characters unless said otherwise.
const (
	maxLabel       = 100  // names of projects, devices, channels, the installer; phone
	maxAddressText = 2000 // a project's address
	maxUser        = 128
	maxPassword    = 256
	maxSerial      = 64
	maxHost        = 253
	MaxChannels    = 256
	maxChannelN    = 1024
	MaxRemoved     = 1024
	MaxRevision    = 1_000_000_000
)

var (
	hostLabel = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?$`)
	p2pSerial = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// ValidID reports whether id can name a customer, project or device: letters,
// digits, "-", "_" and ".", not "." or "..".
func ValidID(id string) bool {
	if id == "" || len(id) > 64 || id == "." || id == ".." {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// unsafeRune is a control character, a line separator or a bidirectional
// formatting character, which could make a name read as another.
func unsafeRune(r rune) bool {
	return unicode.IsControl(r) || r == '\u061c' || r == '\u200e' || r == '\u200f' ||
		r >= '\u2028' && r <= '\u202e' || r >= '\u2066' && r <= '\u2069'
}

func safe(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unsafeRune) < 0
}

// CleanText makes a name fit for a package: without unsafe characters and at
// most max characters. Logins and addresses are never altered this way.
func CleanText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unsafeRune(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return strings.TrimSpace(s)
}

// ValidHost accepts a bare IP address (no zone, no brackets) or a host name.
func ValidHost(h string) bool {
	if ip, err := netip.ParseAddr(h); err == nil {
		return ip.Zone() == ""
	}
	h = strings.TrimSuffix(h, ".")
	if h == "" || len(h) > maxHost {
		return false
	}
	for _, l := range strings.Split(h, ".") {
		if !hostLabel.MatchString(l) {
			return false
		}
	}
	return true
}

func knownVendor(v string) bool {
	return v == "dahua" || v == "hikvision" || v == "onvif" || v == "xmeye"
}

// CheckDevice reports whether a device may be in a package.
func CheckDevice(d *Device) bool {
	if !ValidID(d.ID) || !safe(d.Name, maxLabel) || !knownVendor(d.Vendor) ||
		!safe(d.Serial, maxSerial) || !safe(d.User, maxUser) || !safe(d.Password, maxPassword) ||
		len(d.Channels) > MaxChannels {
		return false
	}
	switch d.Link {
	case "p2p":
		if !p2pSerial.MatchString(d.Serial) || d.Host != nil || d.Port != nil || d.RTSPPort != nil {
			return false
		}
	case "address":
		if d.Host == nil || !ValidHost(*d.Host) {
			return false
		}
		for _, port := range []*int{d.Port, d.RTSPPort} {
			if port != nil && (*port < 1 || *port > 65535) {
				return false
			}
		}
	default:
		return false
	}
	for _, c := range d.Channels {
		if c.N < 0 || c.N > maxChannelN || !safe(c.Name, maxLabel) {
			return false
		}
	}
	return true
}

func validDate(s string) bool {
	if s == "" {
		return true
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

func check(p *Payload) error {
	// Integers only: a huge exp must not overflow into a short lifetime.
	if p.TS <= 0 || p.Exp < p.TS || p.Exp-p.TS > int64(PackageTTL/time.Second) {
		return ErrDamaged
	}
	if len(p.Projects) == 0 || len(p.Projects) > MaxProjects ||
		!safe(p.Installer.Name, maxLabel) || !safe(p.Installer.Phone, maxLabel) {
		return ErrDamaged
	}
	n := 0
	seen := map[string]bool{}
	for i := range p.Projects {
		pr := &p.Projects[i]
		if !ValidID(pr.ID) || seen[pr.ID] || pr.Revision < 1 || pr.Revision > MaxRevision ||
			!safe(pr.Name, maxLabel) || !safe(pr.Address, maxAddressText) || !validDate(pr.WarrantyUntil) ||
			len(pr.Removed) > MaxRemoved {
			return ErrDamaged
		}
		seen[pr.ID] = true
		if pr.Devices == nil {
			pr.Devices = []Device{}
		}
		if pr.Removed == nil {
			pr.Removed = []string{}
		}
		devs := map[string]bool{}
		for j := range pr.Devices {
			d := &pr.Devices[j]
			if devs[d.ID] || !CheckDevice(d) {
				return ErrDamaged
			}
			devs[d.ID] = true
		}
		for _, id := range pr.Removed {
			if !ValidID(id) || devs[id] {
				return ErrDamaged
			}
			devs[id] = true
		}
		n += len(pr.Devices)
	}
	if n > MaxDevices {
		return ErrTooLarge
	}
	return nil
}
