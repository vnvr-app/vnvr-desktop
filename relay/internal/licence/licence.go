// Package licence is the VNVR Cloud licence token (docs/reference/relay-licence.md): a small signed statement "this Hub has this plan with these TURN caps
// until this date", issued by VNVR with an Ed25519 key and checked offline by
// the relay with the public key. No account, no call home.
//
// Format: "vnvr1." + B64(payload JSON) + "." + B64(Ed25519 signature)
// where the signature covers Prefix + the payload bytes exactly as encoded.
package licence

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Version tag at the start of every token.
const Version = "vnvr1"

// Prefix is signed before the payload (domain separation).
const Prefix = "vnvr-licence-v1\n"

// MaxToken bounds a token (it rides in the relay auth message).
const MaxToken = 2048

// Claims is what a licence says.
type Claims struct {
	ID   string `json:"id"`   // licence id, for support and revocation lists
	Hub  string `json:"hub"`  // hub id the licence is bound to
	Plan string `json:"plan"` // "cloud"
	// TURNBytes is the monthly TURN cap in bytes (0 = unlimited).
	TURNBytes int64 `json:"turnBytes"`
	// TURNSessions is the concurrent TURN session cap (0 = unlimited).
	TURNSessions int   `json:"turnSessions"`
	IssuedAt     int64 `json:"iat"`
	// Account is whose plan this is ("" for a licence bound to the Hub only):
	// its Hubs share one TURN allowance.
	Account string `json:"acct,omitempty"`
	Expires int64  `json:"exp"`
}

// Errors from Verify. The relay reports them to the Hub as a status word.
var (
	ErrFormat    = errors.New("licence: not a licence key")
	ErrSignature = errors.New("licence: signature does not match")
	ErrExpired   = errors.New("licence: expired")
	ErrWrongHub  = errors.New("licence: issued for another Hub")
	ErrRevoked   = errors.New("licence: revoked")
)

// Status is the word for err: "ok", "invalid", "expired", "wrong_hub" or "revoked".
func Status(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ErrExpired):
		return "expired"
	case errors.Is(err, ErrWrongHub):
		return "wrong_hub"
	case errors.Is(err, ErrRevoked):
		return "revoked"
	}
	return "invalid"
}

var b64 = base64.RawURLEncoding

// Sign makes a token.
func Sign(key ed25519.PrivateKey, c Claims) (string, error) {
	if c.Hub == "" || c.Plan == "" || c.Expires == 0 {
		return "", errors.New("licence: hub, plan and exp are required")
	}
	p, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	sig := ed25519.Sign(key, append([]byte(Prefix), p...))
	return Version + "." + b64.EncodeToString(p) + "." + b64.EncodeToString(sig), nil
}

// Parse reads the claims without checking the signature (the Hub uses it to
// show what was pasted; only the relay's Verify decides).
func Parse(token string) (Claims, []byte, []byte, error) {
	var c Claims
	token = strings.TrimSpace(token)
	if len(token) > MaxToken {
		return c, nil, nil, ErrFormat
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 || parts[0] != Version {
		return c, nil, nil, ErrFormat
	}
	p, err1 := b64.DecodeString(parts[1])
	sig, err2 := b64.DecodeString(parts[2])
	if err1 != nil || err2 != nil || len(sig) != ed25519.SignatureSize {
		return c, nil, nil, ErrFormat
	}
	if json.Unmarshal(p, &c) != nil || c.Hub == "" || c.Plan == "" || c.Expires == 0 ||
		c.TURNBytes < 0 || c.TURNSessions < 0 {
		return c, nil, nil, ErrFormat
	}
	return c, p, sig, nil
}

// Verify checks the token against any of keys, the hub id and the time.
// The claims are returned whenever the signature is good, even if expired.
func Verify(token string, keys []ed25519.PublicKey, hub string, now time.Time) (Claims, error) {
	c, p, sig, err := Parse(token)
	if err != nil {
		return Claims{}, err
	}
	msg := append([]byte(Prefix), p...)
	ok := false
	for _, k := range keys {
		if len(k) == ed25519.PublicKeySize && ed25519.Verify(k, msg, sig) {
			ok = true
			break
		}
	}
	if !ok {
		return Claims{}, ErrSignature
	}
	if c.Hub != hub {
		return c, ErrWrongHub
	}
	if now.Unix() >= c.Expires {
		return c, ErrExpired
	}
	return c, nil
}

// ParsePublicKeys reads a comma-separated list of base64url (or std base64)
// Ed25519 public keys, so a key can be rotated without downtime.
func ParsePublicKeys(s string) ([]ed25519.PublicKey, error) {
	var out []ed25519.PublicKey
	for _, f := range strings.Split(s, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		b, err := b64.DecodeString(strings.TrimRight(f, "="))
		if err != nil {
			b, err = base64.StdEncoding.DecodeString(f)
		}
		if err != nil || len(b) != ed25519.PublicKeySize {
			return nil, errors.New("licence: a public key is not 32 bytes of base64")
		}
		out = append(out, ed25519.PublicKey(b))
	}
	return out, nil
}

// EncodeKey is how keys are written (base64url, no padding).
func EncodeKey(b []byte) string { return b64.EncodeToString(b) }
