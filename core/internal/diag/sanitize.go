package diag

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"strings"
	"unicode"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// Clean keeps one printable line of at most n runes.
func Clean(s string, n int) string {
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(s) {
		if !unicode.IsPrint(r) {
			r = ' '
		}
		if count == n {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

var idLike = regexp.MustCompile(`[A-Za-z0-9]{10,}`)

// Server reduces a Server header: long letter-and-digit runs may be a serial.
func Server(s string) string {
	s = idLike.ReplaceAllStringFunc(s, func(x string) string {
		if strings.ContainsAny(x, "0123456789") {
			return "[id]"
		}
		return x
	})
	return Clean(s, 60)
}

// Class names what kind of failure err is, from a fixed list: error texts may
// quote addresses or device strings and are never put in a report.
func Class(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, drivers.ErrRTSPDigest):
		return "sign-in needs SHA-256"
	case errors.Is(err, drivers.ErrLocked):
		return "account locked"
	case errors.Is(err, drivers.ErrAuth):
		return "login refused"
	case errors.Is(err, drivers.ErrNoChannel):
		return "no such channel or path"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	}
	msg := err.Error()
	reason := ""
	for _, r := range []string{"timeout", "connection refused", "no route to host", "network is unreachable", "host is down", "connection reset", "no such host", "EOF", "broken pipe", "certificate", "bad XML", "bad SOAP", "not a JPEG", "not an RTSP response", "no media profile", "device fault", "unexpected HTTP status"} {
		if strings.Contains(msg, r) {
			reason = r
			break
		}
	}
	class := "other error"
	switch {
	case errors.Is(err, drivers.ErrUnreachable), errors.Is(err, context.DeadlineExceeded):
		class = "not reachable"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "timeout"
		}
	case errors.Is(err, drivers.ErrUnsupported):
		class = "not supported"
	}
	if reason != "" {
		class += ": " + reason
	}
	return class
}

var (
	challengeStart = regexp.MustCompile(`(?i)(^|[\s,])(digest|basic|bearer)\b`)
	quotedValues   = regexp.MustCompile(`(?i)\b(realm|nonce|opaque|domain)\s*=\s*"[^"]*"`)
	algorithm      = regexp.MustCompile(`(?i)\balgorithm\s*=\s*"?(MD5-sess|MD5|SHA-256-sess|SHA-256|SHA-512-256)\b`)
	qop            = regexp.MustCompile(`(?i)\bqop\s*=\s*"?(auth-int|auth)\b`)
)

// Offered summarises WWW-Authenticate values: scheme, algorithm and qop only.
func Offered(values []string) []string {
	var out []string
	for _, v := range values {
		v = quotedValues.ReplaceAllString(v, "")
		starts := challengeStart.FindAllStringSubmatchIndex(v, -1)
		for i, m := range starts {
			end := len(v)
			if i+1 < len(starts) {
				end = starts[i+1][0]
			}
			seg := v[m[4]:end]
			s := Scheme(v[m[4]:m[5]])
			if a := algorithm.FindStringSubmatch(seg); a != nil {
				s += " " + a[1]
			}
			if q := qop.FindStringSubmatch(seg); q != nil {
				s += " qop=" + q[1]
			}
			out = append(out, s)
		}
	}
	return out
}

// Scheme names the sign-in scheme of an Authorization or challenge value.
func Scheme(v string) string {
	word, _, _ := strings.Cut(strings.TrimSpace(v), " ")
	switch strings.ToLower(word) {
	case "":
		return ""
	case "digest":
		return "Digest"
	case "basic":
		return "Basic"
	case "bearer":
		return "Bearer"
	}
	return "other"
}

var (
	pathWord = regexp.MustCompile(`(?i)^(onvif|device_service|media_service|ptz_service|media2?|ptz|services?|device|events?|imaging|streaming|channels|cam|realmonitor|live|main|sub|av|av_stream|unicast|video|videomain|videosub|h264|h264preview|h265|h265preview|mpeg4|mjpeg|axis-media|media\.amp|streamingsetting|rtsp|stream|ch|profile|track|trackid|picture|cgi|snapshot|udp|tcp|onvif-media|tmpfs|primary|secondary|preview)([_-]?\d{1,4})?(\.(sdp|cgi|amp|jpg|264|h264))?$`)
	digits   = regexp.MustCompile(`^\d{1,4}(\.sdp)?$`)
	wordish  = regexp.MustCompile(`^[A-Za-z0-9_\[\]-]{0,32}$`)
)

// queryKeys are parameter names a report may show. The value shows only when
// keepValue allows it.
var queryKeys = map[string]bool{"action": true, "name": true, "channel": true, "subtype": true, "stream": true, "unicast": true,
	"proto": true, "transportmode": true, "profile": true, "trackid": true, "uniquechannels[0]": true,
	"user": true, "username": true, "usr": true, "loginuse": true, "password": true, "passwd": true, "pwd": true, "pass": true,
	"loginpas": true, "token": true, "auth": true}

func keepValue(key, v string, cgi bool) bool {
	switch key {
	case "channel", "subtype", "stream", "trackid":
		return digits.MatchString(v)
	case "unicast", "proto", "transportmode", "profile":
		return v == "true" || v == "false" || strings.EqualFold(v, "onvif") || strings.EqualFold(v, "unicast") || digits.MatchString(v)
	case "action", "name", "uniquechannels[0]":
		// Words of the vendor's own HTTP API, never from an RTSP address.
		return cgi && (wordish.MatchString(v) || v == "-1")
	}
	return false
}

func param(tok string, cgi bool) string {
	k, v, ok := strings.Cut(tok, "=")
	if !ok {
		if tok == "" || tok == "real_stream" {
			return tok
		}
		return "*"
	}
	lk := strings.ToLower(k)
	if !queryKeys[lk] {
		return "*"
	}
	if v != "" && !keepValue(lk, v, cgi) {
		v = "*"
	}
	return k + "=" + v
}

// PathPattern keeps the shape of a request path or stream address and drops
// everything that may be a name or a login: only known words, small numbers
// and known parameters stay, the rest becomes "*". A host in raw is dropped.
func PathPattern(raw string) string {
	if _, rest, ok := strings.Cut(raw, "://"); ok {
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			raw = rest[i:]
		} else {
			raw = "/"
		}
	}
	path, query, hasQuery := strings.Cut(raw, "?")
	// The vendors' own HTTP APIs: paths written in the drivers.
	cgi := strings.HasPrefix(path, "/ISAPI/") || strings.HasPrefix(path, "/cgi-bin/")
	segs := strings.Split(path, "/")
	for i, s := range segs {
		switch {
		case s == "" || cgi && wordish.MatchString(strings.TrimSuffix(s, ".cgi")):
		case strings.Contains(s, "="):
			// Parameters written into the path (XMeye).
			var b strings.Builder
			start := 0
			for j := 0; j <= len(s); j++ {
				if j == len(s) || s[j] == '&' || s[j] == '_' && s[start:j] != "real" {
					b.WriteString(param(s[start:j], cgi))
					if j < len(s) {
						b.WriteByte(s[j])
					}
					start = j + 1
				}
			}
			segs[i] = b.String()
		case pathWord.MatchString(s) || digits.MatchString(s):
		default:
			segs[i] = "*"
		}
	}
	out := strings.Join(segs, "/")
	if hasQuery {
		parts := strings.Split(query, "&")
		for i, p := range parts {
			parts[i] = param(p, cgi)
		}
		out += "?" + strings.Join(parts, "&")
	}
	return Clean(out, 200)
}

var (
	sdpMedia  = regexp.MustCompile(`^m=(video|audio|application|metadata) \d+(?:/\d+)? ([A-Z/]+)((?: \d+)+)$`)
	sdpRTPMap = regexp.MustCompile(`^a=rtpmap:\d+ [A-Za-z0-9._-]{1,24}(/\d+){0,2}$`)
	sdpSimple = regexp.MustCompile(`^a=(sendonly|recvonly|sendrecv|inactive|framerate:[\d.]{1,8}|x-dimensions:\d+, ?\d+|x-framerate:[\d.]{1,8})$`)
	fmtpKeep  = regexp.MustCompile(`(?i)\b(packetization-mode|profile-level-id|profile-id|level-id|tier-flag|mode)=([A-Za-z0-9-]{1,16})`)
	sdpFmtp   = regexp.MustCompile(`^a=fmtp:(\d+) `)
)

// SanitizeSDP keeps the media lines of an SDP. The session name, origin,
// addresses, keys and parameter sets are dropped.
func SanitizeSDP(sdp string) []string {
	var out []string
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case sdpMedia.MatchString(line):
			m := sdpMedia.FindStringSubmatch(line)
			line = "m=" + m[1] + " 0 " + m[2] + m[3]
		case sdpRTPMap.MatchString(line), sdpSimple.MatchString(line):
		case sdpFmtp.MatchString(line):
			var keep []string
			for _, p := range fmtpKeep.FindAllString(line, -1) {
				keep = append(keep, p)
			}
			if len(keep) == 0 {
				continue
			}
			line = "a=fmtp:" + sdpFmtp.FindStringSubmatch(line)[1] + " " + strings.Join(keep, ";")
		case strings.HasPrefix(line, "a=control:"):
			c := strings.TrimPrefix(line, "a=control:")
			if c != "*" {
				c = PathPattern(c)
			}
			line = "a=control:" + c
		default:
			continue
		}
		if out = append(out, Clean(line, 120)); len(out) == 30 {
			break
		}
	}
	return out
}

var (
	xmlCode   = regexp.MustCompile(`<(?:[\w-]+:)?(statusCode|statusString|subStatusCode|Value|faultcode)(?:\s[^>]*)?>([^<]{1,64})</`)
	dahuaCode = regexp.MustCompile(`(?i)\bErrorID\s*=\s*(\d{1,9})`)
	dahuaText = regexp.MustCompile(`(?i)^\s*error\s*[:\r\n]+\s*([A-Za-z ]{2,40})`)
	codeChars = regexp.MustCompile(`^[A-Za-z0-9_:. !-]{1,48}$`)
)

// Codes pulls a device's error codes out of an error body: ISAPI status
// fields, SOAP fault codes and Dahua's "Error" answers. Free-text reasons are
// left out.
func Codes(body []byte) []string {
	s := string(body[:min(len(body), 16<<10)])
	fault := strings.Contains(s, "Fault>")
	var out []string
	add := func(c string) {
		c = strings.TrimSpace(c)
		if !codeChars.MatchString(c) || len(out) >= 8 {
			return
		}
		for _, o := range out {
			if o == c {
				return
			}
		}
		out = append(out, c)
	}
	for _, m := range xmlCode.FindAllStringSubmatch(s, -1) {
		if (m[1] == "Value" || m[1] == "faultcode") && !fault {
			continue
		}
		add(m[2])
	}
	if m := dahuaCode.FindStringSubmatch(s); m != nil {
		add("ErrorID " + m[1])
	}
	if m := dahuaText.FindStringSubmatch(s); m != nil {
		add("Error: " + m[1])
	}
	return out
}

// AddressType says what kind of address a host is, without saying which.
func AddressType(host string) string {
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		ip = ip.Unmap()
		switch {
		case ip.IsLoopback():
			return "this computer"
		case ip.IsPrivate() || ip.IsLinkLocalUnicast():
			return "LAN"
		case netip.MustParsePrefix("100.64.0.0/10").Contains(ip):
			return "carrier or VPN (100.64/10)"
		}
		return "public IP"
	}
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "localhost" || strings.HasSuffix(h, ".local") || !strings.Contains(h, ".") {
		return "local name"
	}
	return "DDNS or host name"
}
