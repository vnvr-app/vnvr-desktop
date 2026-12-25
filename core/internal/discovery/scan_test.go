package discovery

import (
	"context"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func ptr(b bool) *bool { return &b }

func cidr(s string) *net.IPNet {
	ip, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	n.IP = ip.To4()
	return n
}

func TestMergeFound(t *testing.T) {
	nets := map[string]*net.IPNet{
		"en0": cidr("192.168.1.2/24"),
		"en7": cidr("10.0.0.2/24"),
	}
	in := []model.Found{
		// Hikvision NVR via ONVIF (on en0) and SADP (heard on both cards,
		// since SADP answers are multicast).
		{Via: "onvif", Vendor: model.VendorHikvision, Host: "192.168.1.10", Port: 80, Model: "DS-7608NI-K2", Interface: "en0"},
		{Via: "sadp", Vendor: model.VendorHikvision, Host: "192.168.1.10", Port: 80, MAC: "00:00:5e:00:53:0a",
			Model: "DS-7608NI-K2", Serial: "SN-A", Activated: ptr(true), Interface: "en7"},
		{Via: "sadp", Vendor: model.VendorHikvision, Host: "192.168.1.10", Port: 80, MAC: "00:00:5e:00:53:0a",
			Model: "DS-7608NI-K2", Serial: "SN-A", Activated: ptr(true), Interface: "en0"},
		// Dahua NVR: ONVIF reports only the IP, DHIP the rest.
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "192.168.1.108", Port: 8080, Interface: "en0"},
		{Via: "dhip", Vendor: model.VendorDahua, Host: "192.168.1.108", Port: 80, MAC: "00:00:5e:00:53:6c",
			Model: "DHI-NVR4108HS-4KS2", Serial: "SN-B", Interface: "en0"},
		// Same MAC seen at two addresses (DHCP lease changed mid-scan):
		// joined by MAC.
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "10.0.0.50", MAC: "00:00:5e:00:53:50", Port: 80, Interface: "en7"},
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "10.0.0.50", MAC: "00:00:5e:00:53:50", Port: 80, Interface: "en7"},
		// Unrelated generic camera.
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "192.168.1.9", Port: 80, Interface: "en0"},
	}
	got := mergeFound(in, nets)
	want := []model.Found{
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "10.0.0.50", MAC: "00:00:5e:00:53:50", Port: 80, Interface: "en7"},
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "192.168.1.9", Port: 80, Interface: "en0"},
		{Via: "sadp", Vendor: model.VendorHikvision, Host: "192.168.1.10", Port: 80, MAC: "00:00:5e:00:53:0a",
			Model: "DS-7608NI-K2", Serial: "SN-A", Activated: ptr(true), Interface: "en0"},
		{Via: "dhip", Vendor: model.VendorDahua, Host: "192.168.1.108", Port: 80, MAC: "00:00:5e:00:53:6c",
			Model: "DHI-NVR4108HS-4KS2", Serial: "SN-B", Interface: "en0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("merge mismatch:\n got:")
		for _, f := range got {
			t.Errorf("  %+v act=%v", f, f.Activated)
		}
	}
}

func TestMergeFoundFillsGaps(t *testing.T) {
	// ONVIF knows the MAC from a scope, SADP does not report one but has the
	// serial; the merged record has both, and the vendor protocol wins.
	in := []model.Found{
		{Via: "onvif", Vendor: model.VendorONVIF, Host: "192.168.1.64", MAC: "00:00:5e:00:53:64", Port: 80, Interface: "en0"},
		{Via: "sadp", Vendor: model.VendorHikvision, Host: "192.168.1.64", Serial: "SN-C", Model: "DS-2CD1023G0E-I", Activated: ptr(false), Interface: "en0"},
	}
	got := mergeFound(in, nil)
	if len(got) != 1 {
		t.Fatalf("got %d records", len(got))
	}
	m := got[0]
	if m.Via != "sadp" || m.Vendor != model.VendorHikvision || m.MAC != "00:00:5e:00:53:64" ||
		m.Serial != "SN-C" || m.Port != 80 || m.Activated == nil || *m.Activated {
		t.Errorf("merged %+v act=%v", m, m.Activated)
	}
}

func TestMergeFoundTransitive(t *testing.T) {
	// A shares IP with B, B shares MAC with C: all one device.
	in := []model.Found{
		{Via: "onvif", Host: "192.168.1.5"},
		{Via: "sadp", Host: "192.168.1.5", MAC: "00:00:5e:00:53:05"},
		{Via: "dhip", Host: "169.254.1.5", MAC: "00:00:5e:00:53:05"},
	}
	if got := mergeFound(in, nil); len(got) != 1 {
		t.Errorf("got %d records: %+v", len(got), got)
	}
	if got := mergeFound(nil, nil); len(got) != 0 {
		t.Errorf("empty input gave %v", got)
	}
}

func addr(s string) net.Addr {
	ip, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	n.IP = ip
	return n
}

func TestSelectInterfaces(t *testing.T) {
	up := net.FlagUp | net.FlagBroadcast | net.FlagMulticast
	cands := []ifaceInfo{
		{Iface: net.Interface{Name: "lo0", Flags: net.FlagUp | net.FlagLoopback | net.FlagMulticast}, Addrs: []net.Addr{addr("127.0.0.1/8")}},
		{Iface: net.Interface{Name: "en0", Flags: up}, Addrs: []net.Addr{addr("fe80::1/64"), addr("169.254.3.4/16"), addr("192.168.1.2/24")}},
		{Iface: net.Interface{Name: "en1", Flags: up}, Addrs: []net.Addr{addr("fe80::2/64")}},                                     // IPv6 only
		{Iface: net.Interface{Name: "en2", Flags: net.FlagBroadcast | net.FlagMulticast}, Addrs: []net.Addr{addr("10.1.0.2/24")}}, // down
		{Iface: net.Interface{Name: "utun3", Flags: net.FlagUp | net.FlagPointToPoint | net.FlagMulticast}, Addrs: []net.Addr{addr("100.64.0.2/32")}},
		{Iface: net.Interface{Name: "bridge100", Flags: up}, Addrs: []net.Addr{addr("192.168.64.1/24")}},
		{Iface: net.Interface{Name: "vEthernet (WSL)", Flags: up}, Addrs: []net.Addr{addr("172.20.0.1/20")}},
		{Iface: net.Interface{Name: "Ethernet 2", Flags: up}, Addrs: []net.Addr{addr("10.0.0.2/24")}},
		{Iface: net.Interface{Name: "Wi-Fi", Flags: up}, Addrs: []net.Addr{addr("169.254.9.9/16")}}, // link-local only: kept
	}
	names := func(l []ifaceInfo) []string {
		var out []string
		for _, i := range l {
			out = append(out, i.Iface.Name)
		}
		return out
	}

	got := selectInterfaces(cands, nil)
	if want := []string{"en0", "Ethernet 2", "Wi-Fi"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("default: got %v, want %v", names(got), want)
	}
	if got[0].Net.String() != "192.168.1.2/24" {
		t.Errorf("en0 address %v, want the non-link-local one", got[0].Net)
	}

	// Naming an interface bypasses the virtual filter but not the basics.
	got = selectInterfaces(cands, []string{"bridge100", "en1", "en2", "lo0"})
	if want := []string{"bridge100"}; !reflect.DeepEqual(names(got), want) {
		t.Errorf("named: got %v, want %v", names(got), want)
	}
}

func TestIsVirtual(t *testing.T) {
	for name, want := range map[string]bool{
		"en0": false, "eth0": false, "wlan0": false, "Ethernet": false, "Wi-Fi": false,
		"ap1": true, "awdl0": true, "llw0": true, "utun4": true, "docker0": true, "veth12ab": true,
		"VirtualBox Host-Only Network": true, "VMware Network Adapter VMnet8": true,
		"Local Area Connection* 2 (Microsoft Wi-Fi Direct Virtual Adapter)": true,
	} {
		if got := isVirtual(name); got != want {
			t.Errorf("isVirtual(%q) = %v, want %v", name, got, want)
		}
	}
}

// fakeScanner reports fixed results without touching the network.
type fakeScanner struct {
	name string
	res  []model.Found
	err  error
}

func (f fakeScanner) Name() string { return f.name }

func (f fakeScanner) Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error {
	if f.err != nil {
		return f.err
	}
	for _, r := range f.res {
		r.Via, r.Interface = f.name, iface.Name
		select {
		case out <- r:
		case <-ctx.Done():
			return nil
		}
	}
	<-ctx.Done()
	return nil
}

func TestScanWithFakeScanners(t *testing.T) {
	ifs := selectInterfacesForTest(t)
	opts := Options{
		Timeout:    150 * time.Millisecond,
		Interfaces: []string{ifs},
		Scanners: []Scanner{
			fakeScanner{name: "onvif", res: []model.Found{{Vendor: model.VendorONVIF, Host: "192.168.1.9", Port: 80}}},
			fakeScanner{name: "sadp", res: []model.Found{{Vendor: model.VendorHikvision, Host: "192.168.1.9", MAC: "00:00:5e:00:53:09", Serial: "SN"}}},
			fakeScanner{name: "dhip", err: errTest},
		},
	}
	start := time.Now()
	got, err := Scan(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("scan took %v", d)
	}
	if len(got) != 1 || got[0].Via != "sadp" || got[0].Port != 80 || got[0].Interface != ifs {
		t.Errorf("got %+v", got)
	}

	// Every scanner failing everywhere is an error.
	opts.Scanners = []Scanner{fakeScanner{name: "dhip", err: errTest}}
	if _, err := Scan(context.Background(), opts); err == nil {
		t.Error("want error when all scanners fail")
	}

	opts.Interfaces = []string{"no-such-interface"}
	if _, err := Scan(context.Background(), opts); err == nil {
		t.Error("want error for unknown interface")
	}
}

type testErr struct{}

func (testErr) Error() string { return "test failure" }

var errTest = testErr{}

// selectInterfacesForTest returns the name of one usable interface on this
// machine, or skips the test when there is none (e.g. a sandboxed CI runner).
func selectInterfacesForTest(t *testing.T) string {
	t.Helper()
	all, err := net.Interfaces()
	if err != nil {
		t.Skip(err)
	}
	var cands []ifaceInfo
	for _, ifi := range all {
		addrs, _ := ifi.Addrs()
		cands = append(cands, ifaceInfo{Iface: ifi, Addrs: addrs})
	}
	sel := selectInterfaces(cands, nil)
	if len(sel) == 0 {
		t.Skip("no usable network interface")
	}
	return sel[0].Iface.Name
}
