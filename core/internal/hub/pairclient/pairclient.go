// Package pairclient is the client side of LAN pairing (docs/reference/hub-protocol.md).
// It is split from package pairing so a client (the mobile bridge) does not
// link the Hub's pairing server and its SQLite store.
package pairclient

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// Client-side errors.
var (
	ErrToken    = errors.New("pairing: the link is wrong, used or expired")
	ErrRejected = errors.New("pairing: rejected on the Hub")
	ErrTimeout  = errors.New("pairing: not confirmed on the Hub in time")
	ErrBusy     = errors.New("pairing: another device is pairing with the Hub")
	ErrNoHub    = errors.New("pairing: cannot reach the Hub on the local network")
	ErrPin      = errors.New("pairing: the Hub's key does not match the link")
)

// Pair sends a pairing request to the Hub of link, trying each LAN address,
// trusting only a TLS key equal to the link's pk. It blocks until the owner
// confirms on the Hub (up to about 2 minutes) and returns the verified grant.
func Pair(ctx context.Context, link proto.PairLink, key ed25519.PrivateKey, name, platform string) (proto.PairGrant, error) {
	return PairWith(ctx, link, key, name, platform, nil)
}

// PairWith is Pair with the answer to a handover's maintenance request
// (nil: not asked or refused).
func PairWith(ctx context.Context, link proto.PairLink, key ed25519.PrivateKey, name, platform string, maintenance *bool) (proto.PairGrant, error) {
	var req proto.PairRequest
	req.Name, req.Platform = name, platform
	if link.Handover && link.MaintenanceDays > 0 && maintenance != nil {
		v := *maintenance
		req.Maintenance = &v
	}
	proto.SignPairRequest(&req, key, link.Token, link.HubID)
	body, _ := json.Marshal(req)

	tr := &http.Transport{
		TLSClientConfig: PinnedTLS(link.HubPub),
		DialContext:     (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
		Proxy:           nil, // never through a proxy: LAN only
	}
	defer tr.CloseIdleConnections()
	hc := &http.Client{Transport: tr, Timeout: 3 * time.Minute}

	lastErr := ErrNoHub
	for _, addr := range link.LAN {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+proto.PathPair, bytes.NewReader(body))
		if err != nil {
			return proto.PairGrant{}, err
		}
		r.Header.Set("Content-Type", "application/json")
		resp, err := hc.Do(r)
		if err != nil {
			if errors.Is(err, ErrPin) || isPinErr(err) {
				return proto.PairGrant{}, ErrPin
			}
			if ctx.Err() != nil {
				return proto.PairGrant{}, ctx.Err()
			}
			continue // try the next address
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			var pr proto.PairResponse
			if err := json.Unmarshal(b, &pr); err != nil {
				return proto.PairGrant{}, errors.New("pairing: bad answer from the Hub")
			}
			g, err := proto.VerifyGrant(pr, link.HubPub)
			if err != nil {
				return proto.PairGrant{}, err
			}
			if g.ClientID != proto.ID(key.Public().(ed25519.PublicKey)) || !g.Role.Valid() {
				return proto.PairGrant{}, errors.New("pairing: grant for another device")
			}
			if link.Handover && (g.Role != proto.RoleOwner || g.Handover == nil) {
				return proto.PairGrant{}, errors.New("pairing: the Hub did not hand over ownership")
			}
			return g, nil
		}
		var pe proto.PairError
		_ = json.Unmarshal(b, &pe)
		switch pe.Code {
		case proto.PairErrToken:
			return proto.PairGrant{}, ErrToken
		case proto.PairErrRejected:
			return proto.PairGrant{}, ErrRejected
		case proto.PairErrTimeout:
			return proto.PairGrant{}, ErrTimeout
		case proto.PairErrBusy:
			return proto.PairGrant{}, ErrBusy
		}
		lastErr = errors.New("pairing: the Hub refused the request")
	}
	return proto.PairGrant{}, lastErr
}

type pinError struct{}

func (pinError) Error() string { return ErrPin.Error() }

func isPinErr(err error) bool {
	var pe pinError
	return errors.As(err, &pe)
}

// PinnedTLS accepts exactly one server key: pub (no CA, no host name).
func PinnedTLS(pub ed25519.PublicKey) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true, // replaced by the pin below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return pinError{}
			}
			c, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return pinError{}
			}
			k, ok := c.PublicKey.(ed25519.PublicKey)
			if !ok || !k.Equal(pub) {
				return pinError{}
			}
			return nil
		},
	}
}
