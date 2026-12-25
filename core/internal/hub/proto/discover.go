package proto

import (
	"bytes"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// LAN discovery of Hubs (docs/reference/hub-discovery.md): a client
// broadcasts a fixed-size query with a random nonce on UDP DiscoverPort and
// each Hub answers by unicast with its identity, signed over that nonce. The
// answer is never longer than the query, so a Hub cannot be used to amplify
// traffic.

// DiscoverPort is the UDP port Hubs listen on for discovery queries.
const DiscoverPort = 47321

// DiscoverQuerySize is the exact size of a query datagram; answers are at
// most this long.
const DiscoverQuerySize = 256

// DiscoverNonceSize is the size of the query nonce.
const DiscoverNonceSize = 16

// MDNSService is the DNS-SD service type Hubs advertise.
const MDNSService = "_vnvr._tcp"

var (
	discoverQueryMagic  = []byte("VNVR?")
	discoverAnswerMagic = []byte("VNVR!")
	discoverSigContext  = []byte("vnvr-disc-v1\n")
)

// DiscoverInfo is what a Hub tells about itself.
type DiscoverInfo struct {
	V    int    `json:"v"`
	ID   string `json:"id"`
	PK   string `json:"pk"`
	Name string `json:"n"`
	// Port is the direct signaling port; 0 until the Hub has one.
	Port int `json:"port,omitempty"`
	// Headscale is true when this Hub is a Headscale server.
	Headscale bool `json:"hs,omitempty"`
}

// ErrDiscover is returned for a datagram that is not a valid query or answer.
var ErrDiscover = errors.New("proto: not a valid discovery datagram")

// DiscoverQuery builds a query datagram for nonce.
func DiscoverQuery(nonce []byte) ([]byte, error) {
	if len(nonce) != DiscoverNonceSize {
		return nil, ErrDiscover
	}
	q := make([]byte, DiscoverQuerySize)
	copy(q, discoverQueryMagic)
	q[len(discoverQueryMagic)] = Version
	copy(q[len(discoverQueryMagic)+1:], nonce)
	return q, nil
}

// ParseDiscoverQuery returns the nonce of a query datagram. Datagrams of any
// other size are rejected, so answers can never be larger than what asked.
func ParseDiscoverQuery(b []byte) ([]byte, error) {
	h := len(discoverQueryMagic)
	if len(b) != DiscoverQuerySize || !bytes.Equal(b[:h], discoverQueryMagic) || b[h] != Version {
		return nil, ErrDiscover
	}
	return b[h+1 : h+1+DiscoverNonceSize], nil
}

// discoverSigned is the message a Hub signs.
func discoverSigned(nonce, body []byte) []byte {
	m := make([]byte, 0, len(discoverSigContext)+len(nonce)+len(body))
	m = append(m, discoverSigContext...)
	m = append(m, nonce...)
	return append(m, body...)
}

// answerOverhead is magic, version, body length and signature.
var answerOverhead = len(discoverAnswerMagic) + 1 + 2 + ed25519.SignatureSize

// DiscoverAnswer builds the signed answer of the Hub key to a query with
// nonce. info.ID, PK and V are filled from key; the name is shortened (at a
// UTF-8 boundary) until the answer fits in DiscoverQuerySize.
func DiscoverAnswer(key ed25519.PrivateKey, nonce []byte, info DiscoverInfo) ([]byte, error) {
	if len(nonce) != DiscoverNonceSize {
		return nil, ErrDiscover
	}
	pub := key.Public().(ed25519.PublicKey)
	info.V, info.ID, info.PK = Version, ID(pub), B64(pub)
	var body []byte
	for {
		var err error
		if body, err = json.Marshal(info); err != nil {
			return nil, err
		}
		if answerOverhead+len(body) <= DiscoverQuerySize {
			break
		}
		if info.Name == "" {
			return nil, ErrDiscover
		}
		info.Name = trimRune(info.Name)
	}
	a := make([]byte, 0, answerOverhead+len(body))
	a = append(a, discoverAnswerMagic...)
	a = append(a, Version)
	a = binary.BigEndian.AppendUint16(a, uint16(len(body)))
	a = append(a, body...)
	return append(a, ed25519.Sign(key, discoverSigned(nonce, body))...), nil
}

// trimRune drops the last rune of s.
func trimRune(s string) string {
	_, n := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-n]
}

// ParseDiscoverAnswer checks an answer to the query with nonce: the
// signature over nonce and body, and that the ID is the ID of the key. It
// returns the Hub's info and public key.
func ParseDiscoverAnswer(b, nonce []byte) (DiscoverInfo, ed25519.PublicKey, error) {
	var info DiscoverInfo
	h := len(discoverAnswerMagic)
	if len(b) < answerOverhead || len(b) > DiscoverQuerySize ||
		!bytes.Equal(b[:h], discoverAnswerMagic) || b[h] != Version {
		return info, nil, ErrDiscover
	}
	n := int(binary.BigEndian.Uint16(b[h+1:]))
	if h+3+n+ed25519.SignatureSize != len(b) {
		return info, nil, ErrDiscover
	}
	body := b[h+3 : h+3+n]
	sig := b[h+3+n:]
	if err := json.Unmarshal(body, &info); err != nil || info.V != Version {
		return info, nil, ErrDiscover
	}
	pub, err := UnB64(info.PK, ed25519.PublicKeySize)
	if err != nil || ID(pub) != info.ID {
		return info, nil, ErrDiscover
	}
	if !ed25519.Verify(pub, discoverSigned(nonce, body), sig) {
		return info, nil, ErrDiscover
	}
	if info.Port < 0 || info.Port > 65535 {
		return info, nil, ErrDiscover
	}
	return info, ed25519.PublicKey(pub), nil
}
