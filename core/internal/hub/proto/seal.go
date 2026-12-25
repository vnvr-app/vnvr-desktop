package proto

import (
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/sha512"
	"errors"
	"io"
	"sync"
	"time"

	"filippo.io/edwards25519"
	"golang.org/x/crypto/chacha20poly1305"
)

// Packet is a sealed signaling packet. The relay reads To and From to route
// it and nothing else: CT is XChaCha20-Poly1305 under a key only the
// recipient can derive, and Sig is the sender's Ed25519 signature over
// every other field, so the relay can neither read nor change it.
type Packet struct {
	V     int    `json:"v"`
	To    string `json:"to"`    // ID of the recipient key
	From  string `json:"from"`  // ID of the sender key
	PK    string `json:"pk"`    // sender Ed25519 public key (B64)
	Eph   string `json:"eph"`   // ephemeral X25519 public key (B64)
	Nonce string `json:"nonce"` // 24 bytes (B64); also the replay key
	CT    string `json:"ct"`    // ciphertext + tag (B64)
	Sig   string `json:"sig"`   // Ed25519 over SealSigned(...)
}

// Seal errors.
var (
	ErrBadSignature = errors.New("proto: bad signature")
	ErrBadPacket    = errors.New("proto: malformed packet")
	ErrNotForMe     = errors.New("proto: packet for another key")
	ErrDecrypt      = errors.New("proto: cannot decrypt")
)

// sealLabel is the domain label of signaling packets. Other users of the
// Packet structure pass their own to SealAs and OpenAs, so a packet of one
// protocol never verifies or decrypts in another.
const sealLabel = "vnvr-seal-v1"

// SealSigned is what the sender signs; the same bytes minus CT are the AEAD
// additional data.
func SealSigned(to, from string, eph, nonce, ct []byte) []byte {
	return sealSigned(sealLabel, to, from, eph, nonce, ct)
}

func sealSigned(label, to, from string, eph, nonce, ct []byte) []byte {
	m := make([]byte, 0, 64+len(eph)+len(nonce)+len(ct))
	m = append(m, label...)
	m = append(m, '\n')
	m = append(m, to...)
	m = append(m, '\n')
	m = append(m, from...)
	m = append(m, '\n')
	m = append(m, eph...)
	m = append(m, nonce...)
	return append(m, ct...)
}

// Seal encrypts payload to recipient and signs it with sender. rnd supplies
// the ephemeral key and nonce (crypto/rand.Reader; tests pass a fixed stream).
func Seal(sender ed25519.PrivateKey, recipient ed25519.PublicKey, payload []byte, rnd io.Reader) (*Packet, error) {
	return SealAs(sealLabel, sender, recipient, payload, rnd)
}

// SealAs is Seal under another domain label, used in the key derivation, the
// additional data and the signature.
func SealAs(label string, sender ed25519.PrivateKey, recipient ed25519.PublicKey, payload []byte, rnd io.Reader) (*Packet, error) {
	rx, err := X25519Public(recipient)
	if err != nil {
		return nil, err
	}
	var seed [32]byte
	if _, err := io.ReadFull(rnd, seed[:]); err != nil {
		return nil, err
	}
	eph, err := ecdh.X25519().NewPrivateKey(seed[:])
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	if _, err := io.ReadFull(rnd, nonce); err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(rx)
	if err != nil {
		return nil, err
	}
	ephPub := eph.PublicKey().Bytes()
	key, err := sealKey(label, shared, ephPub, rx.Bytes())
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	senderPub := sender.Public().(ed25519.PublicKey)
	to, from := ID(recipient), ID(senderPub)
	ct := aead.Seal(nil, nonce, payload, sealSigned(label, to, from, ephPub, nonce, nil))
	return &Packet{
		V: Version, To: to, From: from, PK: B64(senderPub),
		Eph: B64(ephPub), Nonce: B64(nonce), CT: B64(ct),
		Sig: B64(ed25519.Sign(sender, sealSigned(label, to, from, ephPub, nonce, ct))),
	}, nil
}

// Open checks the signature, that the packet is for recipient, and
// decrypts. It returns the payload and the sender key; the caller decides
// whether that key is trusted (paired client, or the pinned Hub key).
func Open(recipient ed25519.PrivateKey, p *Packet) ([]byte, ed25519.PublicKey, error) {
	return OpenAs(sealLabel, recipient, p)
}

// OpenAs is Open for a packet made by SealAs with the same label.
func OpenAs(label string, recipient ed25519.PrivateKey, p *Packet) ([]byte, ed25519.PublicKey, error) {
	if p == nil || p.V != Version {
		return nil, nil, ErrBadPacket
	}
	spk, err := PublicKey(p.PK)
	if err != nil || ID(spk) != p.From {
		return nil, nil, ErrBadPacket
	}
	eph, err1 := UnB64(p.Eph, 32)
	nonce, err2 := UnB64(p.Nonce, chacha20poly1305.NonceSizeX)
	ct, err3 := UnB64(p.CT, 0)
	sig, err4 := UnB64(p.Sig, ed25519.SignatureSize)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return nil, nil, ErrBadPacket
	}
	if !ed25519.Verify(spk, sealSigned(label, p.To, p.From, eph, nonce, ct), sig) {
		return nil, nil, ErrBadSignature
	}
	rpub := recipient.Public().(ed25519.PublicKey)
	if p.To != ID(rpub) {
		return nil, nil, ErrNotForMe
	}
	rx, err := X25519Private(recipient)
	if err != nil {
		return nil, nil, err
	}
	ep, err := ecdh.X25519().NewPublicKey(eph)
	if err != nil {
		return nil, nil, ErrBadPacket
	}
	shared, err := rx.ECDH(ep)
	if err != nil {
		return nil, nil, ErrDecrypt
	}
	key, err := sealKey(label, shared, eph, rx.PublicKey().Bytes())
	if err != nil {
		return nil, nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, nil, err
	}
	pt, err := aead.Open(nil, nonce, ct, sealSigned(label, p.To, p.From, eph, nonce, nil))
	if err != nil {
		return nil, nil, ErrDecrypt
	}
	return pt, spk, nil
}

func sealKey(label string, shared, ephPub, rcptPub []byte) ([]byte, error) {
	salt := append(append([]byte{}, ephPub...), rcptPub...)
	return hkdf.Key(sha256.New, shared, salt, label, chacha20poly1305.KeySize)
}

// X25519Public converts an Ed25519 public key to its X25519 (Montgomery) form.
func X25519Public(pub ed25519.PublicKey) (*ecdh.PublicKey, error) {
	if len(pub) != ed25519.PublicKeySize {
		return nil, ErrBadPacket
	}
	p, err := new(edwards25519.Point).SetBytes(pub)
	if err != nil {
		return nil, ErrBadPacket
	}
	return ecdh.X25519().NewPublicKey(p.BytesMontgomery())
}

// X25519Private converts an Ed25519 private key to the matching X25519 key
// (RFC 8032 §5.1.5: the clamped low half of SHA-512 of the seed).
func X25519Private(priv ed25519.PrivateKey) (*ecdh.PrivateKey, error) {
	h := sha512.Sum512(priv.Seed())
	return ecdh.X25519().NewPrivateKey(h[:32])
}

// MaxSkew is how far a signaling timestamp may be from the receiver's clock.
const MaxSkew = 60 * time.Second

// ErrClock means the sender's clock is too far from ours.
var ErrClock = errors.New("proto: clock skew over 60 s")

// CheckTime rejects a timestamp (unix seconds) more than MaxSkew from now.
func CheckTime(ts int64, now time.Time) error {
	d := now.Sub(time.Unix(ts, 0))
	if d > MaxSkew || d < -MaxSkew {
		return ErrClock
	}
	return nil
}

// ErrReplay means a packet nonce was seen before.
var ErrReplay = errors.New("proto: replayed packet")

// Replay remembers nonces for twice MaxSkew, so a packet replayed later than
// that fails CheckTime instead.
type Replay struct {
	mu   sync.Mutex
	seen map[string]time.Time
	last time.Time
}

// Check records nonce and fails if it was seen before.
func (r *Replay) Check(nonce string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.seen == nil {
		r.seen = map[string]time.Time{}
	}
	if now.Sub(r.last) > MaxSkew {
		for k, t := range r.seen {
			if now.Sub(t) > 2*MaxSkew {
				delete(r.seen, k)
			}
		}
		r.last = now
	}
	if _, ok := r.seen[nonce]; ok {
		return ErrReplay
	}
	r.seen[nonce] = now
	return nil
}
