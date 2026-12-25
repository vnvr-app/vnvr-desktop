package wire

import (
	"crypto/ed25519"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The relay must compute hub ids exactly like the core.
func TestMatchesCoreVectors(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "core", "internal", "hub", "proto", "testdata", "vectors.json"))
	if err != nil {
		t.Skip("core vectors not found (relay outside the desktop repository)")
	}
	var v struct {
		HubSeed string `json:"hubSeed"`
		HubID   string `json:"hubId"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	seed, ok := UnB64(v.HubSeed, 32)
	if !ok {
		t.Fatal("seed")
	}
	if got := ID(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)); got != v.HubID || !ValidID(got) {
		t.Fatalf("id %s, core says %s", got, v.HubID)
	}
}
