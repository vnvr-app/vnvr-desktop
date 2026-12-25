package proto

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

// Licence is what a VNVR Cloud licence key says (docs/reference/relay-licence.md). The Hub only reads it to show the owner what was pasted and to catch
// a key for another Hub; the relay checks the signature (relay/internal/licence
// is the authority, this mirrors its format).
type Licence struct {
	ID           string `json:"id"`
	Hub          string `json:"hub"`
	Plan         string `json:"plan"`
	TURNBytes    int64  `json:"turnBytes"`
	TURNSessions int    `json:"turnSessions"`
	IssuedAt     int64  `json:"iat"`
	Expires      int64  `json:"exp"`
}

// ErrLicence is a string that is not a licence key.
var ErrLicence = errors.New("not a VNVR Cloud licence key")

// ParseLicence reads "vnvr1.<payload>.<signature>" without checking the
// signature.
func ParseLicence(token string) (Licence, error) {
	var l Licence
	token = strings.TrimSpace(token)
	parts := strings.Split(token, ".")
	if len(token) > 2048 || len(parts) != 3 || parts[0] != "vnvr1" {
		return l, ErrLicence
	}
	p, err1 := base64.RawURLEncoding.DecodeString(parts[1])
	sig, err2 := base64.RawURLEncoding.DecodeString(parts[2])
	if err1 != nil || err2 != nil || len(sig) != 64 {
		return l, ErrLicence
	}
	if json.Unmarshal(p, &l) != nil || l.Hub == "" || l.Plan == "" || l.Expires == 0 || l.TURNBytes < 0 || l.TURNSessions < 0 {
		return l, ErrLicence
	}
	return l, nil
}
