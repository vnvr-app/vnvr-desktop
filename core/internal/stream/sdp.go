package stream

import (
	"fmt"
	"strings"
)

// stripCandidates removes every ICE candidate from an SDP offer. go2rtc must
// never send connectivity checks straight to the webview: the only path is
// through the gateway's relay, which go2rtc learns as a peer-reflexive
// candidate. This also keeps go2rtc from resolving mDNS (.local) names.
func stripCandidates(sdp string) string {
	lines := splitSDP(sdp)
	out := lines[:0]
	for _, l := range lines {
		if strings.HasPrefix(l, "a=candidate:") || l == "a=end-of-candidates" {
			continue
		}
		out = append(out, l)
	}
	return joinSDP(out)
}

// rewriteAnswer replaces every candidate in go2rtc's answer with one host
// candidate on the relay, and returns the answer's ICE username fragment(s).
func rewriteAnswer(sdp string, relayPort int) (string, []string, error) {
	lines := splitSDP(sdp)
	var out []string
	var ufrags []string
	media := 0
	cand := fmt.Sprintf("a=candidate:1 1 udp 2130706431 127.0.0.1 %d typ host", relayPort)
	flush := func() {
		if media > 0 {
			out = append(out, cand, "a=end-of-candidates")
		}
	}
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "m="):
			flush()
			media++
			out = append(out, l)
		case strings.HasPrefix(l, "a=candidate:"), l == "a=end-of-candidates":
			// dropped
		case strings.HasPrefix(l, "a=ice-ufrag:"):
			ufrags = appendUnique(ufrags, strings.TrimSpace(strings.TrimPrefix(l, "a=ice-ufrag:")))
			out = append(out, l)
		case strings.HasPrefix(l, "c=IN IP4 "), strings.HasPrefix(l, "c=IN IP6 "):
			out = append(out, "c=IN IP4 127.0.0.1")
		default:
			out = append(out, l)
		}
	}
	flush()
	if media == 0 || len(ufrags) == 0 {
		return "", nil, fmt.Errorf("stream: answer has no media or ICE credentials")
	}
	return joinSDP(out), ufrags, nil
}

func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func splitSDP(sdp string) []string {
	sdp = strings.ReplaceAll(sdp, "\r\n", "\n")
	sdp = strings.TrimRight(sdp, "\n")
	if sdp == "" {
		return nil
	}
	return strings.Split(sdp, "\n")
}

func joinSDP(lines []string) string {
	return strings.Join(lines, "\r\n") + "\r\n"
}
