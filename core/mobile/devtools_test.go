package vnvrmobile

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// fakeTools points DeviceTool at one fake Dahua device at 192.168.1.108.
func fakeTools(t *testing.T) *fakes.Driver {
	t.Helper()
	d := &fakes.Driver{VendorName: model.VendorDahua, Username: "admin", Password: "Old#Pass1"}
	reg := fakes.NewRegistry(d)
	oldDrv, oldEvery, oldLimit, oldUse, oldNets := toolDriver, toolFollowEvery, toolFollowLimit, toolInUse, toolLocalNets
	toolDriver, toolFollowEvery, toolFollowLimit = reg.Get, time.Millisecond, 200*time.Millisecond
	toolInUse = func(string) bool { return false }
	toolLocalNets = func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")} }
	t.Cleanup(func() {
		toolDriver, toolFollowEvery, toolFollowLimit, toolInUse, toolLocalNets = oldDrv, oldEvery, oldLimit, oldUse, oldNets
	})
	return d
}

func tool(t *testing.T, method string, p map[string]any) (map[string]any, error) {
	t.Helper()
	base := map[string]any{"host": "192.168.1.108", "user": "admin", "password": "Old#Pass1", "offsetSec": 7 * 3600}
	for k, v := range p {
		base[k] = v
	}
	b, _ := json.Marshal(base)
	out, err := DeviceTool(method, string(b))
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("bad JSON %q: %v", out, err)
	}
	return m, nil
}

func TestToolConnect(t *testing.T) {
	d := fakeTools(t)
	d.ClockOffset = 90 * time.Second
	r, err := tool(t, ToolConnect, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r["vendor"] != "dahua" || r["name"] != "FAKE-dahua" {
		t.Fatalf("connect = %v", r)
	}
	caps := r["caps"].(map[string]any)
	for _, k := range []string{"network", "name", "time", "password", "reboot"} {
		if caps[k] != true {
			t.Errorf("cap %s missing: %v", k, caps)
		}
	}
	if n := r["network"].(map[string]any); n["address"] != "192.168.1.108" {
		t.Errorf("network = %v", n)
	}
	if _, err := tool(t, ToolConnect, map[string]any{"password": "wrong"}); err == nil || ErrorCode(err.Error()) != "device_auth" {
		t.Errorf("wrong password: %v", err)
	}
}

func TestToolNameTimeReboot(t *testing.T) {
	d := fakeTools(t)
	if _, err := tool(t, ToolName, map[string]any{"vendor": "dahua", "name": "Gate <1>"}); err == nil || !strings.HasPrefix(err.Error(), "Invalid: ") {
		t.Errorf("bad name accepted: %v", err)
	}
	if _, err := tool(t, ToolName, map[string]any{"vendor": "dahua", "name": " Gate 1 "}); err != nil || d.Config().Name != "Gate 1" {
		t.Errorf("name: %v %q", err, d.Config().Name)
	}
	d.ClockOffset = time.Hour
	if _, err := tool(t, ToolTimeSync, map[string]any{"vendor": "dahua"}); err != nil || d.ClockSets() != 1 {
		t.Errorf("time sync: %v (sets %d)", err, d.ClockSets())
	}
	if _, err := tool(t, ToolReboot, map[string]any{"vendor": "dahua"}); err != nil || d.Config().Reboots != 1 {
		t.Errorf("reboot: %v", err)
	}
}

func TestToolPassword(t *testing.T) {
	d := fakeTools(t)
	for _, pw := range []string{"short", "alllowercase", "admin#Pass1", "Old#Pass1"} {
		if _, err := tool(t, ToolPassword, map[string]any{"vendor": "dahua", "newPassword": pw}); err == nil || !strings.HasPrefix(err.Error(), "Invalid: ") {
			t.Errorf("%q accepted: %v", pw, err)
		}
	}
	r, err := tool(t, ToolPassword, map[string]any{"vendor": "dahua", "newPassword": "New#Pass2"})
	if err != nil || r["verified"] != true || d.Password != "New#Pass2" {
		t.Fatalf("change: %v %v", r, err)
	}
}

func TestToolNetwork(t *testing.T) {
	d := fakeTools(t)
	net := func(addr, gw string) map[string]any {
		return map[string]any{"vendor": "dahua", "network": map[string]any{"address": addr, "mask": "255.255.255.0", "gateway": gw}}
	}
	for _, c := range [][2]string{{"192.168.1.0", "192.168.1.1"}, {"192.168.1.20", "10.0.0.1"}, {"300.1.1.1", ""}} {
		if _, err := tool(t, ToolNetwork, net(c[0], c[1])); err == nil || !strings.HasPrefix(err.Error(), "Invalid: ") {
			t.Errorf("%v accepted: %v", c, err)
		}
	}
	p := net("192.168.1.20", "192.168.1.1")
	p["mac"] = "aa:bb:cc:dd:ee:ff"
	if _, err := tool(t, ToolNetwork, p); err == nil {
		t.Error("another device's MAC accepted")
	}
	// No DNS: a warning the user must accept, listed by network.check.
	if _, err := tool(t, ToolNetwork, net("192.168.1.20", "192.168.1.1")); err == nil || !strings.HasPrefix(err.Error(), "Invalid: ") {
		t.Errorf("warning not confirmed but written: %v", err)
	}
	c, err := tool(t, ToolNetworkCheck, net("10.0.0.20", "10.0.0.1"))
	if err != nil || c["ok"] != true {
		t.Fatalf("check: %v %v", c, err)
	}
	var msgs []string
	for _, w := range c["warnings"].([]any) {
		msgs = append(msgs, w.(map[string]any)["message"].(string))
	}
	if !slices.Contains(msgs, "This phone is not on the {subnet} network, so the app will not reach the device at its new address.") {
		t.Errorf("warnings = %q", msgs)
	}
	p = net("192.168.1.20", "192.168.1.1")
	p["force"] = true
	r, err := tool(t, ToolNetwork, p)
	if err != nil || r["state"] != "back" || r["host"] != "192.168.1.20" || d.Config().Net.Address != "192.168.1.20" {
		t.Fatalf("move: %v %v", r, err)
	}
}
