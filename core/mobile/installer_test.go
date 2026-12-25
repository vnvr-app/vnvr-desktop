package vnvrmobile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestInstallerBridge(t *testing.T) {
	call := func(method string, params any) (map[string]any, error) {
		b, _ := json.Marshal(params)
		out, err := Installer(method, string(b))
		var m map[string]any
		if err == nil {
			err = json.Unmarshal([]byte(out), &m)
		}
		return m, err
	}
	if _, err := call("store.snapshot", map[string]any{}); err == nil || ErrorCode(err.Error()) != "store_closed" {
		t.Fatalf("%v", err)
	}
	key := strings.Repeat("A", 43) // 32 zero bytes
	if _, err := call("store.open", map[string]any{"dir": t.TempDir(), "key": key}); err != nil {
		t.Fatal(err)
	}
	s, err := call("store.snapshot", map[string]any{})
	if err != nil || s["activeProjectId"] != nil {
		t.Fatalf("%v %v", s, err)
	}
	for _, list := range []string{"customers", "projects", "devices"} {
		if l, ok := s[list].([]any); !ok || len(l) != 0 {
			t.Fatalf("%s is not an empty list: %v", list, s[list])
		}
	}
	for method, code := range map[string]string{"customer.save": "invalid", "handover.open": "package_damaged"} {
		if _, err := call(method, map[string]any{}); err == nil || ErrorCode(err.Error()) != code {
			t.Errorf("%s: %v", method, err)
		}
	}
}
