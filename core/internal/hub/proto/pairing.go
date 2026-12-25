package proto

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
)

// Pairing HTTPS API (served by the Hub on its private addresses while a
// pairing is open; the client pins the TLS key to the link's pk).
const (
	PathPair = "/v1/pair" // POST PairRequest -> 200 PairResponse | 4xx PairError
)

// Platforms a client may declare.
const (
	PlatformDesktop = "desktop"
	PlatformIOS     = "ios"
	PlatformAndroid = "android"
	PlatformHub     = "hub" // a Hub paired to another Hub as a client (later)
)

// PairRequest is sent by the client. Sig is the client key's signature over
// PairRequestSigned(token, hubID, clientPub).
type PairRequest struct {
	Token     string `json:"token"`     // B64, from the link
	ClientPub string `json:"clientPub"` // B64 Ed25519
	Name      string `json:"name"`      // device name shown on the Hub (≤ 64)
	Platform  string `json:"platform"`
	Sig       string `json:"sig"`
	// Maintenance answers a handover link that asks to keep the
	// installer's access (link md > 0): true allows it. Absent (an older
	// client) or false refuses it. Ignored for other links.
	Maintenance *bool `json:"maintenance,omitempty"`
}

// PairRequestSigned is the message a client signs to pair.
func PairRequestSigned(token []byte, hubID string, clientPub ed25519.PublicKey) []byte {
	m := []byte("vnvr-pair-v1\n")
	m = append(m, token...)
	m = append(m, hubID...)
	return append(m, clientPub...)
}

// SignPairRequest fills ClientPub and Sig.
func SignPairRequest(r *PairRequest, key ed25519.PrivateKey, token []byte, hubID string) {
	pub := key.Public().(ed25519.PublicKey)
	r.Token = B64(token)
	r.ClientPub = B64(pub)
	r.Sig = B64(ed25519.Sign(key, PairRequestSigned(token, hubID, pub)))
}

// VerifyPairRequest checks the signature and returns the client key and token.
func VerifyPairRequest(r PairRequest, hubID string) (ed25519.PublicKey, []byte, error) {
	pub, err := PublicKey(r.ClientPub)
	if err != nil {
		return nil, nil, err
	}
	tok, err := UnB64(r.Token, TokenSize)
	if err != nil {
		return nil, nil, err
	}
	sig, err := UnB64(r.Sig, ed25519.SignatureSize)
	if err != nil {
		return nil, nil, err
	}
	if !ed25519.Verify(pub, PairRequestSigned(tok, hubID, pub), sig) {
		return nil, nil, ErrBadSignature
	}
	return pub, tok, nil
}

// PairGrant is what the Hub grants, signed (PairResponse.Body).
type PairGrant struct {
	V        int    `json:"v"`
	HubID    string `json:"hubId"`
	HubPub   string `json:"hubPub"`
	HubName  string `json:"hubName"`
	ClientID string `json:"clientId"`
	Role     Role   `json:"role"`
	Channels []Chan `json:"channels,omitempty"` // empty: every channel
	// Relay is the Hub's relay URL ("" when the Hub is LAN only).
	Relay string `json:"relay"`
	// Direct lists the Hub's direct signaling addresses on the local
	// network (docs/reference/hub-discovery.md). Older Hubs send none.
	Direct []string `json:"direct,omitempty"`
	TS     int64    `json:"ts"`
	// Handover is set when this pairing made the client the Hub's owner
	// in an installer handover.
	Handover *HandoverGrant `json:"handover,omitempty"`
}

// HandoverGrant tells the new owner what happened to the installer's access.
type HandoverGrant struct {
	// MaintenanceUntil is when the installer's maintenance access ends
	// (Unix seconds); 0 means it was removed.
	MaintenanceUntil int64 `json:"maintenanceUntil,omitempty"`
	// Removed counts the devices that lost access.
	Removed int `json:"removed"`
}

// PairResponse carries the grant as the exact JSON bytes the Hub signed.
type PairResponse struct {
	Body string `json:"body"` // JSON of PairGrant
	Sig  string `json:"sig"`  // Ed25519(hub key, "vnvr-grant-v1\n" ‖ body)
}

// PairError is the body of a non-200 answer.
type PairError struct {
	Code    string `json:"code"` // see PairErr*
	Message string `json:"message"`
}

// Pairing error codes.
const (
	PairErrToken    = "token"    // wrong, used or expired token (the same answer for each)
	PairErrRejected = "rejected" // the owner rejected it on the Hub (SAS mismatch)
	PairErrTimeout  = "timeout"  // nobody confirmed on the Hub in time
	PairErrBusy     = "busy"     // another client is waiting for confirmation
	PairErrBad      = "bad_request"
)

// SignGrant serialises and signs a grant.
func SignGrant(g PairGrant, key ed25519.PrivateKey) (PairResponse, error) {
	b, err := json.Marshal(g)
	if err != nil {
		return PairResponse{}, err
	}
	return PairResponse{Body: string(b), Sig: B64(ed25519.Sign(key, grantSigned(b)))}, nil
}

func grantSigned(body []byte) []byte { return append([]byte("vnvr-grant-v1\n"), body...) }

// VerifyGrant checks the Hub's signature with the pinned key and decodes.
func VerifyGrant(r PairResponse, hubPub ed25519.PublicKey) (PairGrant, error) {
	sig, err := UnB64(r.Sig, ed25519.SignatureSize)
	if err != nil {
		return PairGrant{}, err
	}
	if !ed25519.Verify(hubPub, grantSigned([]byte(r.Body)), sig) {
		return PairGrant{}, ErrBadSignature
	}
	var g PairGrant
	if err := json.Unmarshal([]byte(r.Body), &g); err != nil {
		return PairGrant{}, errors.New("proto: bad grant")
	}
	if g.V != Version || g.HubID != ID(hubPub) || g.HubPub != B64(hubPub) {
		return PairGrant{}, errors.New("proto: grant for another hub")
	}
	return g, nil
}
