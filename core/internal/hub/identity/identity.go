// Package identity keeps the Ed25519 keys of remote access in the vault: the
// Hub key (whose ID is hub_id) and the key this machine uses as a client of
// another Hub. A key is generated once and never leaves the vault except as
// its public half.
package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Vault keys.
const (
	HubKey    = "hub/key"
	ClientKey = "hub/client-key"
)

var mu sync.Mutex // one generation at a time per process

// Load returns the key stored under name, generating and storing it first if
// there is none. Only the 32-byte seed is stored.
func Load(v vault.Vault, name string) (ed25519.PrivateKey, error) {
	mu.Lock()
	defer mu.Unlock()
	b, err := v.Get(name)
	if err == nil {
		if len(b) != ed25519.SeedSize {
			return nil, fmt.Errorf("identity: vault entry %s is corrupt", name)
		}
		return ed25519.NewKeyFromSeed(b), nil
	}
	if !errors.Is(err, vault.ErrNotFound) {
		return nil, err
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, err
	}
	if err := v.Put(name, seed); err != nil {
		return nil, err
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// Peek returns the stored key without creating one (vault.ErrNotFound if none).
func Peek(v vault.Vault, name string) (ed25519.PrivateKey, error) {
	b, err := v.Get(name)
	if err != nil {
		return nil, err
	}
	if len(b) != ed25519.SeedSize {
		return nil, fmt.Errorf("identity: vault entry %s is corrupt", name)
	}
	return ed25519.NewKeyFromSeed(b), nil
}
