package diag

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/redact"
)

// SerialHash stands for a serial number in a report: the same device always
// gives the same value.
func SerialHash(serial string) string {
	h := sha256.Sum256([]byte("vnvr-serial:" + strings.ToUpper(strings.TrimSpace(serial))))
	return "sha256:" + hex.EncodeToString(h[:5])
}

// Scrubber is the last pass over a finished report: it removes the values the
// app knows are private, then anything that looks like an address.
type Scrubber struct{ known map[string]string }

// Hide replaces every occurrence of value (any letter case) with label.
// Values under 3 characters would damage the text and are not looked for: no
// field of the report carries them.
func (s *Scrubber) Hide(value, label string) {
	value = strings.TrimSpace(value)
	if len(value) < 3 {
		return
	}
	if s.known == nil {
		s.known = map[string]string{}
	}
	s.known[value] = label
	for _, enc := range []string{url.QueryEscape(value), url.PathEscape(value), url.User(value).String()} {
		if enc != value {
			s.known[enc] = label
		}
	}
}

var (
	anyURL = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s"'?#]+`)
	ipv4   = regexp.MustCompile(`\b(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)\b`)
	ipv6   = regexp.MustCompile(`[0-9A-Fa-f]{0,4}(?::[0-9A-Fa-f]{0,4}){2,}(?:\.\d{1,3}){0,3}(?:%\w+)?`)
	mac    = regexp.MustCompile(`\b(?:[0-9A-Fa-f]{2}[:-]){5}[0-9A-Fa-f]{2}\b|\b[0-9A-Fa-f]{4}\.[0-9A-Fa-f]{4}\.[0-9A-Fa-f]{4}\b|\b[0-9A-Fa-f]{12}\b`)
	email  = regexp.MustCompile(`[\w.+-]+@[\w-]+(\.[\w-]+)+`)
	domain = regexp.MustCompile(`(?i)\b(?:[a-z0-9_-]+\.)+(?:com|net|org|vn|info|io|biz|cn|me|tv|xyz|cc|co|local|lan|home|ddns|dyndns|app|dev|site|online|top|asia|us|uk|de|fr|ru|in|th)\b`)
)

// Scrub returns text without the hidden values, URL logins and hosts, IP and
// MAC addresses, and host names.
func (s *Scrubber) Scrub(text string) string {
	text = redact.Secrets(text)
	values := make([]string, 0, len(s.known))
	for v := range s.known {
		values = append(values, v)
	}
	// Longest first: a short value may be part of a longer one.
	sort.Slice(values, func(i, j int) bool {
		if len(values[i]) != len(values[j]) {
			return len(values[i]) > len(values[j])
		}
		return values[i] < values[j]
	})
	for _, v := range values {
		text = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(v)).ReplaceAllLiteralString(text, s.known[v])
	}
	text = anyURL.ReplaceAllString(text, "${1}[host]")
	text = email.ReplaceAllString(text, "[email]")
	text = mac.ReplaceAllString(text, "[mac]")
	text = ipv6.ReplaceAllStringFunc(text, func(x string) string {
		if _, err := netip.ParseAddr(x); err != nil {
			return x
		}
		return "[ip]"
	})
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		// A device's own versions often look like addresses ("1.0.0.5").
		if !strings.HasPrefix(l, "Firmware: ") && !strings.HasPrefix(l, "Hardware: ") {
			lines[i] = ipv4.ReplaceAllString(l, "[ip]")
		}
	}
	text = strings.Join(lines, "\n")
	return domain.ReplaceAllString(text, "[host]")
}
