package discovery

import (
	"context"
	"fmt"
	"net"
	"reflect"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		h    Host
		want string
	}{
		{Host{Via: []string{"sadp"}, Model: "DS-2CD2143G2-I"}, KindCamera},
		{Host{Via: []string{"sadp"}, Model: "DS-7608NI-K2"}, KindRecorder},
		{Host{Via: []string{"dhip"}, Model: "DHI-NVR4108HS-4KS2"}, KindRecorder},
		{Host{Via: []string{"onvif", "tcp"}, Ports: []int{80, 554}}, KindCamera},
		{Host{Via: []string{"port"}, Brand: "xmeye"}, KindCamera},
		{Host{Via: []string{"port"}}, KindOther},
		{Host{Via: []string{"tcp"}, Ports: []int{53, 80}}, KindRouter},
		{Host{Via: []string{"ssdp"}, Server: "Linux UPnP/1.0 miniupnpd/2.2"}, KindRouter},
		{Host{Via: []string{"tcp"}, Ports: []int{80, 9100}}, KindPrinter},
		{Host{Via: []string{"tcp"}, Ports: []int{445}}, KindComputer},
		{Host{Via: []string{"tcp"}, Ports: []int{62078}}, KindPhone},
		{Host{Via: []string{"tcp"}, Ports: []int{554}}, KindCamera},
		{Host{Via: []string{"arp"}}, KindOther},
	}
	for _, c := range cases {
		if got := classify(c.h); got != c.want {
			t.Errorf("%+v: %s, want %s", c.h, got, c.want)
		}
	}
}

func TestParseSSDP(t *testing.T) {
	src := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 1), Port: 1900}
	f, ok := parseSSDP([]byte("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=120\r\nST: upnp:rootdevice\r\nSERVER: Linux/4.4 UPnP/1.0 miniupnpd/2.1\r\nLOCATION: http://192.168.1.1:5000/rootDesc.xml\r\n\r\n"), src)
	if !ok || f.Host != "192.168.1.1" || f.Server != "Linux/4.4 UPnP/1.0 miniupnpd/2.1" || f.Vendor != "" {
		t.Fatalf("%+v %v", f, ok)
	}
	f, _ = parseSSDP([]byte("HTTP/1.1 200 OK\r\nSERVER: Linux, UPnP/1.0, Hikvision DS-2CD\r\n\r\n"), src)
	if f.Vendor != model.VendorHikvision {
		t.Fatalf("vendor %q", f.Vendor)
	}
	if _, ok := parseSSDP([]byte("M-SEARCH * HTTP/1.1\r\n\r\n"), src); ok {
		t.Fatal("a search is not an answer")
	}
}

func TestParseProcARP(t *testing.T) {
	got := parseProcARP("IP address       HW type     Flags       HW address            Mask     Device\n" +
		"192.168.1.1      0x1         0x2         AA:BB:CC:DD:EE:FF     *        eth0\n" +
		"192.168.1.9      0x1         0x0         00:00:00:00:00:00     *        eth0\n")
	if !reflect.DeepEqual(got, map[string]string{"192.168.1.1": "aa:bb:cc:dd:ee:ff"}) {
		t.Fatalf("%v", got)
	}
}

func TestScanHostsMerge(t *testing.T) {
	_, ipn, _ := net.ParseCIDR("192.168.1.0/24")
	ipn.IP = net.IPv4(192, 168, 1, 50).To4()
	hw, _ := net.ParseMAC("02:00:00:00:00:50")
	opts := HostOptions{
		ifaces: []ifaceInfo{{Iface: net.Interface{Name: "en0", HardwareAddr: hw}, Net: ipn}},
		scan: func(context.Context, Options) ([]model.Found, error) {
			return []model.Found{
				{Via: "sadp", Vendor: model.VendorHikvision, Host: "192.168.1.64", Port: 80, MAC: "44:19:b6:00:00:01", Model: "DS-2CD2143G2-I", Interface: "en0"},
				{Via: "ssdp", Host: "192.168.1.1", Server: "miniupnpd/2.1", Interface: "en0"},
				{Via: "dhip", Vendor: model.VendorDahua, Host: "192.168.2.108", Model: "IPC-HFW", Interface: "en0"}, // factory default, other subnet
				{Via: "onvif", Host: "10.0.0.5", Interface: "en0"},                                                  // other subnet, not a vendor search: dropped
			}, nil
		},
		hosts: func(*net.IPNet) []net.IP { return nil },
		arp: func() (map[string]string, error) {
			return map[string]string{"192.168.1.1": "68:9e:29:af:5c:fe", "192.168.1.30": "aa:00:00:00:00:30", "8.8.8.8": "aa:aa:aa:aa:aa:aa"}, nil
		},
		lookup: func(_ context.Context, ip string) string { return map[string]string{"192.168.1.1": "router.lan."}[ip] },
	}
	hs, err := ScanHosts(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Host{}
	for _, h := range hs {
		got[h.IP] = h
	}
	if len(hs) != 5 {
		t.Fatalf("want 5 hosts, got %d: %+v", len(hs), hs)
	}
	if h := got["192.168.1.64"]; h.Kind != KindCamera || h.Vendor != model.VendorHikvision || h.Port != 80 {
		t.Errorf("camera: %+v", h)
	}
	if h := got["192.168.1.1"]; h.Kind != KindRouter || h.MAC != "68:9e:29:af:5c:fe" || h.Hostname != "router.lan." && h.Hostname != "router.lan" {
		t.Errorf("router: %+v", h)
	}
	if h := got["192.168.1.50"]; !h.Self || h.Kind != KindComputer {
		t.Errorf("self: %+v", h)
	}
	if h := got["192.168.2.108"]; h.Kind != KindCamera {
		t.Errorf("factory default camera on another subnet: %+v", h)
	}
	if h := got["192.168.1.30"]; h.Kind != KindOther || !reflect.DeepEqual(h.Via, []string{"arp"}) {
		t.Errorf("arp only: %+v", h)
	}
	if hs[0].IP != "192.168.1.1" {
		t.Errorf("sorted by address: %s first", hs[0].IP)
	}
}

func TestOUIMaker(t *testing.T) {
	if ouiMaker("02:11:22:33:44:55") != "" || ouiMaker("") != "" {
		t.Fatal("randomised or empty MAC has no maker")
	}
	for mac, want := range map[string]string{
		"fc:b6:9d:c1:48:f8": "Dahua",
		"44-19-B6-00-00-01": "Hikvision",
		"24cf24814c96":      "Xiaomi Mobile Software",
	} {
		if got := ouiMaker(mac); got != want {
			t.Errorf("ouiMaker(%s) = %q, want %q", mac, got, want)
		}
	}
}

func TestDHIPInitAndReplyOrigin(t *testing.T) {
	src := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 108), Port: 37810}
	for init, want := range map[int]bool{405: false, 406: true} {
		body := fmt.Sprintf(`{"method":"client.notifyDevInfo","params":{"deviceInfo":{"DeviceType":"IPC-HFW1230S","Mac":"aa:bb:cc:00:11:22","Init":%d}}}`, init)
		f, ok := parseDHIP(dhipPacket(0, 1, []byte(body)), src)
		if !ok || f.Activated == nil || *f.Activated != want {
			t.Errorf("Init %d: activated %v", init, f.Activated)
		}
	}
	mac := "aa:bb:cc:00:11:22"
	for body, want := range map[string]bool{
		`{"method":"client.notifyDevInit","mac":"AA:BB:CC:00:11:22","params":{"result":true}}`: true,
		`{"method":"client.notifyDevInit","mac":"aa:bb:cc:99:99:99","params":{"result":true}}`: false,
		`{"method":"client.notifyEncryptInfo","params":{"pub":"N:AB,E:10001"}}`:                true,
		`{"method":"DevInit.account","mac":"aa:bb:cc:00:11:22","params":{}}`:                   false,
	} {
		if got := dhipFrom([]byte(body), mac); got != want {
			t.Errorf("dhipFrom(%s) = %v", body, got)
		}
	}
}
