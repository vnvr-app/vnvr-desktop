package handover

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

var update = flag.Bool("update", false, "rewrite testdata/vectors.json")

// vector is the fixed case other implementations check against. Keys are
// Ed25519 seeds of repeated bytes; the password is made up.
type vector struct {
	InstallerSeed        string          `json:"installerSeed"`
	ReceiveSeed          string          `json:"receiveSeed"`
	ReceiveLink          string          `json:"receiveLink"`
	ReceiverFingerprint  string          `json:"receiverFingerprint"`
	InstallerFingerprint string          `json:"installerFingerprint"`
	Now                  int64           `json:"now"`
	Payload              json.RawMessage `json:"payload"`
	Packet               *proto.Packet   `json:"packet"`
}

func seed(b byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{b}, ed25519.SeedSize))
}

func pub(k ed25519.PrivateKey) ed25519.PublicKey { return k.Public().(ed25519.PublicKey) }

const vectorNow = 1798113000

func sample() *Payload {
	host, port := "192.168.1.64", 80
	return &Payload{
		V: Version, Type: Type, TS: vectorNow, Exp: vectorNow + 86400,
		Installer: Installer{Name: "Anh Thành", Phone: "0900000000", KeepsPassword: true},
		Projects: []Project{{
			ID: "project-1", Name: "Nhà Anh Trần Văn Nam", Revision: 2, WarrantyUntil: "2027-12-24",
			Devices: []Device{{
				ID: "device-1", Name: "Cổng", Link: "address", Vendor: "dahua", Host: &host, Port: &port,
				User: "admin", Password: "not-a-real-password", Channels: []Channel{{N: 1, Name: "Cổng"}},
			}},
			Removed: []string{"device-0"},
		}},
	}
}

func makeVector(t *testing.T) vector {
	t.Helper()
	inst, rcv := seed(1), seed(2)
	link := ReceiveLink{Pub: pub(rcv), Exp: vectorNow + 600, Name: "Điện thoại"}
	// A fixed stream for the ephemeral key and nonce.
	h := sha256.Sum256([]byte("handover vector"))
	pkt, err := Seal(inst, pub(rcv), sample(), bytes.NewReader(bytes.Repeat(h[:], 4)))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(sample())
	return vector{
		InstallerSeed: proto.B64(inst.Seed()), ReceiveSeed: proto.B64(rcv.Seed()),
		ReceiveLink: link.String(), ReceiverFingerprint: Fingerprint(pub(rcv)),
		InstallerFingerprint: Fingerprint(pub(inst)), Now: vectorNow, Payload: b, Packet: pkt,
	}
}

func TestVectors(t *testing.T) {
	const path = "testdata/vectors.json"
	if *update {
		b, _ := json.MarshalIndent(makeVector(t), "", "  ")
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var v vector
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(v.Now, 0)
	rcv, err := Key(v.ReceiveSeed)
	if err != nil {
		t.Fatal(err)
	}
	inst, _ := Key(v.InstallerSeed)

	link, err := ParseReceiveLink(v.ReceiveLink, now)
	if err != nil || !link.Pub.Equal(pub(rcv)) || link.String() != v.ReceiveLink || link.Name != "Điện thoại" {
		t.Fatalf("receive link: %+v %v", link, err)
	}
	if got := Fingerprint(pub(rcv)); got != v.ReceiverFingerprint {
		t.Errorf("receiver fingerprint %s", got)
	}
	if got := Fingerprint(pub(inst)); got != v.InstallerFingerprint {
		t.Errorf("installer fingerprint %s", got)
	}
	p, sender, err := Open(rcv, v.Packet, now)
	if err != nil || !sender.Equal(pub(inst)) {
		t.Fatal(err)
	}
	got, _ := json.Marshal(p)
	var want bytes.Buffer
	if err := json.Compact(&want, v.Payload); err != nil {
		t.Fatal(err)
	}
	if string(got) != want.String() {
		t.Errorf("payload:\n%s\nwant\n%s", got, want.String())
	}
}

func TestFingerprintFormat(t *testing.T) {
	f := Fingerprint(pub(seed(7)))
	if len(f) != 24 || strings.Count(f, " ") != 4 || strings.Trim(f, "0123456789 ") != "" {
		t.Fatalf("fingerprint %q", f)
	}
}

func TestOpenRefuses(t *testing.T) {
	v := makeVector(t)
	inst, rcv := seed(1), seed(2)
	now := time.Unix(vectorNow, 0)
	open := func(k ed25519.PrivateKey, p *proto.Packet, at time.Time) error {
		_, _, err := Open(k, p, at)
		return err
	}
	want := func(name string, got, want error) {
		t.Helper()
		if !errors.Is(got, want) {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}

	want("expired", open(rcv, v.Packet, now.Add(PackageTTL+time.Second)), ErrExpired)
	want("wrong recipient", open(seed(3), v.Packet, now), ErrRecipient)

	bad := *v.Packet
	bad.Sig = proto.B64(make([]byte, ed25519.SignatureSize))
	want("bad signature", open(rcv, &bad, now), ErrSignature)

	// Someone else's key cannot take over a packet: the signature covers From.
	bad = *v.Packet
	bad.PK, bad.From = proto.B64(pub(seed(4))), proto.ID(pub(seed(4)))
	want("swapped sender", open(rcv, &bad, now), ErrSignature)

	// A signaling packet does not open as a handover, nor the reverse.
	sig, err := proto.Seal(inst, pub(rcv), []byte(`{}`), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	want("signaling label", open(rcv, sig, now), ErrSignature)
	if _, _, err := proto.Open(rcv, v.Packet); !errors.Is(err, proto.ErrBadSignature) {
		t.Errorf("handover opened as signaling: %v", err)
	}
	// Even with a signature under the right label, a key derived under the
	// other label does not decrypt.
	eph, _ := proto.UnB64(sig.Eph, 32)
	nonce, _ := proto.UnB64(sig.Nonce, 24)
	ct, _ := proto.UnB64(sig.CT, 0)
	m := append([]byte(Label+"\n"+sig.To+"\n"+sig.From+"\n"), eph...)
	forged := *sig
	forged.Sig = proto.B64(ed25519.Sign(inst, append(append(m, nonce...), ct...)))
	want("relabelled", open(rcv, &forged, now), ErrDamaged)

	seal := func(plain []byte) *proto.Packet {
		p, err := proto.SealAs(Label, inst, pub(rcv), plain, rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	want("not gzip", open(rcv, seal([]byte("{}")), now), ErrDamaged)

	newer := sample()
	newer.V = 2
	p, err := Seal(inst, pub(rcv), newer, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	want("newer", open(rcv, p, now), ErrNewer)
}

func TestLimits(t *testing.T) {
	p := sample()
	p.Projects = make([]Project, MaxProjects+1)
	if _, err := Seal(seed(1), pub(seed(2)), p, rand.Reader); !errors.Is(err, ErrTooLarge) {
		t.Errorf("projects: %v", err)
	}
	p = sample()
	// Every part within its bounds, the whole over them.
	channels := make([]Channel, MaxChannels)
	for i := range channels {
		channels[i] = Channel{N: i, Name: strings.Repeat("a", maxLabel)}
	}
	d := p.Projects[0].Devices[0]
	d.Channels, p.Projects[0].Devices = channels, nil
	for i := range 12 {
		d.ID = fmt.Sprintf("d%d", i)
		p.Projects[0].Devices = append(p.Projects[0].Devices, d)
	}
	if _, err := Seal(seed(1), pub(seed(2)), p, io.LimitReader(rand.Reader, 100)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("payload: %v", err)
	}
}

func TestPacketText(t *testing.T) {
	b, _ := json.Marshal(makeVector(t).Packet)
	l := QRLink(b)
	if l == "" || len(l) > MaxQRLink {
		t.Fatalf("link of %d bytes", len(l))
	}
	for _, in := range []string{string(b), l} {
		p, err := ParsePacket(in)
		if err != nil || p.To != proto.ID(pub(seed(2))) {
			t.Fatal(err)
		}
	}
	if QRLink(make([]byte, MaxQRLink)) != "" {
		t.Error("too large for a QR")
	}
	for _, in := range []string{"", "vnvr://handover?d=!!", "nonsense", strings.Repeat("a", MaxPacket+1)} {
		if _, err := ParsePacket(in); !errors.Is(err, ErrDamaged) {
			t.Errorf("%.20q: %v", in, err)
		}
	}
}

func TestReceiveLink(t *testing.T) {
	now := time.Unix(vectorNow, 0)
	l, secret, err := NewReceiveCode("Máy khách", 48*time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	if k, err := Key(secret); err != nil || !pub(k).Equal(l.Pub) {
		t.Fatal("secret does not match the link")
	}
	if l.Exp != now.Add(MaxCodeTTL).Unix() {
		t.Error("ttl not capped")
	}
	if _, err := ParseReceiveLink(l.String(), now.Add(MaxCodeTTL+time.Second)); !errors.Is(err, ErrCodeExpired) {
		t.Errorf("expired: %v", err)
	}
	l.LAN = []string{"192.168.1.5:4000"}
	if got, err := ParseReceiveLink(l.String(), now); err != nil || len(got.LAN) != 1 {
		t.Errorf("lan: %v", err)
	}
	for _, addr := range []string{"8.8.8.8:1", "127.0.0.1:1", "example.com:1", "192.168.1.5"} {
		l.LAN = []string{addr}
		if _, err := ParseReceiveLink(l.String(), now); !errors.Is(err, ErrLink) {
			t.Errorf("%s: %v", addr, err)
		}
	}
	if _, err := ParseReceiveLink("vnvr://pair?v=1", now); !errors.Is(err, ErrLink) {
		t.Error("pair link accepted")
	}
	if _, err := ParseReceiveLink("vnvr://receive?v=2", now); !errors.Is(err, ErrNewer) {
		t.Error("newer link")
	}
	if got := Clip("Đ"+strings.Repeat("ệ", 40), 64); len(got) > 64 || !strings.HasSuffix(got, "ệ") {
		t.Errorf("clip split a character: %q", got)
	}
}

func TestHostileContent(t *testing.T) {
	inst, rcv := seed(1), seed(2)
	now := time.Unix(vectorNow, 0)
	// Signed properly, so only the content checks can refuse it.
	open := func(p *Payload) error {
		b, _ := json.Marshal(p)
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		w.Write(b)
		w.Close()
		pkt, err := proto.SealAs(Label, inst, pub(rcv), z.Bytes(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = Open(rcv, pkt, now)
		return err
	}
	if err := open(sample()); err != nil {
		t.Fatal(err)
	}
	dev := func(p *Payload) *Device { return &p.Projects[0].Devices[0] }
	str := func(s string) *string { return &s }
	long := strings.Repeat("a", 100_000)
	cases := map[string]func(p *Payload){
		"host with path":      func(p *Payload) { dev(p).Host = str("evil/x?@127.0.0.1\r\n") },
		"host with user":      func(p *Payload) { dev(p).Host = str("a@127.0.0.1") },
		"host with port":      func(p *Payload) { dev(p).Host = str("10.0.0.1:80") },
		"host with zone":      func(p *Payload) { dev(p).Host = str("fe80::1%en0") },
		"no host":             func(p *Payload) { dev(p).Host = nil },
		"vendor":              func(p *Payload) { dev(p).Vendor = "evil" },
		"link":                func(p *Payload) { dev(p).Link = "usb" },
		"p2p without serial":  func(p *Payload) { d := dev(p); d.Link, d.Host, d.Port = "p2p", nil, nil },
		"p2p with host":       func(p *Payload) { d := dev(p); d.Link, d.Serial = "p2p", "ABC123" },
		"port":                func(p *Payload) { *dev(p).Port = 70000 },
		"project id":          func(p *Payload) { p.Projects[0].ID = "../../x" },
		"device id":           func(p *Payload) { dev(p).ID = ".." },
		"removed id":          func(p *Payload) { p.Projects[0].Removed = []string{"a/b"} },
		"kept and removed":    func(p *Payload) { p.Projects[0].Removed = []string{"device-1"} },
		"too many removed":    func(p *Payload) { p.Projects[0].Removed = make([]string, MaxRemoved+1) },
		"revision":            func(p *Payload) { p.Projects[0].Revision = math.MaxInt64 },
		"long device name":    func(p *Payload) { dev(p).Name = long },
		"long project name":   func(p *Payload) { p.Projects[0].Name = long },
		"long installer name": func(p *Payload) { p.Installer.Name = long },
		"long password":       func(p *Payload) { dev(p).Password = strings.Repeat("a", 257) },
		"control in name":     func(p *Payload) { dev(p).Name = "a\nb" },
		"bidi in name":        func(p *Payload) { p.Installer.Name = "a\u202eb" },
		"control in user":     func(p *Payload) { dev(p).User = "a\x00" },
		"bidi in channel":     func(p *Payload) { dev(p).Channels[0].Name = "\u2066x" },
		"negative channel":    func(p *Payload) { dev(p).Channels[0].N = -1 },
		"too many channels":   func(p *Payload) { dev(p).Channels = make([]Channel, MaxChannels+1) },
		"warranty":            func(p *Payload) { p.Projects[0].WarrantyUntil = "soon" },
		"huge exp":            func(p *Payload) { p.Exp = math.MaxInt64 },
		"lifetime over a day": func(p *Payload) { p.Exp = p.TS + 86401 },
	}
	for name, spoil := range cases {
		p := sample()
		spoil(p)
		if err := open(p); !errors.Is(err, ErrDamaged) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, h := range []string{"192.168.1.1", "fe80::1", "nha.ddns.net", "my_nvr.local."} {
		if !ValidHost(h) {
			t.Errorf("%s refused", h)
		}
	}
}

func TestReceiveLinkHostile(t *testing.T) {
	now := time.Unix(vectorNow, 0)
	link := ReceiveLink{Pub: pub(seed(2)), Exp: vectorNow + 60, Name: "a\u202eb\n"}
	if l, err := ParseReceiveLink(link.String(), now); err != nil || l.Name != "ab" {
		t.Fatalf("name %q %v", l.Name, err)
	}
	for _, exp := range []int64{math.MaxInt64, math.MaxInt64 / 1000, vectorNow + int64(MaxCodeTTL/time.Second) + 3600} {
		link.Exp = exp
		if _, err := ParseReceiveLink(link.String(), now); !errors.Is(err, ErrLink) {
			t.Errorf("exp %d: %v", exp, err)
		}
	}
	link.Exp = vectorNow + 60
	offCurve := make([]byte, 32)
	offCurve[0] = 2
	lowOrder := make([]byte, 32)
	lowOrder[0] = 1
	for _, k := range [][]byte{offCurve, lowOrder} {
		link.Pub = k
		if _, err := ParseReceiveLink(link.String(), now); err != ErrLink {
			t.Errorf("key %x: %v", k[:1], err)
		}
	}
}

func TestCompare(t *testing.T) {
	p := sample() // project-1 revision 2
	state := func(k ...Known) string { return Compare(k, "key-a", p)[0].State }
	known := func(key string, rev int) Known {
		return Known{ProjectID: "project-1", InstallerKey: key, Revision: rev}
	}
	for _, c := range []struct{ got, want string }{
		{state(), StateNew},
		{state(known("key-a", 1)), StateUpdate},
		{state(known("key-a", 2)), StateOld},
		{state(known("key-a", 3)), StateOld},
		{state(known("key-b", 1)), StateOtherInstaller},
		{state(known("key-b", 9), known("key-a", 1)), StateUpdate},
	} {
		if c.got != c.want {
			t.Errorf("%s, want %s", c.got, c.want)
		}
	}
}
