package vnvrmobile

import (
	"context"
	"encoding/json"
	"net"
	"time"

	"github.com/wlynxg/anet"

	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func init() {
	// anet lists interfaces where the net package cannot (Android 11+); on iOS
	// it falls back to the net package.
	discovery.ListInterfaces = anet.Interfaces
	discovery.InterfaceAddrs = func(i net.Interface) ([]net.Addr, error) { return anet.InterfaceAddrsByInterface(&i) }
}

// ScanResult is the JSON of ScanLAN.
type ScanResult struct {
	Devices []model.Found `json:"devices"`
}

// ScanLAN looks for recorders and cameras on the phone's Wi-Fi for up to
// timeoutMs (capped at 10 s) and returns {"devices":[Found...]} (the desktop's
// discovery.scan shape). It uses the desktop scanners: ONVIF WS-Discovery,
// Hikvision SADP and Dahua DHIP (multicast/broadcast: on iOS these need the
// multicast entitlement and otherwise fail quietly) and a TCP check of vendor
// ports on the Wi-Fi's own /24, which needs only the Local Network permission.
// Cellular interfaces are point-to-point and never scanned.
func ScanLAN(timeoutMs int) (string, error) {
	res, err := discovery.Scan(context.Background(), discovery.Options{Timeout: time.Duration(timeoutMs) * time.Millisecond})
	if err != nil {
		return "", err
	}
	if res == nil {
		res = []model.Found{}
	}
	b, _ := json.Marshal(ScanResult{Devices: res})
	return string(b), nil
}

// LocalNetworks returns {"networks":[{interface, address, prefix}]}: the
// phone's networks a scan covers (its Wi-Fi), empty when on cellular only.
func LocalNetworks() (string, error) {
	n, err := discovery.Networks()
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(struct {
		Networks []discovery.Network `json:"networks"`
	}{n})
	return string(b), nil
}

// HostsResult is the JSON of ScanHosts.
type HostsResult struct {
	Hosts []model.Host `json:"hosts"`
}

// ScanHosts finds every device on the phone's Wi-Fi (the desktop Tools
// scan, discovery.ScanHosts): the vendor protocols and SSDP for up to
// timeoutMs (capped at 10 s), a TCP connect to common ports on each address
// of the Wi-Fi's /24, the neighbour table, reverse DNS and the MAC's maker.
// It returns {"hosts":[Host...]} sorted by address, each with a kind
// (camera, recorder, router, computer, printer, phone, other); the phone
// itself is marked self. On iOS without the multicast entitlement the
// protocol scan fails quietly and on Android 10+ and iOS the neighbour table
// is often hidden: hosts are still found by TCP, with fewer MACs and makers.
func ScanHosts(timeoutMs int) (string, error) {
	timeout := min(time.Duration(timeoutMs)*time.Millisecond, discovery.MaxTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), timeout+20*time.Second)
	defer cancel()
	res, err := discovery.ScanHosts(ctx, discovery.HostOptions{Timeout: timeout})
	if err != nil && len(res) == 0 {
		return "", err
	}
	if res == nil {
		res = []model.Host{}
	}
	b, _ := json.Marshal(HostsResult{Hosts: res})
	return string(b), nil
}
