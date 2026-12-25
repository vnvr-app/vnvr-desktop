// Package proto is the wire contract of VNVR Hub remote access
// (docs/reference/hub-protocol.md): identifiers, the pairing link, the HTTPS
// pairing API, sealed signaling packets, relay messages, DataChannel messages
// and the remote method table. Hub, client and relay all import it, so the
// protocol is defined in one place. Keep it in sync with the spec.
package proto

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// Version is the protocol version spoken in every layer (link v=, relay
// challenge, sealed packet v, DataChannel hello).
const Version = 1

// idEncoding is RFC 4648 base32 without padding, lower case.
var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// ID is the short identifier of a public key: the first 16 characters of the
// lower-case base32 of its SHA-256. hub_id and client ids are both IDs.
func ID(pub ed25519.PublicKey) string {
	h := sha256.Sum256(pub)
	return strings.ToLower(idEncoding.EncodeToString(h[:]))[:16]
}

// ValidID reports whether s looks like an ID (16 base32 characters).
func ValidID(s string) bool {
	if len(s) != 16 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z') && !(c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}

// B64 encodes bytes the way every binary field of the protocol is encoded:
// base64url without padding.
func B64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// UnB64 decodes a B64 string and checks its length when n > 0.
func UnB64(s string, n int) ([]byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("proto: bad base64")
	}
	if n > 0 && len(b) != n {
		return nil, fmt.Errorf("proto: want %d bytes, got %d", n, len(b))
	}
	return b, nil
}

// PublicKey decodes a B64 Ed25519 public key.
func PublicKey(s string) (ed25519.PublicKey, error) {
	b, err := UnB64(s, ed25519.PublicKeySize)
	if err != nil {
		return nil, err
	}
	return ed25519.PublicKey(b), nil
}
