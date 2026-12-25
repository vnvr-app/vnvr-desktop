package discovery

import (
	"bytes"
	"crypto/ed25519"
	"net"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/mdns"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func hubKey() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, 32)) }

func TestParseHubAnswer(t *testing.T) {
	key := hubKey()
	nonce := bytes.Repeat([]byte{4}, proto.DiscoverNonceSize)
	ans, _ := proto.DiscoverAnswer(key, nonce, proto.DiscoverInfo{Name: "Shop", Port: 41234})
	src := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 20), Port: proto.DiscoverPort}
	f, ok := parseHubAnswer(ans, nonce, src)
	if !ok || f.Host != "192.168.1.20" || f.Port != 41234 || f.Hub == nil || !f.Hub.Verified ||
		f.Hub.Name != "Shop" || f.Hub.ID != proto.ID(key.Public().(ed25519.PublicKey)) {
		t.Fatalf("%+v %+v", f, f.Hub)
	}
	// An answer to someone else's query (another nonce) is dropped.
	if _, ok := parseHubAnswer(ans, bytes.Repeat([]byte{5}, proto.DiscoverNonceSize), src); ok {
		t.Fatal("answer for another nonce accepted")
	}
}

func TestParseHubMDNS(t *testing.T) {
	id := proto.ID(hubKey().Public().(ed25519.PublicKey))
	svc := mdns.Service{ID: id, Name: "Nhà Tôi", IPs: []net.IP{net.IPv4(192, 168, 1, 20)}}
	q, _ := mdns.Query(7)
	rep, ok, err := mdns.Answer(q, 50000, svc)
	if err != nil || !ok {
		t.Fatal(err)
	}
	f, ok := parseHubMDNS(rep.Msg, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 20), Port: mdns.Port})
	if !ok || f.Host != "192.168.1.20" || f.Hub == nil || f.Hub.Verified || f.Hub.Name != "Nhà Tôi" || f.Hub.ID != id {
		t.Fatalf("%+v %+v", f, f.Hub)
	}
	// An A record for another machine is not believed: the sender is listed.
	f, ok = parseHubMDNS(rep.Msg, &net.UDPAddr{IP: net.IPv4(192, 168, 1, 99), Port: mdns.Port})
	if !ok || f.Host != "192.168.1.99" {
		t.Fatalf("%+v", f)
	}
}

func TestMergeHubPrefersVerified(t *testing.T) {
	in := []model.Found{
		{Via: "vnvr", Host: "192.168.1.20", Hub: &model.FoundHub{ID: "gr2q7gf5lh6pzfdn", Name: "Shop"}, Interface: "en0"},
		{Via: "vnvr", Host: "192.168.1.20", Port: 41234, Hub: &model.FoundHub{ID: "gr2q7gf5lh6pzfdn", Name: "Shop", Verified: true, PK: "x"}, Interface: "en0"},
		{Via: "onvif", Host: "192.168.1.64", Vendor: model.VendorHikvision, Interface: "en0"},
	}
	out := mergeFound(in, nil)
	if len(out) != 2 {
		t.Fatalf("%+v", out)
	}
	h := out[0]
	if h.Host != "192.168.1.20" || h.Hub == nil || !h.Hub.Verified || h.Port != 41234 {
		t.Fatalf("%+v %+v", h, h.Hub)
	}
	if out[1].Hub != nil {
		t.Fatal("camera got a hub")
	}
}
