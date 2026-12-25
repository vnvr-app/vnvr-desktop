package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

// TURNProvider makes ICE servers, TURN included, for a session of hub. It
// must return quickly: the Hub's other messages wait for it.
type TURNProvider interface {
	ICEServers(ctx context.Context, hub string) ([]wire.ICEServer, error)
}

// TURNConfig makes TURN REST credentials, checked by
// coturn (use-auth-secret) or the dev TURN server with the same secret.
type TURNConfig struct {
	Secret string
	TTL    time.Duration // 10 minutes
	// URLs are STUN and TURN URLs; stun: ones are given without credentials.
	URLs []string
}

// HasTURN says whether any turn:/turns: URL is configured.
func (t TURNConfig) HasTURN() bool {
	for _, u := range t.URLs {
		if !strings.HasPrefix(u, "stun:") {
			return t.Secret != ""
		}
	}
	return false
}

// Username is "<expiry>:<hub id>.<session>": coturn and the dev TURN only
// read the expiry before the first ':'; the hub id lets TURN traffic be
// counted per Hub (docs/reference/relay-licence.md).
func Username(expiry time.Time, hub, session string) string {
	return strconv.FormatInt(expiry.Unix(), 10) + ":" + hub + "." + session
}

// HubOf returns the hub id in a TURN username made by Username, or "".
func HubOf(user string) string {
	_, rest, ok := strings.Cut(user, ":")
	if !ok {
		return ""
	}
	hub, _, ok := strings.Cut(rest, ".")
	if !ok || !wire.ValidID(hub) {
		return ""
	}
	return hub
}

// STUNURLs are the stun: URLs, which need no credentials.
func (t TURNConfig) STUNURLs() []string {
	var out []string
	for _, u := range t.URLs {
		if strings.HasPrefix(u, "stun:") {
			out = append(out, u)
		}
	}
	return out
}

// Servers returns the ICE servers for a session of hub: STUN, and TURN with
// short-lived credentials when a secret is set. Whether a Hub gets them at all
// is decided by fromHub (docs/reference/relay-licence.md).
func (t TURNConfig) Servers(hub, session string, now time.Time) []wire.ICEServer {
	stun := t.STUNURLs()
	var turn []string
	for _, u := range t.URLs {
		if !strings.HasPrefix(u, "stun:") {
			turn = append(turn, u)
		}
	}
	out := []wire.ICEServer{}
	if len(stun) > 0 {
		out = append(out, wire.ICEServer{URLs: stun})
	}
	if len(turn) > 0 && t.Secret != "" {
		ttl := t.TTL
		if ttl <= 0 {
			ttl = 10 * time.Minute
		}
		user := Username(now.Add(ttl), hub, session)
		out = append(out, wire.ICEServer{URLs: turn, Username: user, Credential: Credential(t.Secret, user)})
	}
	return out
}

// Credential is base64(HMAC-SHA1(secret, username)).
func Credential(secret, user string) string {
	m := hmac.New(sha1.New, []byte(secret))
	m.Write([]byte(user))
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

// ipKey is what per-address limits count: an IPv4 address, or the /64 of an
// IPv6 one (a single line has that many addresses).
func ipKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.Unmap()
	if a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

// pairPerMin is one address's share of a Hub's budget of n a minute: an
// eighth, but never too little to connect a few times (0 = no limit).
func pairPerMin(n int) int {
	if n <= 0 {
		return 0
	}
	return max(n/8, 5)
}

// Bounds of knownClients.
const (
	knownPerHub  = 32
	knownHubs    = 50_000
	knownKeptFor = 30 * 24 * time.Hour
)

// knownClients remembers, in memory, the addresses each Hub accepted a
// session from: the only proof the relay has that an address is not a
// stranger to the Hub.
type knownClients struct {
	now func() time.Time
	mu  sync.Mutex
	m   map[string]map[string]time.Time // hub id -> ipKey -> last accept
}

func newKnownClients(now func() time.Time) *knownClients {
	return &knownClients{now: now, m: map[string]map[string]time.Time{}}
}

func (k *knownClients) has(hub, ip string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	t, ok := k.m[hub][ip]
	return ok && k.now().Sub(t) < knownKeptFor
}

func (k *knownClients) add(hub, ip string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	h := k.m[hub]
	if h == nil {
		if len(k.m) >= knownHubs {
			// Full: forget the expired ones; if none are, do not remember.
			for id, ips := range k.m {
				for a, t := range ips {
					if now.Sub(t) >= knownKeptFor {
						delete(ips, a)
					}
				}
				if len(ips) == 0 {
					delete(k.m, id)
				}
			}
			if len(k.m) >= knownHubs {
				return
			}
		}
		h = map[string]time.Time{}
		k.m[hub] = h
	}
	if _, ok := h[ip]; !ok && len(h) >= knownPerHub {
		oldest := ""
		for a, t := range h {
			if oldest == "" || t.Before(h[oldest]) {
				oldest = a
			}
		}
		delete(h, oldest)
	}
	h[ip] = now
}

// limiter allows n events per minute per key (sliding window). n <= 0: no limit.
type limiter struct {
	n   int
	now func() time.Time
	mu  sync.Mutex
	m   map[string][]time.Time
	gc  time.Time
}

func newLimiter(n int, now func() time.Time) *limiter {
	return &limiter{n: n, now: now, m: map[string][]time.Time{}}
}

func (l *limiter) allow(key string) bool {
	if l.n <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.gc) > time.Minute {
		for k, ts := range l.m {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) > time.Minute {
				delete(l.m, k)
			}
		}
		l.gc = now
	}
	ts := l.m[key]
	i := 0
	for i < len(ts) && now.Sub(ts[i]) >= time.Minute {
		i++
	}
	ts = ts[i:]
	if len(ts) >= l.n {
		l.m[key] = ts
		return false
	}
	l.m[key] = append(ts, now)
	return true
}
