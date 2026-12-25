package coturnstats

import (
	"bufio"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	if u, ok := UserOf("turn/realm/turn.example.com/user/1700000000:abcdefghijklmnop.c2Vz/allocation/000000000000000012/traffic"); !ok || u != "1700000000:abcdefghijklmnop.c2Vz" {
		t.Fatal(u)
	}
	if u, ok := UserOf("turn/user/1:a.b/allocation/000000000000000001/traffic"); !ok || u != "1:a.b" {
		t.Fatal(u)
	}
	for _, ch := range []string{"turn/realm/r/user/u/allocation/1/total_traffic", "turn/realm/r/user/u/allocation/1/traffic/peer", "x"} {
		if _, ok := UserOf(ch); ok {
			t.Fatal(ch)
		}
	}
	if n := Bytes("rcvp=10, rcvb=1200, sentp=12, sentb=3400"); n != 4600 {
		t.Fatal(n)
	}
	if n := Bytes("garbage"); n != 0 {
		t.Fatal(n)
	}
}

// fakeRedis accepts AUTH and PSUBSCRIBE, then sends the given messages.
func fakeRedis(t *testing.T, password string, msgs [][2]string) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		br := bufio.NewReader(c)
		for {
			v, err := readValue(br)
			if err != nil {
				return
			}
			a, _ := v.([]any)
			if len(a) == 0 {
				return
			}
			switch strings.ToUpper(a[0].(string)) {
			case "AUTH":
				if a[1] != password {
					c.Write([]byte("-WRONGPASS invalid password\r\n"))
					return
				}
				c.Write([]byte("+OK\r\n"))
			case "PSUBSCRIBE":
				for i, p := range a[1:] {
					c.Write(command("psubscribe", p.(string)))
					_ = i
				}
				// Integer replies are RESP ':' but a bulk works for the test reader too.
				for _, m := range msgs {
					c.Write(command("pmessage", "turn/realm/*/user/*/allocation/*/traffic", m[0], m[1]))
				}
				time.Sleep(time.Second)
				return
			}
		}
	}()
	return ln.Addr().String()
}

func TestReader(t *testing.T) {
	addr := fakeRedis(t, "pw", [][2]string{
		{"turn/realm/r/user/1:aaaaaaaaaaaaaaaa.s1/allocation/000000000000000001/traffic", "rcvp=1, rcvb=100, sentp=1, sentb=200"},
		{"turn/realm/r/user/1:aaaaaaaaaaaaaaaa.s1/allocation/000000000000000001/total_traffic", "rcvp=1, rcvb=100, sentp=1, sentb=200"},
		{"turn/realm/r/user/1:aaaaaaaaaaaaaaaa.s1/allocation/000000000000000001/traffic", "rcvp=1, rcvb=5, sentp=1, sentb=5"},
	})
	var mu sync.Mutex
	got := map[string]int64{}
	up := make(chan bool, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &Reader{Addr: addr, Password: "pw", OnState: func(u bool) { up <- u },
		OnUsage: func(u string, n int64) { mu.Lock(); got[u] += n; mu.Unlock() }}
	go r.Run(ctx)
	if !<-up {
		t.Fatal("not subscribed")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := got["1:aaaaaaaaaaaaaaaa.s1"]
		mu.Unlock()
		if n == 310 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("got %v, want 310 (total_traffic ignored)", got)
}

func TestReaderWrongPassword(t *testing.T) {
	addr := fakeRedis(t, "pw", nil)
	r := &Reader{Addr: addr, Password: "nope"}
	if err := r.once(context.Background()); err == nil {
		t.Fatal("wrong password accepted")
	}
}
