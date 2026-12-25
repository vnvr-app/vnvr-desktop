package proto

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/vectors.json")

// detRand is a deterministic byte stream for test vectors.
type detRand struct {
	seed [32]byte
	n    uint64
	buf  []byte
}

func (r *detRand) Read(p []byte) (int, error) {
	for len(r.buf) < len(p) {
		h := sha256.Sum256(append(r.seed[:], byte(r.n), byte(r.n>>8)))
		r.n++
		r.buf = append(r.buf, h[:]...)
	}
	copy(p, r.buf)
	r.buf = r.buf[len(p):]
	return len(p), nil
}

func key(b byte) ed25519.PrivateKey { return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{b}, 32)) }

type vectors struct {
	HubSeed    string       `json:"hubSeed"`
	ClientSeed string       `json:"clientSeed"`
	HubID      string       `json:"hubId"`
	ClientID   string       `json:"clientId"`
	HubX25519  string       `json:"hubX25519"`
	Link       string       `json:"link"`
	SAS        string       `json:"sas"`
	Payload    string       `json:"payload"`
	Packet     *Packet      `json:"packet"`
	PairReq    PairRequest  `json:"pairRequest"`
	Grant      PairResponse `json:"grant"`
	// LAN discovery (docs/reference/hub-discovery.md): query with nonce 0x05…, answer
	// of the Hub key.
	DiscoverQuery  string `json:"discoverQuery"`
	DiscoverAnswer string `json:"discoverAnswer"`
}

func makeVectors(t *testing.T) vectors {
	hub, cl := key(1), key(2)
	hubPub, clPub := hub.Public().(ed25519.PublicKey), cl.Public().(ed25519.PublicKey)
	hx, err := X25519Public(hubPub)
	if err != nil {
		t.Fatal(err)
	}
	tok := bytes.Repeat([]byte{7}, TokenSize)
	link := PairLink{HubID: ID(hubPub), HubPub: hubPub, Token: tok, LAN: []string{"192.168.1.10:43210"}, Name: "Home"}
	payload := `{"type":"connect","session":"c2Vzc2lvbg","ts":1765900000,"client":"vnvr-desktop/0.3.0"}`
	p, err := Seal(cl, hubPub, []byte(payload), &detRand{seed: [32]byte{9}})
	if err != nil {
		t.Fatal(err)
	}
	var req PairRequest
	req.Name, req.Platform = "Laptop", PlatformDesktop
	SignPairRequest(&req, cl, tok, ID(hubPub))
	g, err := SignGrant(PairGrant{V: Version, HubID: ID(hubPub), HubPub: B64(hubPub), HubName: "Home",
		ClientID: ID(clPub), Role: RoleViewer, Relay: "wss://relay.example", TS: 1765900000}, hub)
	if err != nil {
		t.Fatal(err)
	}
	dn := bytes.Repeat([]byte{5}, DiscoverNonceSize)
	dq, err := DiscoverQuery(dn)
	if err != nil {
		t.Fatal(err)
	}
	da, err := DiscoverAnswer(hub, dn, DiscoverInfo{Name: "Home", Port: 41234})
	if err != nil {
		t.Fatal(err)
	}
	return vectors{
		DiscoverQuery: B64(dq), DiscoverAnswer: B64(da),
		HubSeed: B64(hub.Seed()), ClientSeed: B64(cl.Seed()),
		HubID: ID(hubPub), ClientID: ID(clPub), HubX25519: B64(hx.Bytes()),
		Link: link.String(), SAS: SAS(hubPub, clPub, tok), Payload: payload, Packet: p,
		PairReq: req, Grant: g,
	}
}

// TestVectors pins the wire format: any change to IDs, links, SAS, sealing
// or signing breaks this test, and other implementations (mobile apps) test
// against the same file.
func TestVectors(t *testing.T) {
	got := makeVectors(t)
	path := filepath.Join("testdata", "vectors.json")
	b, _ := json.MarshalIndent(got, "", "  ")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(b)) {
		t.Fatalf("vectors changed; got\n%s", b)
	}
	// And the stored vectors open with the stored keys.
	var v vectors
	if err := json.Unmarshal(want, &v); err != nil {
		t.Fatal(err)
	}
	hs, _ := UnB64(v.HubSeed, 32)
	pt, spk, err := Open(ed25519.NewKeyFromSeed(hs), v.Packet)
	if err != nil || string(pt) != v.Payload || ID(spk) != v.ClientID {
		t.Fatalf("open vector: %v %q", err, pt)
	}
}

func TestSealOpenTamper(t *testing.T) {
	hub, cl, other := key(1), key(2), key(3)
	hubPub := hub.Public().(ed25519.PublicKey)
	p, err := Seal(cl, hubPub, []byte("hello"), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if pt, _, err := Open(hub, p); err != nil || string(pt) != "hello" {
		t.Fatalf("open: %v", err)
	}
	if _, _, err := Open(other, p); !errors.Is(err, ErrNotForMe) {
		t.Fatalf("other key: %v", err)
	}
	// Every field a relay could change makes Open fail.
	mut := []func(q *Packet){
		func(q *Packet) { q.CT = flip(q.CT) },
		func(q *Packet) { q.Nonce = flip(q.Nonce) },
		func(q *Packet) { q.Eph = flip(q.Eph) },
		func(q *Packet) { q.To = ID(other.Public().(ed25519.PublicKey)) },
		func(q *Packet) { q.Sig = flip(q.Sig) },
		func(q *Packet) { // re-sign with another key claiming to be it
			q.PK = B64(other.Public().(ed25519.PublicKey))
		},
		func(q *Packet) { q.V = 2 },
	}
	for i, m := range mut {
		q := *p
		m(&q)
		if _, _, err := Open(hub, &q); err == nil {
			t.Errorf("mutation %d accepted", i)
		}
	}
	// A relay that re-seals under its own key is not the client.
	q, _ := Seal(other, hubPub, []byte("evil"), rand.Reader)
	_, spk, err := Open(hub, q)
	if err != nil || ID(spk) == ID(cl.Public().(ed25519.PublicKey)) {
		t.Fatalf("re-sealed: %v", err)
	}
}

func flip(s string) string {
	b, _ := UnB64(s, 0)
	b[len(b)/2] ^= 1
	return B64(b)
}

func TestLink(t *testing.T) {
	hub := key(1)
	pub := hub.Public().(ed25519.PublicKey)
	l := PairLink{HubID: ID(pub), HubPub: pub, Token: make([]byte, TokenSize), LAN: []string{"10.0.0.2:5000", "[fe80::1]:5000"}, Name: "Nhà"}
	got, err := ParseLink("  " + l.String() + "\n")
	if err != nil || got.HubID != l.HubID || got.Name != "Nhà" || len(got.LAN) != 2 {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	bad := []string{
		"https://pair?x",
		strings.Replace(l.String(), "hub="+l.HubID, "hub=aaaaaaaaaaaaaaaa", 1),
		strings.Replace(l.String(), "lan=10.0.0.2", "lan=8.8.8.8", 1),
		strings.Replace(l.String(), "v=1", "v=0", 1),
	}
	for _, s := range bad {
		if _, err := ParseLink(s); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
	if _, err := ParseLink(strings.Replace(l.String(), "v=1", "v=9", 1)); !errors.Is(err, ErrLinkVersion) {
		t.Errorf("newer version: %v", err)
	}
}

func TestSAS(t *testing.T) {
	a, b, c := key(1).Public().(ed25519.PublicKey), key(2).Public().(ed25519.PublicKey), key(3).Public().(ed25519.PublicKey)
	tok := make([]byte, TokenSize)
	s := SAS(a, b, tok)
	if len(s) != 7 || s[3] != ' ' {
		t.Fatalf("format %q", s)
	}
	if SAS(a, c, tok) == s && SAS(c, b, tok) == s {
		t.Fatal("SAS does not depend on keys")
	}
}

func TestPairRequestAndGrant(t *testing.T) {
	hub, cl := key(1), key(2)
	hubPub := hub.Public().(ed25519.PublicKey)
	tok := bytes.Repeat([]byte{5}, TokenSize)
	var r PairRequest
	SignPairRequest(&r, cl, tok, ID(hubPub))
	if _, _, err := VerifyPairRequest(r, ID(hubPub)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := VerifyPairRequest(r, "bbbbbbbbbbbbbbbb"); err == nil {
		t.Fatal("request for another hub accepted")
	}
	g, _ := SignGrant(PairGrant{V: Version, HubID: ID(hubPub), HubPub: B64(hubPub), Role: RoleOwner}, hub)
	if _, err := VerifyGrant(g, hubPub); err != nil {
		t.Fatal(err)
	}
	g.Body = strings.Replace(g.Body, "owner", "viewr", 1)
	if _, err := VerifyGrant(g, hubPub); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered grant: %v", err)
	}
}

func TestTimeAndReplay(t *testing.T) {
	now := time.Unix(1765900000, 0)
	if CheckTime(now.Unix()-59, now) != nil || CheckTime(now.Unix()+61, now) == nil {
		t.Fatal("skew window")
	}
	var r Replay
	if r.Check("n1", now) != nil || !errors.Is(r.Check("n1", now.Add(time.Second)), ErrReplay) {
		t.Fatal("replay")
	}
	if r.Check("n1", now.Add(3*time.Minute)) != nil {
		t.Fatal("old nonce not forgotten")
	}
}

func TestRoles(t *testing.T) {
	if RoleViewer.Has(PermPlayback) || !RoleOperator.Has(PermPTZ) || Role("admin").Valid() {
		t.Fatal("role table")
	}
	for m, p := range RemoteMethods {
		if strings.HasPrefix(m, "settings") || strings.HasPrefix(m, "hub.") || strings.HasPrefix(m, "devices.add") {
			t.Fatalf("%s must not be remote", m)
		}
		_ = p
	}
	if id, ok := MediaTrack(MediaLabel("t1")); !ok || id != "t1" {
		t.Fatal("media label")
	}
}
