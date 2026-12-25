package proto

import (
	"bytes"
	"crypto/ed25519"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDiscoverRoundTrip(t *testing.T) {
	hub := key(1)
	nonce := bytes.Repeat([]byte{9}, DiscoverNonceSize)
	q, err := DiscoverQuery(nonce)
	if err != nil || len(q) != DiscoverQuerySize {
		t.Fatalf("query: %v %d", err, len(q))
	}
	got, err := ParseDiscoverQuery(q)
	if err != nil || !bytes.Equal(got, nonce) {
		t.Fatalf("parse query: %v", err)
	}
	a, err := DiscoverAnswer(hub, nonce, DiscoverInfo{Name: "Nhà Tôi", Port: 41234, Headscale: true})
	if err != nil || len(a) > DiscoverQuerySize {
		t.Fatalf("answer: %v %d", err, len(a))
	}
	info, pub, err := ParseDiscoverAnswer(a, nonce)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "Nhà Tôi" || info.Port != 41234 || !info.Headscale || info.ID != ID(hub.Public().(ed25519.PublicKey)) || !pub.Equal(hub.Public()) {
		t.Fatalf("info %+v", info)
	}
}

func TestDiscoverRejects(t *testing.T) {
	hub := key(1)
	nonce := bytes.Repeat([]byte{9}, DiscoverNonceSize)
	a, _ := DiscoverAnswer(hub, nonce, DiscoverInfo{Name: "Home"})

	// Another nonce (a replayed answer) fails.
	if _, _, err := ParseDiscoverAnswer(a, bytes.Repeat([]byte{8}, DiscoverNonceSize)); err == nil {
		t.Fatal("answer for another nonce accepted")
	}
	// Any changed byte fails.
	for i := range a {
		b := bytes.Clone(a)
		b[i] ^= 1
		if _, _, err := ParseDiscoverAnswer(b, nonce); err == nil {
			t.Fatalf("tampered byte %d accepted", i)
		}
	}
	// A trailing byte fails.
	if _, _, err := ParseDiscoverAnswer(append(bytes.Clone(a), 0), nonce); err == nil {
		t.Fatal("trailing byte accepted")
	}
	// Queries of another size are refused (no amplification).
	q, _ := DiscoverQuery(nonce)
	if _, err := ParseDiscoverQuery(q[:100]); err == nil {
		t.Fatal("short query accepted")
	}
	if _, err := ParseDiscoverQuery(append(q, 0)); err == nil {
		t.Fatal("long query accepted")
	}
	if _, err := DiscoverQuery(nonce[:4]); err == nil {
		t.Fatal("short nonce accepted")
	}
}

func TestDiscoverLongNameFits(t *testing.T) {
	hub := key(1)
	nonce := bytes.Repeat([]byte{9}, DiscoverNonceSize)
	name := strings.Repeat("Cửa hàng ", 40)
	a, err := DiscoverAnswer(hub, nonce, DiscoverInfo{Name: name, Port: 65535, Headscale: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(a) > DiscoverQuerySize {
		t.Fatalf("answer %d bytes", len(a))
	}
	info, _, err := ParseDiscoverAnswer(a, nonce)
	if err != nil || !strings.HasPrefix(name, info.Name) || info.Name == "" || !utf8.ValidString(info.Name) {
		t.Fatalf("name %q: %v", info.Name, err)
	}
}
