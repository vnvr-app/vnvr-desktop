package rtsp

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Describe sends DESCRIBE for u (no credentials in u) to t.Host:port,
// answering one Digest or Basic challenge, and maps the answer: the video
// codec of the SDP ("h264", "h265" or ""), or ErrAuth, ErrLocked,
// ErrNoChannel (404), ErrUnreachable, ErrUnsupported or ErrRTSPDigest.
func Describe(ctx context.Context, t drivers.Target, port int, u string) (codec string, err error) {
	// What the diagnostics report keeps of this exchange.
	try := diag.Try{Proto: "rtsp", Method: "DESCRIBE", Path: diag.PathPattern(u)}
	if trace := diag.From(ctx); trace != nil {
		start := time.Now()
		defer func() {
			try.MS, try.Error, try.Codec = time.Since(start).Milliseconds(), diag.Class(err), codec
			trace.Add(ctx, try)
		}()
	}
	saw := func(status int, hdr textproto.MIMEHeader) {
		try.Status = status
		if v := hdr.Values("Www-Authenticate"); len(v) > 0 {
			try.Offered = diag.Offered(v)
		}
		if v := hdr.Get("Server"); v != "" {
			try.Server = diag.Server(v)
		}
	}
	host := net.JoinHostPort(t.Host, strconv.Itoa(port))
	dial, wait := 5*time.Second, 6*time.Second
	if t.Timeout > 0 {
		dial, wait = t.Timeout, t.Timeout
	}
	d := net.Dialer{Timeout: dial}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return "", fmt.Errorf("%w: rtsp: %v", drivers.ErrUnreachable, err)
	}
	defer conn.Close()
	deadline := time.Now().Add(wait)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	r := bufio.NewReader(conn)

	send := func(cseq int, auth string) (int, textproto.MIMEHeader, []byte, error) {
		var b strings.Builder
		fmt.Fprintf(&b, "DESCRIBE %s RTSP/1.0\r\nCSeq: %d\r\nAccept: application/sdp\r\nUser-Agent: vnvr-core\r\n", u, cseq)
		if auth != "" {
			fmt.Fprintf(&b, "Authorization: %s\r\n", auth)
		}
		b.WriteString("\r\n")
		if _, err := io.WriteString(conn, b.String()); err != nil {
			return 0, nil, nil, err
		}
		return readResponse(r)
	}

	status, hdr, body, err := send(1, "")
	if err != nil {
		return "", fmt.Errorf("%w: rtsp: %v", drivers.ErrUnreachable, err)
	}
	saw(status, hdr)
	if status == 401 {
		challenges := hdr.Values("Www-Authenticate")
		auth, ok := authorize(challenges, t.Creds, u)
		if !ok {
			if onlySHA256(challenges) {
				return "", drivers.ErrRTSPDigest
			}
			return "", drivers.ErrAuth
		}
		try.Sent = diag.Scheme(auth)
		status, hdr, body, err = send(2, auth)
		if err != nil {
			return "", fmt.Errorf("%w: rtsp: %v", drivers.ErrUnreachable, err)
		}
		saw(status, hdr)
	}
	switch {
	case status == 200:
		try.SDP = diag.SanitizeSDP(string(body))
		return SDPCodec(string(body)), nil
	case status == 401:
		return "", drivers.ErrAuth
	case status == 403:
		return "", drivers.ErrLocked
	case status == 404:
		return "", drivers.ErrNoChannel
	default:
		slog.Debug("rtsp: DESCRIBE refused", "path", urlPath(u), "status", status)
		return "", fmt.Errorf("%w: rtsp status %d", drivers.ErrUnsupported, status)
	}
}

// urlPath is the part of u after the host ("" when there is none), which may
// be missing: rtsp://host:554.
func urlPath(u string) string {
	_, rest, _ := strings.Cut(u, "://")
	_, path, _ := strings.Cut(rest, "/")
	return path
}

func readResponse(r *bufio.Reader) (int, textproto.MIMEHeader, []byte, error) {
	tp := textproto.NewReader(r)
	line, err := tp.ReadLine()
	if err != nil {
		return 0, nil, nil, err
	}
	f := strings.Fields(line)
	if len(f) < 2 || !strings.HasPrefix(f[0], "RTSP/") {
		return 0, nil, nil, fmt.Errorf("not an RTSP response")
	}
	status, err := strconv.Atoi(f[1])
	if err != nil {
		return 0, nil, nil, err
	}
	hdr, err := tp.ReadMIMEHeader()
	if err != nil && len(hdr) == 0 {
		return 0, nil, nil, err
	}
	var body []byte
	if n, _ := strconv.Atoi(hdr.Get("Content-Length")); n > 0 && n < 1<<20 {
		body = make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return 0, nil, nil, err
		}
	}
	return status, hdr, body, nil
}

// authorize answers a Digest (MD5) or Basic challenge for DESCRIBE uri.
func authorize(challenges []string, c model.Credentials, uri string) (string, bool) {
	for _, ch := range challenges {
		scheme, params, _ := strings.Cut(strings.TrimSpace(ch), " ")
		if !strings.EqualFold(scheme, "Digest") {
			continue
		}
		p := parseParams(params)
		if a := strings.ToUpper(p["algorithm"]); a != "" && a != "MD5" {
			continue
		}
		h := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
		ha1 := h(c.Username + ":" + p["realm"] + ":" + c.Password)
		ha2 := h("DESCRIBE:" + uri)
		resp := h(ha1 + ":" + p["nonce"] + ":" + ha2)
		return fmt.Sprintf(`Digest username=%q, realm=%q, nonce=%q, uri=%q, response=%q`, c.Username, p["realm"], p["nonce"], uri, resp), true
	}
	for _, ch := range challenges {
		if scheme, _, _ := strings.Cut(strings.TrimSpace(ch), " "); strings.EqualFold(scheme, "Basic") {
			return "Basic " + basic(c), true
		}
	}
	return "", false
}

// onlySHA256 reports whether a Digest SHA-256 challenge is among challenges
// (asked only after none of them could be answered).
func onlySHA256(challenges []string) bool {
	for _, ch := range challenges {
		scheme, params, _ := strings.Cut(strings.TrimSpace(ch), " ")
		if strings.EqualFold(scheme, "Digest") && strings.HasPrefix(strings.ToUpper(parseParams(params)["algorithm"]), "SHA-256") {
			return true
		}
	}
	return false
}

func parseParams(s string) map[string]string {
	out := map[string]string{}
	for len(s) > 0 {
		s = strings.TrimLeft(s, " ,")
		k, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		k = strings.ToLower(strings.TrimSpace(k))
		var v string
		if strings.HasPrefix(rest, `"`) {
			end := strings.Index(rest[1:], `"`)
			if end < 0 {
				v, s = rest[1:], ""
			} else {
				v, s = rest[1:1+end], rest[2+end:]
			}
		} else {
			v, s, _ = strings.Cut(rest, ",")
		}
		out[k] = strings.TrimSpace(v)
	}
	return out
}

// SDPCodec returns the codec of the first video rtpmap in an SDP.
func SDPCodec(sdp string) string {
	video := false
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "m="):
			video = strings.HasPrefix(line, "m=video")
		case video && strings.HasPrefix(line, "a=rtpmap:"):
			if c := lineCodec(line); c != "" {
				return c
			}
		}
	}
	return ""
}

func basic(c model.Credentials) string {
	return base64.StdEncoding.EncodeToString([]byte(c.Username + ":" + c.Password))
}

// lineCodec maps an rtpmap or encoding name to "h264", "h265" or "".
func lineCodec(s string) string {
	s = strings.ToUpper(s)
	switch {
	case strings.Contains(s, "265") || strings.Contains(s, "HEVC"):
		return "h265"
	case strings.Contains(s, "264"):
		return "h264"
	}
	return ""
}
