package devturn

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/pion/turn/v4"
)

func freePort(t *testing.T) string {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().String()
}

// TestUsageCounted relays bytes through an allocation and expects them
// reported under its TURN username.
func TestUsageCounted(t *testing.T) {
	var mu sync.Mutex
	got := map[string]int64{}
	addr := freePort(t)
	s, err := Start(addr, net.IPv4(127, 0, 0, 1), "s3cret", Options{Interval: 20 * time.Millisecond,
		OnUsage: func(u string, n int64) { mu.Lock(); got[u] += n; mu.Unlock() }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	user := strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10) + ":abcdefghijklmnop.sess"
	m := hmac.New(sha1.New, []byte("s3cret"))
	m.Write([]byte(user))
	pass := base64.StdEncoding.EncodeToString(m.Sum(nil))

	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	c, err := turn.NewClient(&turn.ClientConfig{TURNServerAddr: addr, STUNServerAddr: addr, Conn: conn,
		Username: user, Password: pass, Realm: "vnvr-dev"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Listen(); err != nil {
		t.Fatal(err)
	}
	relay, err := c.Allocate()
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	peer, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	msg := make([]byte, 1000)
	for i := 0; i < 5; i++ {
		if _, err := relay.WriteTo(msg, peer.LocalAddr()); err != nil {
			t.Fatal(err)
		}
	}
	_ = peer.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 2000)
	for i := 0; i < 5; i++ {
		if _, _, err := peer.ReadFrom(buf); err != nil {
			t.Fatalf("peer read %d: %v", i, err)
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := got[user]
		mu.Unlock()
		if n >= 5000 {
			if s.AllocationCount() != 1 {
				t.Fatal("allocations", s.AllocationCount())
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("usage %v, want 5000 bytes for %s", got, user)
}
