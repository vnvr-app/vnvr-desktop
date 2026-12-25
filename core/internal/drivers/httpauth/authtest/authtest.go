// Package authtest provides an http.Handler that enforces Digest or Basic
// authentication like a camera does, for driver tests.
package authtest

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// Handler checks credentials before passing a request to Next.
type Handler struct {
	User, Pass string
	Realm      string
	// Algorithm is "MD5" (default), "SHA-256", "MD5-sess" or "SHA-256-sess".
	Algorithm string
	// Basic makes the handler ask for Basic instead of Digest.
	Basic bool
	// Both offers SHA-256 and MD5 challenges (and accepts either).
	Both bool
	// Reject, when set, answers a request with wrong credentials instead of the
	// default 401 challenge (for example a locked-account response).
	Reject func(w http.ResponseWriter, r *http.Request)
	Next   http.Handler
	// MaxNC, when set, makes a nonce stale after that many uses.
	MaxNC uint32

	mu         sync.Mutex
	nonces     map[string]map[uint32]bool // nonce -> nonce counts seen
	Challenges int                        // 401 challenges sent
	Failures   int                        // requests with wrong credentials
	Accepted   int
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if auth == "" {
		h.challenge(w, false)
		return
	}
	ok, stale := h.check(r, auth)
	if stale {
		h.challenge(w, true)
		return
	}
	if !ok {
		h.mu.Lock()
		h.Failures++
		h.mu.Unlock()
		if h.Reject != nil {
			h.Reject(w, r)
			return
		}
		h.challenge(w, false)
		return
	}
	h.mu.Lock()
	h.Accepted++
	h.mu.Unlock()
	h.Next.ServeHTTP(w, r)
}

// Stats returns challenges, failures and accepted counts.
func (h *Handler) Stats() (challenges, failures, accepted int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.Challenges, h.Failures, h.Accepted
}

func (h *Handler) realm() string {
	if h.Realm == "" {
		return "test-device"
	}
	return h.Realm
}

func (h *Handler) challenge(w http.ResponseWriter, stale bool) {
	h.mu.Lock()
	h.Challenges++
	if h.nonces == nil {
		h.nonces = map[string]map[uint32]bool{}
	}
	nonce := randHex(12)
	h.nonces[nonce] = map[uint32]bool{}
	h.mu.Unlock()

	if h.Basic {
		w.Header().Add("WWW-Authenticate", fmt.Sprintf(`Basic realm="%s"`, h.realm()))
	} else {
		algs := []string{h.alg()}
		if h.Both {
			algs = []string{"SHA-256", "MD5"}
		}
		for _, a := range algs {
			v := fmt.Sprintf(`Digest realm="%s", qop="auth", nonce="%s", opaque="0123abcd", algorithm=%s`, h.realm(), nonce, a)
			if stale {
				v += ", stale=true"
			}
			w.Header().Add("WWW-Authenticate", v)
		}
	}
	w.WriteHeader(http.StatusUnauthorized)
	io.WriteString(w, "Unauthorized")
}

func (h *Handler) alg() string {
	if h.Algorithm == "" {
		return "MD5"
	}
	return h.Algorithm
}

// check returns ok when the credentials are right, stale when the nonce is
// unknown, expired, or its nonce count was already used.
func (h *Handler) check(r *http.Request, auth string) (ok, stale bool) {
	if h.Basic {
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte(h.User+":"+h.Pass))
		return auth == want, false
	}
	scheme, rest, _ := strings.Cut(auth, " ")
	if !strings.EqualFold(scheme, "Digest") {
		return false, false
	}
	p := parseParams(rest)
	alg := p["algorithm"]
	if alg == "" {
		alg = "MD5"
	}
	if !h.Both && !strings.EqualFold(alg, h.alg()) {
		return false, false
	}
	if p["uri"] != r.URL.RequestURI() || p["realm"] != h.realm() || p["opaque"] != "0123abcd" {
		return false, false
	}
	nc64, err := strconv.ParseUint(p["nc"], 16, 32)
	if err != nil || p["qop"] != "auth" || p["cnonce"] == "" {
		return false, false
	}
	nc := uint32(nc64)

	h.mu.Lock()
	seen, known := h.nonces[p["nonce"]]
	// A replayed nonce count, an unknown nonce or an expired one is stale.
	if !known || nc == 0 || seen[nc] || (h.MaxNC > 0 && nc > h.MaxNC) {
		h.mu.Unlock()
		return false, true
	}
	seen[nc] = true
	h.mu.Unlock()

	newHash := md5.New
	if strings.HasPrefix(strings.ToUpper(alg), "SHA-256") {
		newHash = sha256.New
	}
	H := func(s string) string { return hexHash(newHash, s) }
	ha1 := H(p["username"] + ":" + h.realm() + ":" + h.Pass)
	if strings.HasSuffix(strings.ToUpper(alg), "-SESS") {
		ha1 = H(ha1 + ":" + p["nonce"] + ":" + p["cnonce"])
	}
	ha2 := H(r.Method + ":" + p["uri"])
	want := H(ha1 + ":" + p["nonce"] + ":" + p["nc"] + ":" + p["cnonce"] + ":auth:" + ha2)
	return p["username"] == h.User && p["response"] == want, false
}

func parseParams(s string) map[string]string {
	out := map[string]string{}
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimLeft(s, " ,") {
		k, rest, found := strings.Cut(s, "=")
		if !found {
			break
		}
		k = strings.ToLower(strings.TrimSpace(k))
		var v string
		if strings.HasPrefix(rest, `"`) {
			var b strings.Builder
			i := 1
			for ; i < len(rest) && rest[i] != '"'; i++ {
				if rest[i] == '\\' && i+1 < len(rest) {
					i++
				}
				b.WriteByte(rest[i])
			}
			v = b.String()
			if i < len(rest) {
				i++
			}
			s = rest[i:]
		} else {
			v, s, _ = strings.Cut(rest, ",")
			v = strings.TrimSpace(v)
		}
		out[k] = v
	}
	return out
}

func hexHash(newHash func() hash.Hash, s string) string {
	h := newHash()
	io.WriteString(h, s)
	return hex.EncodeToString(h.Sum(nil))
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Files serves fixture bodies by request path (with query, if the key has one).
// Keys are "METHOD /path?query" or "/path?query" (any method).
type Files map[string]Reply

// Reply is one canned response.
type Reply struct {
	Status      int // 0 means 200
	ContentType string
	Body        []byte
}

func (f Files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	keys := []string{r.Method + " " + r.URL.RequestURI(), r.URL.RequestURI(), r.Method + " " + r.URL.Path, r.URL.Path}
	for _, k := range keys {
		if rep, ok := f[k]; ok {
			if rep.ContentType != "" {
				w.Header().Set("Content-Type", rep.ContentType)
			}
			if rep.Status != 0 {
				w.WriteHeader(rep.Status)
			}
			w.Write(rep.Body)
			return
		}
	}
	http.NotFound(w, r)
}
