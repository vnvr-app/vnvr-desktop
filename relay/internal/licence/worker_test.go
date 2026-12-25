package licence

import (
	"crypto/ed25519"
	"encoding/hex"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

// TestWorkerToken verifies a token made by the api.vnvr.app Worker
// (the account service has the matching test), signed
// with the public test seed of RFC 8032 §7.1.
func TestWorkerToken(t *testing.T) {
	const token = "vnvr1.eyJpZCI6ImZyZWVfYWJjZGVmZ2hpamtsbW5vcCIsImh1YiI6ImFiY2RlZmdoaWprbG1ub3AiLCJwbGFuIjoiZnJlZSIsInR1cm5CeXRlcyI6NTAwMDAwMDAwMCwidHVyblNlc3Npb25zIjo0LCJpYXQiOjE4MDAwMDAwMDAsImV4cCI6MTgwMjU5MjAwMH0.4JtsTkuOsoGvPJU_fvgN-5hdn0cbNftDS1DsPSC7eKqYo6LCUtiO3NbXcbm4Nui4ngPGzlZx-DfXIr93gf3sAg"
	pub, _ := hex.DecodeString("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a")
	c, err := Verify(token, []ed25519.PublicKey{pub}, "abcdefghijklmnop", time.Unix(1800000001, 0))
	if err != nil {
		t.Fatal(err)
	}
	want := Claims{ID: "free_abcdefghijklmnop", Hub: "abcdefghijklmnop", Plan: "free", TURNBytes: 5e9, TURNSessions: 4, IssuedAt: 1800000000, Expires: 1802592000}
	if c != want {
		t.Fatalf("claims %+v", c)
	}
	// The hub id the Worker derives from this key is the relay's.
	if id := wire.ID(pub); id != "eh7ddx5bksrgcytl" {
		t.Fatalf("hub id %s", id)
	}
}
