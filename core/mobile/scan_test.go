package vnvrmobile

import (
	"encoding/json"
	"os"
	"testing"
)

// ScanLAN must return valid JSON with a devices array, whatever the network.
func TestScanLANShape(t *testing.T) {
	out, err := ScanLAN(300)
	if err != nil {
		t.Skipf("no usable interface here: %v", err)
	}
	var r struct{ Devices []map[string]any }
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Devices == nil {
		t.Fatalf("bad result %q: %v", out, err)
	}
	t.Logf("found %d", len(r.Devices))
}

func TestLocalNetworksShape(t *testing.T) {
	out, err := LocalNetworks()
	if err != nil {
		t.Skipf("no interfaces here: %v", err)
	}
	var r struct {
		Networks []struct{ Interface, Address, Prefix string }
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Networks == nil {
		t.Fatalf("bad result %q: %v", out, err)
	}
	t.Logf("%s", out)
}

// ScanHosts sweeps the real /24, so it runs only with VNVR_DISCOVERY_LIVE=1.
func TestScanHostsShape(t *testing.T) {
	if os.Getenv("VNVR_DISCOVERY_LIVE") != "1" {
		t.Skip("set VNVR_DISCOVERY_LIVE=1 to scan the real network")
	}
	out, err := ScanHosts(2000)
	if err != nil {
		t.Skipf("no usable interface here: %v", err)
	}
	var r struct{ Hosts []struct{ IP, Kind string } }
	if err := json.Unmarshal([]byte(out), &r); err != nil || r.Hosts == nil {
		t.Fatalf("bad result %q: %v", out, err)
	}
	for _, h := range r.Hosts {
		if h.IP == "" || h.Kind == "" {
			t.Errorf("host without ip or kind: %+v", h)
		}
	}
	t.Logf("found %d", len(r.Hosts))
}
