package rtc

import (
	"net"
	"testing"
)

func TestUsableIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"192.168.1.10": true, "169.254.10.2": true, "100.64.0.5": true, "127.0.0.1": true,
		"fe80::1": false, "fd00::5": true, "2402:800::1": true,
	} {
		if got := usableIP(net.ParseIP(ip)); got != want {
			t.Errorf("%s: %v, want %v", ip, got, want)
		}
	}
}
