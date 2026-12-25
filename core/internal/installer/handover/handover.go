// Package handover is the installer handover protocol, version 1
// (docs/reference/handover.md): the receive code a customer shows, the
// sealed package an installer makes for it, and the two fingerprints people
// compare. The package reuses docs/reference/hub-protocol.md's Packet under its own domain
// label, so it cannot be swapped with signaling packets.
package handover

import (
	"bytes"
	"compress/gzip"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

const (
	// Label is the domain label of the package (HKDF, AAD and signature).
	Label = "vnvr-handover-v1"
	// Version of the link and the payload.
	Version = 1
	// Type of the payload.
	Type = "handover"

	// PackageTTL is how long a package can be accepted.
	PackageTTL = 24 * time.Hour
	// DefaultCodeTTL is a receive code shown as a QR; MaxCodeTTL one sent as a link.
	DefaultCodeTTL = 10 * time.Minute
	MaxCodeTTL     = 24 * time.Hour
	// ClockSlack is the clock difference tolerated between the two devices.
	ClockSlack = 10 * time.Minute

	MaxPayload  = 256 << 10 // bytes of JSON
	MaxProjects = 20
	MaxDevices  = 256
	// MaxPacket bounds the .vnvrh file or link that is read at all.
	MaxPacket = 1 << 20
	// MaxQRLink is the longest link shown as a QR; larger packages go as a file.
	MaxQRLink = 1800

	maxName = 64
	maxLAN  = 8

	receivePrefix  = "vnvr://receive?"
	handoverPrefix = "vnvr://handover?"
)

// Errors. The messages are English keys the app translates.
var (
	ErrLink        = errors.New("This is not a VNVR receive code")
	ErrNewer       = errors.New("This code or package is from a newer VNVR. Update the app.")
	ErrCodeExpired = errors.New("The receive code has expired")
	ErrDamaged     = errors.New("The handover package is damaged or not a handover package")
	ErrSignature   = errors.New("The handover package has a wrong signature")
	ErrRecipient   = errors.New("The handover package was made for another receive code")
	ErrExpired     = errors.New("The handover package has expired")
	ErrTooLarge    = errors.New("Too much to hand over at once. Choose fewer projects or devices.")
)

// Payload is the plaintext of a package.
type Payload struct {
	V         int       `json:"v"`
	Type      string    `json:"type"`
	TS        int64     `json:"ts"`
	Exp       int64     `json:"exp"`
	Installer Installer `json:"installer"`
	Projects  []Project `json:"projects"`
}

// Installer is who made the package (shown only).
type Installer struct {
	Name          string `json:"name"`
	Phone         string `json:"phone,omitempty"`
	KeepsPassword bool   `json:"keepsPassword"`
}

// Project is one site of the customer.
type Project struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Address       string   `json:"address,omitempty"`
	Revision      int      `json:"revision"`
	WarrantyUntil string   `json:"warrantyUntil,omitempty"` // YYYY-MM-DD
	Devices       []Device `json:"devices"`
	Removed       []string `json:"removed"`
}

// Device is one camera or recorder with what is needed to reach it.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Link     string    `json:"link"` // "p2p" or "address"
	Vendor   string    `json:"vendor"`
	Serial   string    `json:"serial,omitempty"`
	Host     *string   `json:"host"`
	Port     *int      `json:"port"`
	RTSPPort *int      `json:"rtspPort"`
	User     string    `json:"user"`
	Password string    `json:"password"`
	Channels []Channel `json:"channels,omitempty"`
}

// Channel names one channel of a device.
type Channel struct {
	N    int    `json:"n"`
	Name string `json:"name"`
}

// ---- receive code ----

// ReceiveLink is the code the receiving device shows:
//
//	vnvr://receive?v=1&pk=<key>&exp=<unix>&n=<device name>[&lan=<ip:port>…]
type ReceiveLink struct {
	Pub  ed25519.PublicKey
	Exp  int64
	Name string
	// LAN is set by a desktop waiting for the package on the local network.
	LAN []string
}

// Clip cuts s to at most n bytes without splitting a character.
func Clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// String encodes the link.
func (l ReceiveLink) String() string {
	q := url.Values{}
	q.Set("v", strconv.Itoa(Version))
	q.Set("pk", proto.B64(l.Pub))
	q.Set("exp", strconv.FormatInt(l.Exp, 10))
	if l.Name != "" {
		q.Set("n", Clip(l.Name, maxName))
	}
	for _, a := range l.LAN {
		q.Add("lan", a)
	}
	return receivePrefix + q.Encode()
}

// ParseReceiveLink decodes a receive code and checks that it is still valid.
func ParseReceiveLink(s string, now time.Time) (ReceiveLink, error) {
	var l ReceiveLink
	s = strings.TrimSpace(s)
	rest, ok := strings.CutPrefix(s, receivePrefix)
	if !ok || len(s) > 4096 {
		return l, ErrLink
	}
	q, err := url.ParseQuery(rest)
	if err != nil {
		return l, ErrLink
	}
	if v := q.Get("v"); v != strconv.Itoa(Version) {
		if n, err := strconv.Atoi(v); err == nil && n > Version {
			return l, ErrNewer
		}
		return l, ErrLink
	}
	if l.Pub, err = proto.PublicKey(q.Get("pk")); err != nil || !usable(l.Pub) {
		return l, ErrLink
	}
	if l.Exp, err = strconv.ParseInt(q.Get("exp"), 10, 64); err != nil {
		return l, ErrLink
	}
	l.Name = Clip(CleanText(q.Get("n"), maxName), maxName)
	for _, a := range q["lan"] {
		if !localAddr(a) {
			return l, ErrLink
		}
		l.LAN = append(l.LAN, a)
	}
	if len(l.LAN) > maxLAN {
		return l, ErrLink
	}
	if now.Unix() > l.Exp {
		return l, ErrCodeExpired
	}
	// No receive code lives longer than MaxCodeTTL. Compared as integers: a
	// time.Duration would overflow on a huge exp.
	if l.Exp > now.Unix()+int64((MaxCodeTTL+ClockSlack)/time.Second) {
		return l, ErrLink
	}
	return l, nil
}

// usable reports whether pub can be sealed to: a point on the curve that
// does not give an all-zero shared secret.
func usable(pub ed25519.PublicKey) bool {
	rx, err := proto.X25519Public(pub)
	if err != nil {
		return false
	}
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return false
	}
	_, err = k.ECDH(rx)
	return err == nil
}

// localAddr accepts ip:port with a private or link-local address.
func localAddr(a string) bool {
	h, p, err := net.SplitHostPort(a)
	if err != nil {
		return false
	}
	if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
		return false
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// NewReceiveCode makes a temporary key for one handover. secret is the key's
// seed (B64): the app keeps it in secure storage until the code expires or
// the package is accepted, and passes it to Open.
func NewReceiveCode(name string, ttl time.Duration, now time.Time) (ReceiveLink, string, error) {
	if ttl <= 0 {
		ttl = DefaultCodeTTL
	}
	ttl = min(ttl, MaxCodeTTL)
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return ReceiveLink{}, "", err
	}
	return ReceiveLink{Pub: pub, Exp: now.Add(ttl).Unix(), Name: Clip(name, maxName)}, proto.B64(priv.Seed()), nil
}

// Key rebuilds a private key from a B64 seed.
func Key(secret string) (ed25519.PrivateKey, error) {
	seed, err := proto.UnB64(secret, ed25519.SeedSize)
	if err != nil {
		return nil, ErrRecipient
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// Fingerprint is the 20-digit code of a public key, five groups of four: the
// top 66 bits of SHA-256("vnvr-fp-v1" ‖ key) in decimal.
func Fingerprint(pub ed25519.PublicKey) string {
	h := sha256.Sum256(append([]byte("vnvr-fp-v1"), pub...))
	n := new(big.Int).SetBytes(h[:9]) // 72 bits
	s := fmt.Sprintf("%020d", n.Rsh(n, 6))
	return s[:4] + " " + s[4:8] + " " + s[8:12] + " " + s[12:16] + " " + s[16:]
}

// ---- package ----

// Seal checks the limits, compresses and seals a payload for recipient,
// signed by the installer's key. rnd is crypto/rand.Reader outside tests.
func Seal(installer ed25519.PrivateKey, recipient ed25519.PublicKey, p *Payload, rnd io.Reader) (*proto.Packet, error) {
	n := 0
	for _, pr := range p.Projects {
		n += len(pr.Devices)
	}
	if len(p.Projects) > MaxProjects || n > MaxDevices {
		return nil, ErrTooLarge
	}
	// What the receiver would refuse is not sent.
	if err := check(p); err != nil {
		return nil, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxPayload {
		return nil, ErrTooLarge
	}
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if _, err := w.Write(b); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return proto.SealAs(Label, installer, recipient, z.Bytes(), rnd)
}

// QRLink returns vnvr://handover?d=<packet> when it fits in a QR, else "".
func QRLink(packet []byte) string {
	l := handoverPrefix + "d=" + proto.B64(packet)
	if len(l) > MaxQRLink {
		return ""
	}
	return l
}

// ParsePacket reads a package from the content of a .vnvrh file or from a
// vnvr://handover link.
func ParsePacket(s string) (*proto.Packet, error) {
	if len(s) > MaxPacket {
		return nil, ErrDamaged
	}
	s = strings.TrimSpace(s)
	b := []byte(s)
	if rest, ok := strings.CutPrefix(s, handoverPrefix); ok {
		q, err := url.ParseQuery(rest)
		if err != nil {
			return nil, ErrDamaged
		}
		if b, err = proto.UnB64(q.Get("d"), 0); err != nil {
			return nil, ErrDamaged
		}
	}
	var p proto.Packet
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, ErrDamaged
	}
	if p.V > proto.Version {
		return nil, ErrNewer
	}
	return &p, nil
}

// Open verifies and decrypts a package for the receive key and checks it. It
// returns the payload and the installer's key; whether that key is trusted is
// for the person to decide (Fingerprint).
func Open(recipient ed25519.PrivateKey, pkt *proto.Packet, now time.Time) (*Payload, ed25519.PublicKey, error) {
	b, sender, err := proto.OpenAs(Label, recipient, pkt)
	switch {
	case errors.Is(err, proto.ErrBadSignature):
		return nil, nil, ErrSignature
	case errors.Is(err, proto.ErrNotForMe):
		return nil, nil, ErrRecipient
	case err != nil:
		return nil, nil, ErrDamaged
	}
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, nil, ErrDamaged
	}
	plain, err := io.ReadAll(io.LimitReader(r, MaxPayload+1))
	if err != nil {
		return nil, nil, ErrDamaged
	}
	if len(plain) > MaxPayload {
		return nil, nil, ErrTooLarge
	}
	// Version and type decide before anything else is read.
	var head struct {
		V    int    `json:"v"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(plain, &head); err != nil {
		return nil, nil, ErrDamaged
	}
	if head.V > Version {
		return nil, nil, ErrNewer
	}
	if head.V != Version || head.Type != Type {
		return nil, nil, ErrDamaged
	}
	var p Payload
	if err := json.Unmarshal(plain, &p); err != nil {
		return nil, nil, ErrDamaged
	}
	if now.Unix() > p.Exp {
		return nil, nil, ErrExpired
	}
	if err := check(&p); err != nil {
		return nil, nil, err
	}
	return &p, sender, nil
}

// ---- revisions on the receiving side ----

// Known is a project the receiving device accepted before.
type Known struct {
	ProjectID    string `json:"projectId"`
	InstallerKey string `json:"installerKey"`
	Revision     int    `json:"revision"`
}

// Project states against what the receiving device has.
const (
	StateNew            = "new"             // not received before
	StateUpdate         = "update"          // newer revision from the same installer
	StateOld            = "old"             // this revision or a newer one is already there
	StateOtherInstaller = "other_installer" // same project id, another key: import only as a new group
)

// ProjectState is the state of one project of a payload.
type ProjectState struct {
	ID    string `json:"id"`
	State string `json:"state"`
}

// Compare says what each project of p is to a device that holds known.
func Compare(known []Known, installerKey string, p *Payload) []ProjectState {
	out := make([]ProjectState, 0, len(p.Projects))
	for _, pr := range p.Projects {
		state := StateNew
		for _, k := range known {
			if k.ProjectID != pr.ID {
				continue
			}
			if k.InstallerKey != installerKey {
				if state == StateNew {
					state = StateOtherInstaller
				}
				continue
			}
			if pr.Revision > k.Revision {
				state = StateUpdate
			} else {
				state = StateOld
				break
			}
		}
		out = append(out, ProjectState{ID: pr.ID, State: state})
	}
	return out
}
