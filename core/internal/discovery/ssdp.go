package discovery

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"net/http"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// SSDPScanner sends a UPnP M-SEARCH to 239.255.255.250:1900 and reports
// whoever answers: routers, TVs, NAS, printers and many cameras. It is part
// of the Tools scan (ScanHosts), not DefaultScanners: the Add device list
// stays cameras and recorders.
type SSDPScanner struct{}

// Name implements Scanner.
func (SSDPScanner) Name() string { return "ssdp" }

var ssdpGroup = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}

// Scan implements Scanner.
func (SSDPScanner) Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error {
	return runProbe(ctx, iface, probeSpec{
		via:      "ssdp",
		dests:    func(*net.IPNet) []*net.UDPAddr { return []*net.UDPAddr{ssdpGroup} },
		payloads: func() [][]byte { return [][]byte{ssdpSearch} },
		parse:    parseSSDP,
	}, out)
}

var ssdpSearch = []byte("M-SEARCH * HTTP/1.1\r\n" +
	"HOST: 239.255.255.250:1900\r\n" +
	"MAN: \"ssdp:discover\"\r\n" +
	"MX: 1\r\n" +
	"ST: ssdp:all\r\n\r\n")

// parseSSDP reads an M-SEARCH answer (an HTTP response over UDP).
func parseSSDP(data []byte, src *net.UDPAddr) (model.Found, bool) {
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(data)), nil)
	if err != nil {
		return model.Found{}, false
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return model.Found{}, false
	}
	f := model.Found{Host: src.IP.String(), Server: strings.TrimSpace(resp.Header.Get("Server"))}
	if len(f.Server) > 120 {
		f.Server = f.Server[:120]
	}
	// Only a vendor named in the header; inferVendor's ONVIF default would
	// make every router look like a camera.
	if v := inferVendor(f.Server); v != model.VendorONVIF {
		f.Vendor = v
	}
	return f, true
}
