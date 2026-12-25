package proto

import (
	"strings"
	"testing"
)

// The shape relay/cmd/vnvr-licence produces, signature zeroed (the Hub does
// not check signatures; the relay does).
const relayToken = "vnvr1.eyJpZCI6ImxpY190IiwiaHViIjoiYWJjZGVmZ2hpamtsbW5vcCIsInBsYW4iOiJjbG91ZCIsInR1cm5CeXRlcyI6NTAwMDAwMDAwMDAsInR1cm5TZXNzaW9ucyI6NiwiaWF0IjoxODAwMDAwMDAwLCJleHAiOjE4MDI1OTIwMDB9.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func TestParseLicence(t *testing.T) {
	l, err := ParseLicence(" " + relayToken + "\n")
	if err != nil || l.Hub != "abcdefghijklmnop" || l.TURNBytes != 50e9 || l.TURNSessions != 6 || l.Expires != 1802592000 || l.ID != "lic_t" {
		t.Fatalf("%+v %v", l, err)
	}
	for _, bad := range []string{"", "vnvr1.a", "vnvr2" + relayToken[5:], relayToken + "x", strings.Replace(relayToken, "eyJ", "!!!", 1)} {
		if _, err := ParseLicence(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
