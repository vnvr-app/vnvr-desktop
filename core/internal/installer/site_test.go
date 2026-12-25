package installer

import (
	"strings"
	"testing"
)

// A device received from an installer keeps its site mark through the store.
func TestDeviceSiteKept(t *testing.T) {
	s := &Service{}
	mustCall(t, s, MethodOpen, map[string]any{"dir": t.TempDir(), "key": strings.Repeat("A", 43)})
	d := map[string]any{"id": "d1", "name": "Gate", "link": "address", "vendor": "onvif", "host": "192.168.1.64", "user": "admin", "password": "",
		"site": map[string]any{"id": "s1", "name": "Home", "installer": "Nam"}}
	mustCall(t, s, MethodDeviceSave, d)
	delete(d, "site")
	mustCall(t, s, MethodDeviceSave, d)
	if !strings.Contains(string(s.state.Devices[0].Site), `"s1"`) {
		t.Fatalf("site lost: %s", s.state.Devices[0].Site)
	}
}
