package discovery

import (
	"bytes"
	"context"
	"encoding/xml"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// ONVIF WS-Discovery (WS-Discovery 2005/04 as profiled by ONVIF Core §7):
// a SOAP Probe goes to the link-local group 239.255.255.250:3702 and devices
// answer with a unicast ProbeMatches to the sender's address and port.
var wsdGroup = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 3702}

// ONVIFScanner implements WS-Discovery.
type ONVIFScanner struct{}

func (ONVIFScanner) Name() string { return "onvif" }

func (s ONVIFScanner) Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error {
	return runProbe(ctx, iface, probeSpec{
		via:   s.Name(),
		dests: func(*net.IPNet) []*net.UDPAddr { return []*net.UDPAddr{wsdGroup} },
		payloads: func() [][]byte {
			// Cameras answer NetworkVideoTransmitter; some recorders only
			// answer the generic device type, so ask for both.
			return [][]byte{
				wsdProbe(newUUID(), "dn:NetworkVideoTransmitter"),
				wsdProbe(newUUID(), "tds:Device"),
			}
		},
		parse: parseProbeMatches,
	}, out)
}

func wsdProbe(id, types string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>` +
		`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"` +
		` xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing"` +
		` xmlns:d="http://schemas.xmlsoap.org/ws/2005/04/discovery"` +
		` xmlns:dn="http://www.onvif.org/ver10/network/wsdl"` +
		` xmlns:tds="http://www.onvif.org/ver10/device/wsdl">` +
		`<s:Header>` +
		`<a:MessageID>uuid:` + id + `</a:MessageID>` +
		`<a:To s:mustUnderstand="1">urn:schemas-xmlsoap-org:ws:2005:04:discovery</a:To>` +
		`<a:Action s:mustUnderstand="1">http://schemas.xmlsoap.org/ws/2005/04/discovery/Probe</a:Action>` +
		`</s:Header>` +
		`<s:Body><d:Probe><d:Types>` + types + `</d:Types></d:Probe></s:Body>` +
		`</s:Envelope>`)
}

// probeMatches matches elements by local name only: devices use many
// different prefixes and some use the 2009 WS-Discovery namespace.
type probeMatches struct {
	Matches []struct {
		Address string `xml:"EndpointReference>Address"`
		Types   string `xml:"Types"`
		Scopes  string `xml:"Scopes"`
		XAddrs  string `xml:"XAddrs"`
	} `xml:"Body>ProbeMatches>ProbeMatch"`
}

func parseProbeMatches(data []byte, src *net.UDPAddr) (model.Found, bool) {
	if !bytes.Contains(data, []byte("ProbeMatch")) {
		return model.Found{}, false
	}
	var env probeMatches
	if err := xml.Unmarshal(data, &env); err != nil || len(env.Matches) == 0 {
		return model.Found{}, false
	}
	m := env.Matches[0]
	srcIP := src.IP.To4()
	if srcIP == nil {
		return model.Found{}, false
	}
	f := model.Found{
		Vendor: model.VendorONVIF,
		Host:   srcIP.String(),
	}
	f.Port = xaddrPort(strings.Fields(m.XAddrs), srcIP)

	scopes := parseScopes(m.Scopes)
	f.Model = scopes["hardware"]
	if mac := normMAC(scopes["mac"]); mac != "" {
		f.MAC = mac
	}
	f.Vendor = inferVendor(scopes["name"], scopes["hardware"], scopes["manufacturer"], scopes["mfr"])
	return f, true
}

// xaddrPort picks the device service URL that points at the address the
// answer came from (devices with several addresses list them all) and returns
// its port. It falls back to the first IPv4 URL, then to 80.
func xaddrPort(xaddrs []string, src net.IP) int {
	var first int
	for _, x := range xaddrs {
		u, err := url.Parse(x)
		if err != nil || u.Host == "" {
			continue
		}
		ip := net.ParseIP(u.Hostname()).To4()
		if ip == nil {
			continue
		}
		port := 80
		if u.Scheme == "https" {
			port = 443
		}
		if p, err := strconv.Atoi(u.Port()); err == nil && p > 0 && p < 65536 {
			port = p
		}
		if ip.Equal(src) {
			return port
		}
		if first == 0 {
			first = port
		}
	}
	if first != 0 {
		return first
	}
	return 80
}

// parseScopes reads ONVIF scope URIs such as
// onvif://www.onvif.org/hardware/DS-2CD2143G2-I into {"hardware": "DS-2CD2143G2-I"}.
// Keys are lower case; the first value of a key wins.
func parseScopes(s string) map[string]string {
	out := map[string]string{}
	for _, sc := range strings.Fields(s) {
		const pfx = "onvif://www.onvif.org/"
		if len(sc) <= len(pfx) || !strings.EqualFold(sc[:len(pfx)], pfx) {
			continue
		}
		rest := sc[len(pfx):]
		k, v, ok := strings.Cut(rest, "/")
		if !ok || v == "" {
			continue
		}
		if dv, err := url.PathUnescape(v); err == nil {
			v = dv
		}
		k = strings.ToLower(k)
		if _, dup := out[k]; !dup {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

// inferVendor guesses which native driver fits from ONVIF name/hardware
// scopes. It only claims a vendor on a clear sign; otherwise it is ONVIF.
func inferVendor(fields ...string) model.Vendor {
	for _, f := range fields {
		l := strings.ToLower(f)
		switch {
		case strings.Contains(l, "hikvision"), strings.Contains(l, "hilook"):
			return model.VendorHikvision
		case strings.Contains(l, "dahua"), strings.Contains(l, "kbvision"):
			return model.VendorDahua
		}
	}
	for _, f := range fields {
		u := strings.ToUpper(strings.TrimSpace(f))
		switch {
		case strings.HasPrefix(u, "DS-"): // Hikvision model numbers: DS-2CD…, DS-7608NI…
			return model.VendorHikvision
		case strings.HasPrefix(u, "DH-"), strings.HasPrefix(u, "DHI-"):
			return model.VendorDahua
		}
	}
	return model.VendorONVIF
}
