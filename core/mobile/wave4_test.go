package vnvrmobile

import (
	"context"
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/devtools"
)

func TestTraceStopsAtDestinationAndSilence(t *testing.T) {
	hop := func(reach int, mute map[int]bool) prober {
		return func(_ context.Context, ttl int) (netip.Addr, bool, error) {
			if mute[ttl] || (reach == 0 && ttl > 2) {
				return netip.Addr{}, false, nil
			}
			return netip.AddrFrom4([4]byte{10, 0, 0, byte(ttl)}), ttl == reach, nil
		}
	}
	hops, ok := trace(context.Background(), hop(3, map[int]bool{2: true}))
	if !ok || len(hops) != 3 || hops[1].IP != "" || hops[2].IP != "10.0.0.3" {
		t.Errorf("reached: %v %+v", ok, hops)
	}
	hops, ok = trace(context.Background(), hop(0, nil))
	if ok || len(hops) != 2 {
		t.Errorf("silence: %v %+v", ok, hops)
	}
}

func TestToolActivateAndViewer(t *testing.T) {
	fakeTools(t)
	old := toolActivate
	t.Cleanup(func() { toolActivate = old })
	var got devtools.ActivateSpec
	toolActivate = func(_ context.Context, s devtools.ActivateSpec) error {
		got = s
		if s.Password == "taken#Pass1" {
			return devtools.ErrAlreadyActive
		}
		return nil
	}
	p := map[string]any{"vendor": "dahua", "mac": "aa:bb:cc:dd:ee:ff", "newPassword": "New#Pass123", "user": "", "password": ""}
	r, err := tool(t, ToolActivate, p)
	if err != nil || r["user"] != "admin" || got.MAC != "aa:bb:cc:dd:ee:ff" || got.Password != "New#Pass123" {
		t.Errorf("activate: %v %v %+v", err, r, got)
	}
	p["newPassword"] = "taken#Pass1"
	if _, err := tool(t, ToolActivate, p); err == nil || !strings.HasPrefix(err.Error(), "Invalid: ") {
		t.Errorf("already active: %v", err)
	}
	// The fake Dahua driver offers no view-only account.
	c, err := tool(t, ToolConnect, nil)
	if err != nil || c["caps"].(map[string]any)["viewer"] != false {
		t.Errorf("viewer cap: %v %v", err, c["caps"])
	}
	if _, err := tool(t, ToolViewer, map[string]any{"vendor": "dahua", "newUser": "xem", "newPassword": "View#Pass1"}); ErrorCode(err.Error()) != "unsupported" {
		t.Errorf("viewer: %v", err)
	}
}

func TestModelLibraryAndSurvey(t *testing.T) {
	call := func(method, params string) (map[string]any, error) {
		out, err := Installer(method, params)
		var m map[string]any
		if err == nil {
			err = json.Unmarshal([]byte(out), &m)
		}
		return m, err
	}
	key := strings.Repeat("A", 43)
	dir, _ := json.Marshal(t.TempDir())
	if _, err := call("store.open", `{"dir":`+string(dir)+`,"key":"`+key+`"}`); err != nil {
		t.Fatal(err)
	}
	m, err := call("model.save", `{"name":" Cam 2MP ","watts":6.5}`)
	if err != nil || m["name"] != "Cam 2MP" {
		t.Fatalf("save: %v %v", m, err)
	}
	if _, err := call("model.save", `{"name":"x","watts":-1}`); err == nil {
		t.Error("negative watts accepted")
	}
	if s, err := call("store.snapshot", `{}`); err != nil || len(s["models"].([]any)) != 1 {
		t.Errorf("snapshot: %v %v", s, err)
	}
	if _, err := call("model.delete", `{"id":"`+m["id"].(string)+`"}`); err != nil {
		t.Error(err)
	}
}
