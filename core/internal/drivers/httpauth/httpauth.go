// Package httpauth implements HTTP Digest (RFC 7616: MD5, MD5-sess, SHA-256,
// SHA-256-sess, qop=auth) with a Basic fallback as an http.RoundTripper, plus the
// small HTTP helpers every vendor driver shares.
//
// The transport answers a 401 challenge once per request. After the first
// challenge from a host it signs later requests up front, reusing the nonce with
// an increasing nonce count, and refreshes the challenge when the server rejects
// it (stale nonce). It is safe for concurrent use.
package httpauth

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Transport adds Digest or Basic authorization to requests.
type Transport struct {
	// Base performs the requests; nil means http.DefaultTransport.
	Base     http.RoundTripper
	Username string
	Password string

	mu         sync.Mutex
	challenges map[string]*challenge // by scheme://host
}

// New returns a Transport over base.
func New(base http.RoundTripper, username, password string) *Transport {
	return &Transport{Base: base, Username: username, Password: password}
}

type challenge struct {
	scheme    string // "digest" | "basic"
	realm     string
	nonce     string
	opaque    string
	algorithm string // upper case, "" means MD5
	qop       string // "auth" or "" (RFC 2069)
	stale     bool
	nc        uint32
	accepted  bool // a request signed with it succeeded
}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	if req.Header.Get("Authorization") != "" {
		return base.RoundTrip(req)
	}
	getBody, err := replayableBody(req)
	if err != nil {
		return nil, err
	}
	key := req.URL.Scheme + "://" + req.URL.Host

	first := req.Clone(req.Context())
	first.Body = getBody()
	used, h := t.authorize(key, first)
	if used != nil {
		first.Header.Set("Authorization", h)
	}
	resp, err := base.RoundTrip(first)
	if err != nil {
		return resp, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		if used != nil {
			t.markAccepted(used)
		}
		return resp, nil
	}

	ch := parseChallenges(resp.Header.Values("WWW-Authenticate"))
	if ch == nil {
		return resp, nil
	}
	// A signed request was rejected. Sign again with the new challenge only if
	// the nonce went stale, or these credentials already worked with this host
	// (some devices rotate nonces without stale=true). Otherwise the password is
	// wrong: do not try again, or the device counts one more failed login.
	if used != nil && !ch.stale && !t.wasAccepted(used) {
		return resp, nil
	}
	drain(resp)
	t.store(key, ch)

	retry := req.Clone(req.Context())
	retry.Body = getBody()
	used, h = t.authorize(key, retry)
	retry.Header.Set("Authorization", h)
	resp, err = base.RoundTrip(retry)
	if err == nil && resp.StatusCode != http.StatusUnauthorized {
		t.markAccepted(used)
	}
	return resp, err
}

func (t *Transport) markAccepted(c *challenge) {
	t.mu.Lock()
	c.accepted = true
	t.mu.Unlock()
}

func (t *Transport) wasAccepted(c *challenge) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return c.accepted
}

func (t *Transport) store(key string, ch *challenge) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.challenges == nil {
		t.challenges = map[string]*challenge{}
	}
	t.challenges[key] = ch
}

// authorize builds the Authorization header for req from the cached challenge.
// It returns the challenge used, or nil when the host has not challenged yet.
func (t *Transport) authorize(key string, req *http.Request) (*challenge, string) {
	t.mu.Lock()
	ch := t.challenges[key]
	if ch == nil {
		t.mu.Unlock()
		return nil, ""
	}
	c := *ch
	if c.scheme == "digest" && c.qop != "" {
		ch.nc++
		c.nc = ch.nc
	}
	t.mu.Unlock()

	if c.scheme == "basic" {
		return ch, "Basic " + base64.StdEncoding.EncodeToString([]byte(t.Username+":"+t.Password))
	}
	return ch, t.digest(&c, req.Method, req.URL.RequestURI())
}

func (t *Transport) digest(c *challenge, method, uri string) string {
	alg := c.algorithm
	if alg == "" {
		alg = "MD5"
	}
	newHash := md5.New
	if strings.HasPrefix(alg, "SHA-256") {
		newHash = sha256.New
	}
	H := func(s string) string { return hexHash(newHash, s) }

	cnonce := randomHex(16)
	ha1 := H(t.Username + ":" + c.realm + ":" + t.Password)
	if strings.HasSuffix(alg, "-SESS") {
		ha1 = H(ha1 + ":" + c.nonce + ":" + cnonce)
	}
	ha2 := H(method + ":" + uri)
	nc := fmt.Sprintf("%08x", c.nc)

	var response string
	if c.qop == "" {
		response = H(ha1 + ":" + c.nonce + ":" + ha2)
	} else {
		response = H(ha1 + ":" + c.nonce + ":" + nc + ":" + cnonce + ":" + c.qop + ":" + ha2)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `Digest username="%s", realm="%s", nonce="%s", uri="%s"`,
		quote(t.Username), quote(c.realm), quote(c.nonce), quote(uri))
	if c.algorithm != "" {
		fmt.Fprintf(&b, `, algorithm=%s`, c.algorithm)
	}
	fmt.Fprintf(&b, `, response="%s"`, response)
	if c.opaque != "" {
		fmt.Fprintf(&b, `, opaque="%s"`, quote(c.opaque))
	}
	if c.qop != "" {
		fmt.Fprintf(&b, `, qop=%s, nc=%s, cnonce="%s"`, c.qop, nc, cnonce)
	}
	return b.String()
}

// parseChallenges picks the strongest supported challenge:
// Digest SHA-256 over Digest MD5 over Basic. It returns nil if none is usable.
func parseChallenges(values []string) *challenge {
	var best *challenge
	rank := func(c *challenge) int {
		switch {
		case c.scheme == "basic":
			return 1
		case strings.HasPrefix(c.algorithm, "SHA-256"):
			return 3
		default:
			return 2
		}
	}
	for _, v := range values {
		for _, c := range splitChallenges(v) {
			if c == nil {
				continue
			}
			if best == nil || rank(c) > rank(best) {
				best = c
			}
		}
	}
	return best
}

// splitChallenges parses one WWW-Authenticate value, which may hold several
// challenges separated by commas.
func splitChallenges(v string) []*challenge {
	var out []*challenge
	var cur *challenge
	s := strings.TrimSpace(v)
	for s != "" {
		// A token followed by a space (not '=') starts a new challenge.
		tok, rest := nextToken(s)
		rest = strings.TrimLeft(rest, " \t")
		if tok != "" && !strings.HasPrefix(rest, "=") {
			cur = newChallenge(tok)
			out = append(out, cur)
			s = rest
			continue
		}
		if tok == "" {
			s = strings.TrimLeft(s[1:], " \t")
			continue
		}
		// auth-param: tok=value
		rest = strings.TrimLeft(rest[1:], " \t")
		var val string
		if strings.HasPrefix(rest, `"`) {
			val, rest = quotedString(rest)
		} else {
			val, rest = nextToken(rest)
		}
		if cur != nil {
			cur.set(strings.ToLower(tok), val)
		}
		s = strings.TrimLeft(rest, " \t,")
	}
	// Drop unsupported schemes and unsupported digest parameters.
	kept := out[:0]
	for _, c := range out {
		if c.scheme == "" {
			continue
		}
		if c.scheme == "digest" && (c.nonce == "" || !supportedAlg(c.algorithm) || c.qop == "-") {
			continue
		}
		kept = append(kept, c)
	}
	return kept
}

func newChallenge(scheme string) *challenge {
	switch strings.ToLower(scheme) {
	case "digest":
		return &challenge{scheme: "digest"}
	case "basic":
		return &challenge{scheme: "basic"}
	}
	return &challenge{} // unsupported; params are parsed and ignored
}

func (c *challenge) set(k, v string) {
	switch k {
	case "realm":
		c.realm = v
	case "nonce":
		c.nonce = v
	case "opaque":
		c.opaque = v
	case "stale":
		c.stale = strings.EqualFold(v, "true")
	case "algorithm":
		c.algorithm = strings.ToUpper(v)
	case "qop":
		c.qop = "-" // qop given but without "auth": unsupported (auth-int only)
		for q := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(q), "auth") {
				c.qop = "auth"
			}
		}
	}
}

func supportedAlg(a string) bool {
	switch a {
	case "", "MD5", "MD5-SESS", "SHA-256", "SHA-256-SESS":
		return true
	}
	return false
}

func nextToken(s string) (string, string) {
	i := strings.IndexAny(s, " \t,=\"")
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i:]
}

func quotedString(s string) (string, string) {
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 < len(s) {
				i++
				b.WriteByte(s[i])
			}
		case '"':
			return b.String(), s[i+1:]
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String(), ""
}

func quote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

func hexHash(newHash func() hash.Hash, s string) string {
	h := newHash()
	io.WriteString(h, s)
	return hex.EncodeToString(h.Sum(nil))
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// replayableBody returns a function giving a fresh copy of the request body.
func replayableBody(req *http.Request) (func() io.ReadCloser, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return func() io.ReadCloser { return nil }, nil
	}
	if req.GetBody != nil {
		return func() io.ReadCloser {
			b, err := req.GetBody()
			if err != nil {
				return io.NopCloser(errReader{err})
			}
			return b
		}, nil
	}
	data, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, err
	}
	return func() io.ReadCloser { return io.NopCloser(bytes.NewReader(data)) }, nil
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
}
