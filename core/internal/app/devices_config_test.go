package app_test

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func cfgEnv(t *testing.T) *env { return newEnv(t, cfgDeps) }

func cfgDeps(d *app.Deps) {
	d.FollowEvery = 20 * time.Millisecond
	d.FollowTimeout = 600 * time.Millisecond
	d.LocalNets = func() []netip.Prefix { return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")} }
}

func setCfg(t *testing.T, c *rpc.Client, id string, ch int, section string, v any, force bool) app.ConfigSetResult {
	t.Helper()
	raw, _ := json.Marshal(v)
	var r app.ConfigSetResult
	if err := call(c, app.MethodDevicesConfigSet, app.ConfigSetParams{DeviceID: id, Channel: ch, Section: section, Values: raw, Force: force}, &r); err != nil {
		t.Fatalf("set %s: %v", section, err)
	}
	return r
}

func waitFollow(t *testing.T, c *rpc.Client, want string) app.FollowState {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case n := <-c.Notifications:
			if n.Method != app.NotifyDevicesFollow {
				continue
			}
			var s app.FollowState
			b, _ := json.Marshal(n.Params)
			if err := json.Unmarshal(b, &s); err != nil {
				t.Fatal(err)
			}
			if s.State == want {
				return s
			}
			if s.State != "waiting" {
				t.Fatalf("follow ended %q, want %q", s.State, want)
			}
		case <-deadline:
			t.Fatalf("no follow %q", want)
		}
	}
}

func TestConfigGetAndSimpleSections(t *testing.T) {
	e := cfgEnv(t)
	c := e.connect()
	d := e.addHik(c)
	var cfg app.DeviceConfig
	if err := call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: d.ID, Channel: 2}, &cfg); err != nil {
		t.Fatal(err)
	}
	cp := cfg.Caps
	if !cp.Network || !cp.Ports || !cp.Name || !cp.ChannelTitle || !cp.Time || !cp.Encoding || !cp.Password || !cp.Reboot {
		t.Fatalf("caps %+v", cp)
	}
	if cfg.Network == nil || cfg.Network.Address != "192.168.1.64" || cfg.Encoding == nil || cfg.Encoding.MainOptions == nil || *cfg.ChannelTitle != "Camera 2" {
		t.Fatalf("config %+v", cfg)
	}
	// Without a channel, channel sections are not offered.
	var dev app.DeviceConfig
	if err := call(c, app.MethodDevicesConfigGet, app.ConfigGetParams{DeviceID: d.ID}, &dev); err != nil || dev.Caps.Encoding || dev.Encoding != nil {
		t.Fatalf("device config %+v %v", dev, err)
	}

	if r := setCfg(t, c, d.ID, 0, app.SecName, "Kho <1>", false); r.Applied || r.Check.OK {
		t.Fatalf("bad name accepted: %+v", r)
	}
	if r := setCfg(t, c, d.ID, 0, app.SecName, "Kho 1", false); !r.Applied || e.hik.Config().Name != "Kho 1" {
		t.Fatalf("name: %+v", r)
	}
	if r := setCfg(t, c, d.ID, 2, app.SecChannelTitle, "Cổng sau", false); !r.Applied {
		t.Fatalf("title: %+v", r)
	}
	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || list.Devices[0].Channels[1].Name != "Cổng sau" {
		t.Fatalf("channel name not kept in step: %v", err)
	}

	tc := *cfg.Time
	tc.NTPServer = ""
	if r := setCfg(t, c, d.ID, 0, app.SecTime, tc, false); r.Applied || r.Check.Errors[0].Field != "ntpServer" {
		t.Fatalf("time check: %+v", r)
	}
	tc.NTPServer, tc.OffsetSec = "time.google.com", 8*3600
	if r := setCfg(t, c, d.ID, 0, app.SecTime, tc, false); !r.Applied || e.hik.Config().Time.NTPServer != "time.google.com" {
		t.Fatalf("time: %+v", r)
	}

	enc := *cfg.Encoding
	enc.Main.Width, enc.Main.Height = 1000, 1000
	if r := setCfg(t, c, d.ID, 2, app.SecEncoding, enc, false); r.Applied || r.Check.OK {
		t.Fatalf("unsupported resolution accepted: %+v", r)
	}
	enc.Main.Width, enc.Main.Height, enc.Main.GOP = 1920, 1080, 200
	r := setCfg(t, c, d.ID, 2, app.SecEncoding, enc, false)
	if r.Applied || len(r.Check.Warnings) == 0 {
		t.Fatalf("long GOP should warn first: %+v", r)
	}
	if r := setCfg(t, c, d.ID, 2, app.SecEncoding, enc, true); !r.Applied || r.Config == nil || r.Config.Encoding.Main.Width != 1920 {
		t.Fatalf("encoding: %+v", r)
	}
}

func TestConfigNetworkFollowsNewAddress(t *testing.T) {
	e := cfgEnv(t)
	c := e.connect()
	d := e.addHik(c)
	e.hik.SetOnlyHosts(nil)
	n := e.hik.Config().Net
	other := n
	other.Gateway = "10.0.0.1"
	var chk app.ConfigCheck
	raw, _ := json.Marshal(other)
	if err := call(c, app.MethodDevicesConfigCheck, app.ConfigSetParams{DeviceID: d.ID, Section: app.SecNetwork, Values: raw}, &chk); err != nil || chk.OK {
		t.Fatalf("gateway outside the subnet passed: %+v %v", chk, err)
	}
	n.Address = "192.168.1.70"
	r := setCfg(t, c, d.ID, 0, app.SecNetwork, n, true)
	if !r.Applied || r.Follow == nil || r.Follow.State != "waiting" || r.Follow.Host != "192.168.1.70" {
		t.Fatalf("set network: %+v", r)
	}
	// A second write while following is refused.
	raw, _ = json.Marshal(n)
	var r2 app.ConfigSetResult
	err := call(c, app.MethodDevicesConfigSet, app.ConfigSetParams{DeviceID: d.ID, Section: app.SecNetwork, Values: raw, Force: true}, &r2)
	if err == nil {
		t.Fatal("write while following accepted")
	}
	s := waitFollow(t, c, "back")
	if s.Host != "192.168.1.70" || s.FromHost != "192.168.1.64" {
		t.Fatalf("follow %+v", s)
	}
	var list rpc.DevicesListResult
	if err := call(c, rpc.MethodDevicesList, nil, &list); err != nil || list.Devices[0].Host != "192.168.1.70" {
		t.Fatalf("host not stored: %+v %v", list, err)
	}
	if !strings.Contains(auditDetails(t, e), "192.168.1.70") {
		t.Fatal("network change not audited")
	}
}

func TestConfigNetworkUnchangedAndDropped(t *testing.T) {
	e := cfgEnv(t)
	c := e.connect()
	d := e.addHik(c)
	e.hik.SetOnlyHosts(nil)
	cf := e.hik.Config()
	var n drivers.NetConfig
	cf.Edit(func(c *fakes.FakeConfig) { c.IgnoreNetwork, n = true, c.Net })
	n.Address = "192.168.1.71"
	setCfg(t, c, d.ID, 0, app.SecNetwork, n, true)
	if s := waitFollow(t, c, "unchanged"); s.Host != "192.168.1.64" {
		t.Fatalf("unchanged: %+v", s)
	}
	// A device that drops the connection while it moves is still followed.
	cf.Edit(func(c *fakes.FakeConfig) { c.IgnoreNetwork, c.DropOnNetwork = false, true })
	n.Address = "192.168.1.72"
	if r := setCfg(t, c, d.ID, 0, app.SecNetwork, n, true); !r.Applied {
		t.Fatalf("dropped: %+v", r)
	}
	waitFollow(t, c, "back")
}

func TestConfigPasswordAndReboot(t *testing.T) {
	e := cfgEnv(t)
	c := e.connect()
	d := e.addHik(c)
	var res rpc.DeviceResult
	wantCode(t, call(c, app.MethodDevicesPassword, app.PasswordChangeParams{DeviceID: d.ID, Password: "short"}, &res), rpc.CodeInvalid)
	wantCode(t, call(c, app.MethodDevicesPassword, app.PasswordChangeParams{DeviceID: d.ID, Password: "admin-Pass1"}, &res), rpc.CodeInvalid)
	np := "New-" + password
	if err := call(c, app.MethodDevicesPassword, app.PasswordChangeParams{DeviceID: d.ID, Password: np}, &res); err != nil {
		t.Fatal(err)
	}
	if b, _ := e.vault.Get("device/" + d.ID); !strings.Contains(string(b), np) {
		t.Fatal("vault not updated")
	}
	if strings.Contains(auditDetails(t, e), np) || strings.Contains(e.logs.String(), np) {
		t.Fatal("new password in the audit log or the core log")
	}
	var fs app.FollowState
	if err := call(c, app.MethodDevicesReboot, rpc.DeviceIDParams{DeviceID: d.ID}, &fs); err != nil || fs.State != "waiting" || fs.Reason != "reboot" {
		t.Fatalf("reboot: %+v %v", fs, err)
	}
	waitFollow(t, c, "back")
	if e.hik.Config().Reboots != 1 {
		t.Fatal("not rebooted")
	}
}

func auditDetails(t *testing.T, e *env) string {
	t.Helper()
	rows, err := e.store.DB().Query(`SELECT detail FROM audit_log`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		b.WriteString(s)
	}
	return b.String()
}

func TestCheckNetwork(t *testing.T) {
	old := drivers.NetConfig{Address: "192.168.1.64", Mask: "255.255.255.0", Gateway: "192.168.1.1", DNS1: "8.8.8.8"}
	local := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	env := app.NetEnv{OtherHosts: []string{"192.168.1.200"}, LocalNets: local, InUse: func(a string) bool { return a == "192.168.1.90" }}
	cases := []struct {
		name          string
		edit          func(*drivers.NetConfig)
		errField      string
		warnField     string
		wantNoProblem bool
	}{
		{"same", func(*drivers.NetConfig) {}, "", "", true},
		{"bad address", func(n *drivers.NetConfig) { n.Address = "192.168.1" }, "address", "", false},
		{"bad mask", func(n *drivers.NetConfig) { n.Mask = "255.0.255.0" }, "mask", "", false},
		{"broadcast", func(n *drivers.NetConfig) { n.Address = "192.168.1.255" }, "address", "", false},
		{"gateway outside", func(n *drivers.NetConfig) { n.Gateway = "192.168.2.1" }, "gateway", "", false},
		{"gateway is self", func(n *drivers.NetConfig) { n.Gateway = "192.168.1.64" }, "gateway", "", false},
		{"taken by VNVR device", func(n *drivers.NetConfig) { n.Address = "192.168.1.200" }, "address", "", false},
		{"answers on LAN", func(n *drivers.NetConfig) { n.Address = "192.168.1.90" }, "", "address", false},
		{"other subnet", func(n *drivers.NetConfig) { n.Address, n.Gateway = "10.0.0.5", "10.0.0.1" }, "", "address", false},
		{"bad dns", func(n *drivers.NetConfig) { n.DNS2 = "dns.google" }, "dns2", "", false},
		{"to dhcp", func(n *drivers.NetConfig) { n.DHCP = true }, "", "dhcp", false},
		{"/16 ok", func(n *drivers.NetConfig) {
			n.Mask, n.Address, n.Gateway = "255.255.0.0", "192.168.1.80", "192.168.0.1"
		}, "", "", true},
	}
	for _, tc := range cases {
		n := old
		tc.edit(&n)
		r := app.CheckNetwork(old, n, env)
		has := func(l []app.ConfigIssue, f string) bool {
			for _, i := range l {
				if i.Field == f {
					return true
				}
			}
			return false
		}
		if tc.errField != "" && !has(r.Errors, tc.errField) {
			t.Errorf("%s: want error on %s, got %+v", tc.name, tc.errField, r)
		}
		if tc.warnField != "" && !has(r.Warnings, tc.warnField) {
			t.Errorf("%s: want warning on %s, got %+v", tc.name, tc.warnField, r)
		}
		if tc.wantNoProblem && (len(r.Errors) > 0 || len(r.Warnings) > 0) {
			t.Errorf("%s: unexpected %+v", tc.name, r)
		}
		if r.OK != (len(r.Errors) == 0) {
			t.Errorf("%s: OK mismatch", tc.name)
		}
	}
}

func TestCheckPorts(t *testing.T) {
	old := drivers.PortConfig{HTTP: 80, HTTPS: 443, RTSP: 554, SDK: 8000}
	if r := app.CheckPorts(old, drivers.PortConfig{HTTP: 554}); r.OK {
		t.Fatal("HTTP on the RTSP port... is allowed only when RTSP moves too")
	}
	if r := app.CheckPorts(old, drivers.PortConfig{HTTP: 8080, RTSP: 554}); !r.OK || len(r.Warnings) != 1 {
		t.Fatalf("http change: %+v", r)
	}
	if r := app.CheckPorts(old, drivers.PortConfig{SDK: 70000}); r.OK {
		t.Fatal("port out of range")
	}
}

func TestDiscoveryNetworkSet(t *testing.T) {
	e := cfgEnv(t)
	c := e.connect()
	e.hik.SetOnlyHosts(nil)
	n := e.hik.Config().Net
	n.Address = "192.168.1.80"
	p := app.DiscoveryNetworkParams{Host: "192.168.1.64", Vendor: "hikvision", MAC: "00-00-5E-00-53-01", Username: "admin", Password: password, Network: n, Force: true}
	var r app.DiscoveryNetworkResult
	// Another device at the same address: refused by MAC.
	bad := p
	bad.MAC = "00:00:5e:00:53:99"
	wantCode(t, call(c, app.MethodDiscoveryNetworkSet, bad, &r), rpc.CodeInvalid)
	if err := call(c, app.MethodDiscoveryNetworkSet, p, &r); err != nil || !r.Applied || r.State != "back" || r.Host != "192.168.1.80" {
		t.Fatalf("bulk ip: %+v %v", r, err)
	}
	if strings.Contains(auditDetails(t, e), password) {
		t.Fatal("password in the audit log")
	}
}
