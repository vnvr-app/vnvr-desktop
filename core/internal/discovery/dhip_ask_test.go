package discovery

import (
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAskDahua(t *testing.T) {
	body, err := os.ReadFile("testdata/dhip_notify.json")
	if err != nil {
		t.Fatal(err)
	}
	answer := strings.Replace(strings.TrimSpace(string(body)), `"HttpPort":80`, `"HttpPort":8081`, 1)
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		buf := make([]byte, 2048)
		for i := 0; ; i++ {
			_, src, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if i == 0 {
				continue // lost: it must ask again
			}
			_, _ = c.WriteToUDP(dhipPacket(0, 2, []byte(answer)), src)
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	f, ok := askDahua(ctx, "127.0.0.1", c.LocalAddr().(*net.UDPAddr).Port)
	if !ok || f.Port != 8081 || f.Model != "DHI-NVR4108HS-4KS2" {
		t.Fatalf("got %+v, %v", f, ok)
	}
}

func TestAskDahuaNoAnswer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, ok := askDahua(ctx, "127.0.0.1", 9); ok {
		t.Fatal("an answer from nothing")
	}
	if _, ok := askDahua(ctx, "nvr.example.com", 9); ok {
		t.Fatal("a name is not asked")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
}
