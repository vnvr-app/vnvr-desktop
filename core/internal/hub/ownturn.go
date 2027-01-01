package hub

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/cfturn"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// keyOwnTURN is the vault key of the owner's own Cloudflare TURN key.
const keyOwnTURN = "hub/own-turn"

// ownTURNPause is how long the relay's TURN is used after a failure, so an
// outage does not delay every viewer.
const ownTURNPause = 30 * time.Second

// ownTURN is the saved key. The token never leaves this computer except to
// Cloudflare.
type ownTURN struct {
	KeyID string `json:"keyId"`
	Token string `json:"token"`
}

func (s *Service) loadOwnTURN() {
	b, err := s.o.Vault.Get(keyOwnTURN)
	if err != nil {
		return
	}
	var k ownTURN
	if json.Unmarshal(b, &k) == nil && cfturn.ValidKeyID(k.KeyID) && k.Token != "" {
		s.turn = &k
	}
}

func ownTURNState(err error) string {
	switch {
	case err == nil:
		return rpc.OwnTURNOK
	case errors.Is(err, cfturn.ErrRefused):
		return rpc.OwnTURNRefused
	}
	return rpc.OwnTURNUnreachable
}

// ownTURNLocked is what the UI sees; s.mu is held.
func (s *Service) ownTURNLocked() *rpc.OwnTURN {
	if s.turn == nil {
		return nil
	}
	return &rpc.OwnTURN{KeyID: s.turn.KeyID, State: s.turnState}
}

// OwnTURN returns ICE servers from the owner's own TURN key for one session,
// or nil: no key, or Cloudflare did not give any (the relay's are used).
func (s *Service) OwnTURN(ctx context.Context) []proto.ICEServer {
	s.mu.Lock()
	k, wait := s.turn, s.now().Before(s.turnRetry)
	s.mu.Unlock()
	if k == nil || wait {
		return nil
	}
	ice, err := s.o.TURN.Generate(ctx, k.KeyID, k.Token)
	state := ownTURNState(err)
	s.mu.Lock()
	if s.turn != k { // changed meanwhile
		s.mu.Unlock()
		return nil
	}
	changed := s.turnState != state
	s.turnState = state
	if err != nil {
		s.turnRetry = s.now().Add(ownTURNPause)
	}
	s.mu.Unlock()
	if err != nil {
		s.log.Warn("own TURN key failed; using the relay's TURN", "err", err)
	}
	if changed {
		s.Changed()
	}
	return ice
}

// turnSet saves the owner's own TURN key after trying it, or removes it.
func (s *Service) turnSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubTURNSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	k := &ownTURN{KeyID: trimSpace(p.KeyID), Token: trimSpace(p.Token)}
	if k.KeyID == "" && k.Token == "" {
		if err := s.o.Vault.Delete(keyOwnTURN); err != nil && !errors.Is(err, vault.ErrNotFound) {
			return nil, err
		}
		k = nil
	} else {
		if !cfturn.ValidKeyID(k.KeyID) {
			return nil, rpc.NewError(rpc.CodeInvalid, "This is not a Cloudflare TURN key ID (32 letters and digits)")
		}
		if !validToken(k.Token) {
			return nil, rpc.NewError(rpc.CodeInvalid, "This is not a Cloudflare TURN API token")
		}
		switch _, err := s.o.TURN.Generate(ctx, k.KeyID, k.Token); {
		case errors.Is(err, cfturn.ErrRefused):
			return nil, rpc.NewError(rpc.CodeInvalid, "Cloudflare did not accept this key. Check the key ID and the API token")
		case err != nil:
			return nil, rpc.NewError(rpc.CodeUnreachable, "Cannot reach Cloudflare. Check the internet connection and try again")
		}
		b, _ := json.Marshal(k)
		if err := s.o.Vault.Put(keyOwnTURN, b); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	s.turn, s.turnState, s.turnRetry = k, rpc.OwnTURNOK, time.Time{}
	s.mu.Unlock()
	s.log.Info("own TURN key changed", "set", k != nil)
	s.Changed()
	return s.status(), nil
}

// validToken: something that can go into an HTTP header.
func validToken(t string) bool {
	if t == "" || len(t) > 512 {
		return false
	}
	for _, c := range t {
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}
