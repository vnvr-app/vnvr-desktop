package discovery

import (
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// A brand hint from the port scan survives merging with a richer ONVIF record.
func TestMergeKeepsBrand(t *testing.T) {
	in := []model.Found{
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "192.168.1.30", Port: 8899, Model: "IPC", Interface: "en0"},
		{Via: "port", Brand: "xmeye", Host: "192.168.1.30", Port: 80, Interface: "en0"},
	}
	out := mergeFound(in, nil)
	if len(out) != 1 || out[0].Brand != "xmeye" || out[0].Model != "IPC" || out[0].Port != 8899 {
		t.Fatalf("merged %+v", out)
	}
}

func TestServicePortsHaveBrandOrVendor(t *testing.T) {
	for _, sp := range servicePorts {
		if sp.vendor == "" && sp.brand == "" {
			t.Errorf("port %d identifies nothing", sp.port)
		}
	}
}
