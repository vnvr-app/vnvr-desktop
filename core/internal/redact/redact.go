// Package redact removes secrets from text that is about to be logged.
package redact

import (
	"regexp"
	"strings"
)

var (
	// userinfo matches the credentials part of a URL: scheme://user:pass@
	userinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)[^/@\s]*@`)
	// param matches the name of a login in a URL query or path, in the style
	// of XMeye and many cheap cameras: ?user=a&password=b and
	// /user=a_password=b_channel=1_stream=0.sdp.
	param = regexp.MustCompile(`(?i)(^|[?&;/_,\s"'(])(user|username|usr|loginuse|password|passwd|pwd|pass|loginpas|token|secret)=`)
	// authHeader and authParam cover a logged HTTP or RTSP exchange.
	authHeader = regexp.MustCompile(`(?i)(authorization:\s*)(basic|digest)\s+[^\r\n]+`)
	authParam  = regexp.MustCompile(`(?i)\b(nonce|cnonce|response|realm|password)(=\\?")[^"\\]*`)
)

// valueEnds are where a login's value stops.
var valueEnds = []string{"&", " ", "\t", "\r", "\n", `"`, "'", "#", "_channel=", "_stream=", "_password="}

// Secrets removes URL credentials, login query and path parameters and
// authorization values from s.
func Secrets(s string) string {
	s = userinfo.ReplaceAllString(s, "${1}***@")
	s = authHeader.ReplaceAllString(s, "${1}${2} ***")
	s = authParam.ReplaceAllString(s, "${1}${2}***")
	return params(s)
}

func params(s string) string {
	var b strings.Builder
	for {
		m := param.FindStringIndex(s)
		if m == nil {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:m[1]])
		s = s[m[1]:]
		end := len(s)
		for _, e := range valueEnds {
			if i := strings.Index(s, e); i >= 0 && i < end {
				end = i
			}
		}
		if end > 0 {
			b.WriteString("***")
		}
		s = s[end:]
	}
}
