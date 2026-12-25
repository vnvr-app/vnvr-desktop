package dahuap2p

import "testing"

func TestAddrReStripsAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"step 5: connecting to relay 203.0.113.7:8800 for agent info":    "step 5: connecting to relay • for agent info",
		"step 8: connecting to device public address [2001:db8::1]:5000": "step 8: connecting to device public address •",
		"step 12: attempting direct connection attempt=1":                "step 12: attempting direct connection attempt=1",
	} {
		if got := addrRe.ReplaceAllString(in, "•"); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}
