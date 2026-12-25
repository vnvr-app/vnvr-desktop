package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

type fakeProvider struct {
	err error
	hub string
}

func (f *fakeProvider) ICEServers(_ context.Context, hub string) ([]wire.ICEServer, error) {
	f.hub = hub
	return []wire.ICEServer{{URLs: []string{"turn:cf.test:3478"}, Username: "cf", Credential: "x"}}, f.err
}

func TestTURNProviderAndFallback(t *testing.T) {
	p := &fakeProvider{}
	_, url := newServer(t, Options{TURNProvider: p, TURNSessionsPerHub: 1})
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	id := wire.ID(key.Public().(ed25519.PublicKey))
	hub, _ := hubWith(t, url, key, "")
	c, h := accept(t, url, id, hub)
	if len(c.ICE) != 1 || c.ICE[0].Username != "cf" || h.ICE[0].Username != "cf" || p.hub != id || c.Limit != "" {
		t.Fatalf("client %+v hub %+v", c, h)
	}
	p.err = errors.New("down")
	c, h = accept(t, url, id, hub)
	if len(c.ICE) != 2 || HubOf(c.ICE[1].Username) != id || len(h.ICE) != 2 {
		t.Fatalf("no fallback: %+v", c)
	}
	if c.Limit != wire.LimitSessions {
		t.Fatalf("provider sessions are not counted: %q", c.Limit)
	}
}
