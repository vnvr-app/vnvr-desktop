package discovery

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func src(ip string) *net.UDPAddr { return &net.UDPAddr{IP: net.ParseIP(ip), Port: 40000} }

func TestParseProbeMatches(t *testing.T) {
	tests := []struct {
		file, from string
		want       model.Found
	}{
		{"onvif_hikvision.xml", "192.168.1.64", model.Found{
			Vendor: model.VendorHikvision, Host: "192.168.1.64", Port: 80,
			MAC: "00:00:5e:00:53:64", Model: "DS-2CD2143G2-I",
		}},
		{"onvif_dahua.xml", "192.168.1.108", model.Found{
			Vendor: model.VendorDahua, Host: "192.168.1.108", Port: 8080, Model: "NVR4108HS-4KS2",
		}},
		{"onvif_generic_2009.xml", "192.168.1.200", model.Found{
			Vendor: model.VendorONVIF, Host: "192.168.1.200", Port: 8443, Model: "C6F0SiZ0N0P0L0",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			got, ok := parseProbeMatches(readFixture(t, tt.file), src(tt.from))
			if !ok {
				t.Fatal("not parsed")
			}
			if got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestParseProbeMatchesRejects(t *testing.T) {
	for name, data := range map[string][]byte{
		"own probe": wsdProbe(newUUID(), "dn:NetworkVideoTransmitter"),
		"garbage":   []byte("ProbeMatch <<<"),
		"empty":     nil,
	} {
		if _, ok := parseProbeMatches(data, src("192.168.1.2")); ok {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestWSDProbeIsValidXML(t *testing.T) {
	p := wsdProbe("00000000-0000-4000-8000-000000000001", "dn:NetworkVideoTransmitter")
	var v struct {
		XMLName xml.Name
		Action  string `xml:"Header>Action"`
		Types   string `xml:"Body>Probe>Types"`
	}
	if err := xml.Unmarshal(p, &v); err != nil {
		t.Fatal(err)
	}
	if v.Action != "http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe" || v.Types != "dn:NetworkVideoTransmitter" {
		t.Errorf("unexpected probe %+v", v)
	}
}

func TestInferVendor(t *testing.T) {
	cases := map[string]model.Vendor{
		"HIKVISION":         model.VendorHikvision,
		"HiLook IPC":        model.VendorHikvision,
		"DS-7608NI-K2":      model.VendorHikvision,
		"Dahua":             model.VendorDahua,
		"DH-IPC-HFW1230S":   model.VendorDahua,
		"KBVISION":          model.VendorDahua,
		"IPC-B140H":         model.VendorONVIF, // HiLook and Dahua both use IPC-…
		"Uniview IPC2122LR": model.VendorONVIF,
		"":                  model.VendorONVIF,
	}
	for in, want := range cases {
		if got := inferVendor(in); got != want {
			t.Errorf("inferVendor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseSADP(t *testing.T) {
	got, ok := parseSADP(readFixture(t, "sadp_probematch.xml"), src("192.168.1.10"))
	if !ok {
		t.Fatal("not parsed")
	}
	if got.Activated == nil || !*got.Activated {
		t.Errorf("activated = %v, want true", got.Activated)
	}
	got.Activated = nil
	want := model.Found{
		Vendor: model.VendorHikvision, Host: "192.168.1.10", Port: 80,
		MAC: "00:00:5e:00:53:0a", Model: "DS-7608NI-K2", Serial: "DS-7608NI-K20820240101CCRRXXXXXXXXXWCVU",
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	// A factory-new camera on the default address, heard from another subnet.
	in, ok := parseSADP(readFixture(t, "sadp_inactive.xml"), src("192.168.1.64"))
	if !ok || in.Activated == nil || *in.Activated {
		t.Fatalf("inactive: ok=%v activated=%v", ok, in.Activated)
	}
	if in.Model != "DS-2CD1023G0E-I" || in.MAC != "00:00:5e:00:53:40" {
		t.Errorf("inactive: %+v", in)
	}
}

func TestParseSADPRejects(t *testing.T) {
	for name, data := range map[string][]byte{
		"own inquiry": sadpInquiry("00000000-0000-4000-8000-0000000000AA"),
		"other type":  []byte(`<?xml version="1.0"?><ProbeMatch><Types>update</Types><MAC>00-00-5e-00-53-01</MAC></ProbeMatch>`),
		"broken":      []byte(`<ProbeMatch><Types>inquiry`),
	} {
		if _, ok := parseSADP(data, src("192.168.1.2")); ok {
			t.Errorf("%s: parsed", name)
		}
	}
}

func TestDHIPPacketFraming(t *testing.T) {
	p := dhipSearch()
	if !bytes.HasPrefix(p, []byte("\x20\x00\x00\x00DHIP")) {
		t.Fatalf("bad magic % x", p[:8])
	}
	body := p[dhipHeaderLen:]
	if n := binary.LittleEndian.Uint32(p[16:]); int(n) != len(body) {
		t.Errorf("length field %d, body %d", n, len(body))
	}
	if n := binary.LittleEndian.Uint32(p[24:]); int(n) != len(body) {
		t.Errorf("second length field %d, body %d", n, len(body))
	}
	if !strings.Contains(string(body), `"DHDiscover.search"`) {
		t.Errorf("body %s", body)
	}
	// Our own search, heard back on the group, is not a device.
	if _, ok := parseDHIP(p, src("192.168.1.2")); ok {
		t.Error("own search parsed as a device")
	}
}

func TestParseDHIP(t *testing.T) {
	body := readFixture(t, "dhip_notify.json")
	pkt := dhipPacket(0, 0, bytes.TrimSpace(body))
	got, ok := parseDHIP(pkt, src("192.168.1.108"))
	if !ok {
		t.Fatal("not parsed")
	}
	want := model.Found{
		Vendor: model.VendorDahua, Host: "192.168.1.108", Port: 80,
		MAC: "00:00:5e:00:53:6c", Model: "DHI-NVR4108HS-4KS2", Serial: "XXXXXXXXXXXXXXX",
	}
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}

	// NUL padding after the body, and a length field shorter than the datagram.
	padded := append(pkt, make([]byte, 16)...)
	if _, ok := parseDHIP(padded, src("192.168.1.108")); !ok {
		t.Error("padded packet not parsed")
	}
	if _, ok := parseDHIP(bytes.TrimSpace(body), src("192.168.1.108")); ok {
		t.Error("body without DHIP header parsed")
	}
}

// TestParseDHIPCaptured uses a reply captured from a real Imou (Lechange
// firmware 2.680) camera, redacted, framed exactly as it arrived: header
// length fields equal to the body length and a trailing space in the body.
func TestParseDHIPCaptured(t *testing.T) {
	body := readFixture(t, "dhip_notify_imou.json")
	got, ok := parseDHIP(dhipPacket(0, 0, body), src("192.168.1.251"))
	if !ok {
		t.Fatal("not parsed")
	}
	want := model.Found{
		Vendor: model.VendorDahua, Host: "192.168.1.251", Port: 80,
		MAC: "00:00:5e:00:53:fb", Model: "IPC-A22E-B", Serial: "XXXXXXXXXXXXXXX",
	}
	// "Init":3206: low bits 2, set up (the camera was in use).
	if got.Activated == nil || !*got.Activated {
		t.Errorf("activated = %v, want true", got.Activated)
	}
	got.Activated = nil
	if got != want {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestNormMAC(t *testing.T) {
	cases := map[string]string{
		"00-00-5E-00-53-0A": "00:00:5e:00:53:0a",
		"00:00:5e:00:53:0a": "00:00:5e:00:53:0a",
		"0000.5e00.530a":    "00:00:5e:00:53:0a",
		"00:00:00:00:00:00": "",
		"nope":              "",
		"":                  "",
	}
	for in, want := range cases {
		if got := normMAC(in); got != want {
			t.Errorf("normMAC(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBroadcastAddr(t *testing.T) {
	_, n, _ := net.ParseCIDR("192.168.10.37/23")
	n.IP = net.ParseIP("192.168.10.37").To4()
	if got := broadcastAddr(n); !got.Equal(net.ParseIP("192.168.11.255")) {
		t.Errorf("got %v", got)
	}
}
