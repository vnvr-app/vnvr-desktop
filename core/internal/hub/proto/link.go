package proto

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TokenSize is the size of a pairing token (128 bits).
const TokenSize = 16

// PairTTL is how long a pairing token and the pairing port live.
const PairTTL = 5 * time.Minute

// PairLink is what the Hub shows to pair a client in the LAN:
//
//	vnvr://pair?v=1&hub=<hub_id>&pk=<hub_pub>&t=<token>&lan=<ip:port>[&lan=..]&n=<name>
type PairLink struct {
	HubID  string
	HubPub ed25519.PublicKey
	Token  []byte
	LAN    []string // host:port of the pairing HTTPS server, private addresses only
	Name   string   // the Hub's display name (not trusted; shown only)
	// Handover marks an installer handover: the client becomes the owner
	// and the Hub removes the installer's access, or keeps it for
	// MaintenanceDays (7, 30 or 90) if the client allows it. Installer is
	// the installer's name. Both are shown only: the Hub enforces them.
	Handover        bool
	MaintenanceDays int
	Installer       string
}

// MaintenanceDays an installer may ask for.
var MaintenanceChoices = []int{0, 7, 30, 90}

func validMaint(n int) bool {
	for _, c := range MaintenanceChoices {
		if c == n {
			return true
		}
	}
	return false
}

// String encodes the link.
func (l PairLink) String() string {
	q := url.Values{}
	q.Set("v", strconv.Itoa(Version))
	q.Set("hub", l.HubID)
	q.Set("pk", B64(l.HubPub))
	q.Set("t", B64(l.Token))
	for _, a := range l.LAN {
		q.Add("lan", a)
	}
	if l.Name != "" {
		q.Set("n", l.Name)
	}
	if l.Handover {
		q.Set("ho", "1")
		if l.MaintenanceDays > 0 {
			q.Set("md", strconv.Itoa(l.MaintenanceDays))
		}
		if l.Installer != "" {
			q.Set("in", l.Installer)
		}
	}
	return "vnvr://pair?" + q.Encode()
}

// Link errors.
var (
	ErrLinkInvalid = errors.New("proto: not a VNVR pairing link")
	ErrLinkVersion = errors.New("proto: pairing link from a newer VNVR")
)

// ParseLink decodes and checks a pairing link: version, key size, that hub is
// the ID of pk, token size and that every lan address is a private IP:port.
func ParseLink(s string) (PairLink, error) {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "vnvr" || (u.Host != "pair" && u.Opaque != "pair" && !strings.HasPrefix(u.Opaque, "pair")) {
		return PairLink{}, ErrLinkInvalid
	}
	q := u.Query()
	if v := q.Get("v"); v != strconv.Itoa(Version) {
		if n, err := strconv.Atoi(v); err == nil && n > Version {
			return PairLink{}, ErrLinkVersion
		}
		return PairLink{}, ErrLinkInvalid
	}
	pk, err := PublicKey(q.Get("pk"))
	if err != nil {
		return PairLink{}, ErrLinkInvalid
	}
	l := PairLink{HubID: q.Get("hub"), HubPub: pk, Name: truncate(q.Get("n"), 64)}
	if l.HubID != ID(pk) {
		return PairLink{}, ErrLinkInvalid
	}
	if l.Token, err = UnB64(q.Get("t"), TokenSize); err != nil {
		return PairLink{}, ErrLinkInvalid
	}
	for _, a := range q["lan"] {
		if !privateHostPort(a) {
			return PairLink{}, ErrLinkInvalid
		}
		l.LAN = append(l.LAN, a)
	}
	if len(l.LAN) == 0 || len(l.LAN) > 8 {
		return PairLink{}, ErrLinkInvalid
	}
	if q.Get("ho") == "1" {
		l.Handover = true
		l.Installer = truncate(q.Get("in"), 64)
		if md := q.Get("md"); md != "" {
			n, err := strconv.Atoi(md)
			if err != nil || !validMaint(n) {
				return PairLink{}, ErrLinkInvalid
			}
			l.MaintenanceDays = n
		}
	}
	return l, nil
}

// privateHostPort accepts ip:port where ip is a private or link-local
// unicast address (pairing never leaves the LAN).
func privateHostPort(a string) bool {
	h, p, err := net.SplitHostPort(a)
	if err != nil {
		return false
	}
	if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
		return false
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback())
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// SAS is the 6-digit code both sides show while pairing ("123 456"). Anyone
// who swapped the Hub key or the client key would see a different code.
func SAS(hubPub, clientPub ed25519.PublicKey, token []byte) string {
	ikm := make([]byte, 0, len(hubPub)+len(clientPub)+len(token))
	ikm = append(append(append(ikm, hubPub...), clientPub...), token...)
	b, err := hkdf.Key(sha256.New, ikm, nil, "vnvr-sas-v1", 4)
	if err != nil {
		panic(err) // only fails for absurd lengths
	}
	n := binary.BigEndian.Uint32(b) % 1_000_000
	s := fmt.Sprintf("%06d", n)
	return s[:3] + " " + s[3:]
}
