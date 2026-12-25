package rtspscale

import (
	"bufio"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"strconv"
	"strings"
)

// maxBody bounds an RTSP message body (an SDP is a few KB).
const maxBody = 1 << 20

// message is one RTSP request or response. Header order and spelling are
// kept: some recorders are picky about both.
type message struct {
	first string // "PLAY rtsp://... RTSP/1.0" or "RTSP/1.0 200 OK"
	hdr   [][2]string
	body  []byte
}

func (m *message) isResponse() bool { return strings.HasPrefix(m.first, "RTSP/") }

// request returns method and URI of a request line.
func (m *message) request() (method, uri string) {
	f := strings.Fields(m.first)
	if len(f) < 2 {
		return "", ""
	}
	return f[0], f[1]
}

func (m *message) setURI(uri string) {
	f := strings.Fields(m.first)
	if len(f) >= 3 {
		m.first = f[0] + " " + uri + " " + f[2]
	}
}

// status returns the code of a response line.
func (m *message) status() int {
	f := strings.Fields(m.first)
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(f[1])
	return n
}

func (m *message) get(k string) string {
	for _, h := range m.hdr {
		if strings.EqualFold(h[0], k) {
			return h[1]
		}
	}
	return ""
}

func (m *message) values(k string) []string {
	var out []string
	for _, h := range m.hdr {
		if strings.EqualFold(h[0], k) {
			out = append(out, h[1])
		}
	}
	return out
}

func (m *message) del(k string) {
	out := m.hdr[:0]
	for _, h := range m.hdr {
		if !strings.EqualFold(h[0], k) {
			out = append(out, h)
		}
	}
	m.hdr = out
}

// set replaces k in place, or appends it.
func (m *message) set(k, v string) {
	for i, h := range m.hdr {
		if strings.EqualFold(h[0], k) {
			m.hdr[i][1] = v
			m.del2(k, i)
			return
		}
	}
	m.hdr = append(m.hdr, [2]string{k, v})
}

// del2 removes every k after index keep.
func (m *message) del2(k string, keep int) {
	out := m.hdr[:keep+1]
	for _, h := range m.hdr[keep+1:] {
		if !strings.EqualFold(h[0], k) {
			out = append(out, h)
		}
	}
	m.hdr = out
}

func (m *message) clone() *message {
	c := &message{first: m.first, hdr: append([][2]string(nil), m.hdr...)}
	c.body = append([]byte(nil), m.body...)
	return c
}

func (m *message) bytes() []byte {
	var b strings.Builder
	b.WriteString(m.first)
	b.WriteString("\r\n")
	for _, h := range m.hdr {
		if strings.EqualFold(h[0], "Content-Length") {
			continue
		}
		b.WriteString(h[0])
		b.WriteString(": ")
		b.WriteString(h[1])
		b.WriteString("\r\n")
	}
	if len(m.body) > 0 {
		b.WriteString("Content-Length: ")
		b.WriteString(strconv.Itoa(len(m.body)))
		b.WriteString("\r\n")
	}
	b.WriteString("\r\n")
	b.Write(m.body)
	return []byte(b.String())
}

// frame is one interleaved packet: '$', channel, 16-bit length, payload.
type frame struct {
	ch   byte
	data []byte
}

func (f *frame) bytes() []byte {
	out := make([]byte, 4+len(f.data))
	out[0] = '$'
	out[1] = f.ch
	out[2] = byte(len(f.data) >> 8)
	out[3] = byte(len(f.data))
	copy(out[4:], f.data)
	return out
}

var errMalformed = errors.New("rtsp: malformed message")

// read returns the next *message or *frame from r.
func read(r *bufio.Reader) (any, error) {
	b, err := r.Peek(1)
	if err != nil {
		return nil, err
	}
	if b[0] == '$' {
		var h [4]byte
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return nil, err
		}
		n := int(h[2])<<8 | int(h[3])
		f := &frame{ch: h[1], data: make([]byte, n)}
		if _, err := io.ReadFull(r, f.data); err != nil {
			return nil, err
		}
		return f, nil
	}
	tp := textproto.NewReader(r)
	var first string
	for first == "" { // tolerate stray blank lines between messages
		if first, err = tp.ReadLine(); err != nil {
			return nil, err
		}
	}
	if len(first) > 4096 {
		return nil, errMalformed
	}
	m := &message{first: first}
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return nil, err
		}
		if line == "" {
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || len(m.hdr) > 100 {
			return nil, errMalformed
		}
		m.hdr = append(m.hdr, [2]string{strings.TrimSpace(k), strings.TrimSpace(v)})
	}
	if cl := m.get("Content-Length"); cl != "" {
		n, err := strconv.Atoi(cl)
		if err != nil || n < 0 || n > maxBody {
			return nil, errMalformed
		}
		m.body = make([]byte, n)
		if _, err := io.ReadFull(r, m.body); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// challenge is a WWW-Authenticate offer from the device.
type challenge struct {
	basic                     bool
	realm, nonce, opaque, qop string
	nc                        int
}

// parseChallenge picks Digest (MD5) over Basic.
func parseChallenge(values []string) *challenge {
	var basic *challenge
	for _, v := range values {
		scheme, params, _ := strings.Cut(strings.TrimSpace(v), " ")
		switch {
		case strings.EqualFold(scheme, "Digest"):
			p := parseParams(params)
			if a := strings.ToUpper(p["algorithm"]); a != "" && a != "MD5" {
				continue
			}
			c := &challenge{realm: p["realm"], nonce: p["nonce"], opaque: p["opaque"]}
			for _, q := range strings.Split(p["qop"], ",") {
				if strings.TrimSpace(q) == "auth" {
					c.qop = "auth"
				}
			}
			return c
		case strings.EqualFold(scheme, "Basic"):
			basic = &challenge{basic: true}
		}
	}
	return basic
}

func (c *challenge) authorize(user, pass, method, uri string) string {
	if c.basic {
		return "Basic " + b64(user+":"+pass)
	}
	h := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
	ha1 := h(user + ":" + c.realm + ":" + pass)
	ha2 := h(method + ":" + uri)
	var b strings.Builder
	fmt.Fprintf(&b, `Digest username="%s", realm="%s", nonce="%s", uri="%s"`, user, c.realm, c.nonce, uri)
	if c.qop != "" {
		c.nc++
		var cn [8]byte
		_, _ = rand.Read(cn[:])
		cnonce := hex.EncodeToString(cn[:])
		nc := fmt.Sprintf("%08x", c.nc)
		fmt.Fprintf(&b, `, response="%s", qop=auth, nc=%s, cnonce="%s"`, h(ha1+":"+c.nonce+":"+nc+":"+cnonce+":auth:"+ha2), nc, cnonce)
	} else {
		fmt.Fprintf(&b, `, response="%s"`, h(ha1+":"+c.nonce+":"+ha2))
	}
	if c.opaque != "" {
		fmt.Fprintf(&b, `, opaque="%s"`, c.opaque)
	}
	return b.String()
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
