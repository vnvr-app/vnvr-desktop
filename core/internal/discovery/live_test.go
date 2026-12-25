package discovery

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveScan sends real probes on this machine's LAN. It only runs when
// VNVR_DISCOVERY_LIVE=1; set VNVR_DISCOVERY_IFACES=en0,en7 to pick cards.
func TestLiveScan(t *testing.T) {
	if os.Getenv("VNVR_DISCOVERY_LIVE") != "1" {
		t.Skip("set VNVR_DISCOVERY_LIVE=1 to probe the real network")
	}
	var opts Options
	opts.Timeout = 4 * time.Second
	if s := os.Getenv("VNVR_DISCOVERY_IFACES"); s != "" {
		opts.Interfaces = strings.Split(s, ",")
	}
	found, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		act := "-"
		if f.Activated != nil {
			act = map[bool]string{true: "yes", false: "NO"}[*f.Activated]
		}
		t.Logf("%-5s %-9s %-15s :%-5d %-17s %-22s activated=%s if=%s",
			f.Via, f.Vendor, f.Host, f.Port, f.MAC, f.Model, act, f.Interface)
	}
	t.Logf("%d device(s)", len(found))
}
