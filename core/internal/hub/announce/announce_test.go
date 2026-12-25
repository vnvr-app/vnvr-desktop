package announce

import (
	"bytes"
	"crypto/ed25519"
	"net"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

func testKey() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, 32)) }

func ask(t *testing.T, to net.Addr, q []byte) ([]byte, bool) {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.WriteTo(q, to); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	buf := make([]byte, 2048)
	n, _, err := c.ReadFrom(buf)
	if err != nil {
		return nil, false
	}
	return buf[:n], true
}

func TestProbeAnswer(t *testing.T) {
	a := New(Options{ProbeAddr: "127.0.0.1:0", NoMDNS: true})
	key := testKey()
	a.Start(key, func() proto.DiscoverInfo { return proto.DiscoverInfo{Name: "Home", Port: 41234} })
	defer a.Stop()
	addr := a.ProbeAddr()
	if addr == nil {
		t.Fatal("not listening")
	}
	nonce := bytes.Repeat([]byte{3}, proto.DiscoverNonceSize)
	q, _ := proto.DiscoverQuery(nonce)
	ans, ok := ask(t, addr, q)
	if !ok {
		t.Fatal("no answer")
	}
	if len(ans) > len(q) {
		t.Fatalf("answer %d > query %d", len(ans), len(q))
	}
	info, pub, err := proto.ParseDiscoverAnswer(ans, nonce)
	if err != nil || info.Name != "Home" || info.Port != 41234 || !pub.Equal(key.Public()) {
		t.Fatalf("%+v %v", info, err)
	}

	// Anything but a well-formed 256-byte query gets no answer.
	if _, ok := ask(t, addr, q[:200]); ok {
		t.Fatal("answered a short query")
	}
}

func TestProbeRateLimit(t *testing.T) {
	var l limiter
	now := time.Unix(100, 0)
	if !l.allow("a", now) || !l.allow("a", now) || l.allow("a", now) {
		t.Fatal("per-address limit")
	}
	for i := 0; i < maxPerSecond-2; i++ {
		if !l.allow(string(rune('b'+i)), now) {
			t.Fatalf("total limit too early at %d", i)
		}
	}
	if l.allow("z", now) {
		t.Fatal("total limit")
	}
	if !l.allow("a", now.Add(time.Second)) {
		t.Fatal("limit not reset after a second")
	}
}

func TestAllowedSource(t *testing.T) {
	for ip, want := range map[string]bool{
		"192.168.1.5": true, "10.0.0.1": true, "172.16.3.4": true, "169.254.1.1": true, "127.0.0.1": true,
		"8.8.8.8": false, "100.64.1.1": false,
	} {
		if got := allowedSource(net.ParseIP(ip)); got != want {
			t.Errorf("%s: %v", ip, got)
		}
	}
}

func TestStopAndRestart(t *testing.T) {
	a := New(Options{ProbeAddr: "127.0.0.1:0", NoMDNS: true})
	info := func() proto.DiscoverInfo { return proto.DiscoverInfo{Name: "Home"} }
	a.Start(testKey(), info)
	a.Start(testKey(), info) // same key: stays up
	if a.ProbeAddr() == nil {
		t.Fatal("not listening")
	}
	a.Stop()
	if a.ProbeAddr() != nil {
		t.Fatal("still listening")
	}
	a.Stop() // idempotent
}
