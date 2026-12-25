package licence

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"
)

func TestSignVerify(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	pub2, _, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Unix(1_800_000_000, 0)
	c := Claims{ID: "lic_1", Hub: "abcdefghijklmnop", Plan: "cloud", TURNBytes: 100e9, TURNSessions: 8, IssuedAt: now.Unix(), Expires: now.Add(time.Hour).Unix()}
	tok, err := Sign(key, c)
	if err != nil || !strings.HasPrefix(tok, "vnvr1.") {
		t.Fatal(tok, err)
	}
	got, err := Verify(" "+tok+"\n", []ed25519.PublicKey{pub2, pub}, c.Hub, now)
	if err != nil || got != c {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := Verify(tok, []ed25519.PublicKey{pub2}, c.Hub, now); Status(err) != "invalid" {
		t.Fatal("other key accepted")
	}
	if _, err := Verify(tok, []ed25519.PublicKey{pub}, "bbbbbbbbbbbbbbbb", now); Status(err) != "wrong_hub" {
		t.Fatal(err)
	}
	if got, err := Verify(tok, []ed25519.PublicKey{pub}, c.Hub, now.Add(time.Hour)); Status(err) != "expired" || got.ID != "lic_1" {
		t.Fatal(err)
	}
	// A changed payload (more GB) breaks the signature.
	parts := strings.Split(tok, ".")
	c.TURNBytes = 1e15
	forged, _ := Sign(key, c)
	if _, err := Verify(parts[0]+"."+strings.Split(forged, ".")[1]+"."+parts[2], []ed25519.PublicKey{pub}, c.Hub, now); Status(err) != "invalid" {
		t.Fatal("payload swap accepted")
	}
	for _, bad := range []string{"", "vnvr1", "vnvr2.a.b", "vnvr1.!!.b", tok + ".x", strings.Repeat("a", MaxToken+1)} {
		if _, _, _, err := Parse(bad); err != ErrFormat {
			t.Fatalf("Parse(%q) = %v", bad, err)
		}
	}
}

func TestParsePublicKeys(t *testing.T) {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	keys, err := ParsePublicKeys(" " + EncodeKey(pub) + " , " + EncodeKey(pub) + ",")
	if err != nil || len(keys) != 2 || !keys[0].Equal(pub) {
		t.Fatal(keys, err)
	}
	if keys, err := ParsePublicKeys(""); err != nil || len(keys) != 0 {
		t.Fatal("empty")
	}
	if _, err := ParsePublicKeys("short"); err == nil {
		t.Fatal("short key accepted")
	}
}
