package rtc

import (
	"context"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/webrtc/v4"
)

func stunServer(t *testing.T, answer bool) string {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			m := &stun.Message{Raw: b[:n]}
			if answer && m.Decode() == nil {
				_, _ = pc.WriteTo(stun.MustBuild(m, stun.BindingSuccess).Raw, from)
			}
		}
	}()
	return pc.LocalAddr().String()
}

func TestPickTURN(t *testing.T) {
	up, silent := stunServer(t, true), stunServer(t, false)
	servers := func(udp string) []webrtc.ICEServer {
		return []webrtc.ICEServer{{URLs: []string{"stun:s:3478"}},
			{URLs: []string{"turn:" + udp + "?transport=udp", "turn:" + up + "?transport=tcp", "turns:h:443?transport=tcp"}, Username: "u", Credential: "p"}}
	}
	got := PickTURN(context.Background(), servers(up))
	want := []webrtc.ICEServer{{URLs: []string{"stun:s:3478"}}, {URLs: []string{"turn:" + up + "?transport=udp"}, Username: "u", Credential: "p"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	// UDP blocked: everything stays, after a short wait.
	start := time.Now()
	if got := PickTURN(context.Background(), servers(silent)); !reflect.DeepEqual(got, servers(silent)) || time.Since(start) > 2*time.Second {
		t.Fatalf("got %+v after %v", got, time.Since(start))
	}
	// No TURN: no wait.
	start = time.Now()
	only := []webrtc.ICEServer{{URLs: []string{"stun:s:3478"}}}
	if got := PickTURN(context.Background(), only); !reflect.DeepEqual(got, only) || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("got %+v", got)
	}
}

func TestUDPTURN(t *testing.T) {
	for u, want := range map[string]string{"turn:h:1?transport=udp": "h:1", "turn:h:1": "h:1", "turn:h": "h:3478", "turn:[::1]:5": "[::1]:5",
		"turn:h:1?transport=tcp": "", "turns:h:1": "", "stun:h:1": ""} {
		if got, ok := udpTURN(u); got != want || ok != (want != "") {
			t.Errorf("%s: %q %v", u, got, ok)
		}
	}
}
