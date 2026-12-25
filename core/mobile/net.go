package vnvrmobile

import (
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/rtc"
)

// skipIfaces are interfaces ICE should not gather host candidates on, on
// phones: Apple Wireless Direct Link / low-latency WLAN, the system utun
// tunnels iOS always has (link-local only), hotspot bridges, Wi-Fi Direct,
// and Android's dummy interfaces. Wi-Fi (en0/wlan0), cellular
// (pdp_ip*/rmnet*/ccmni*) and Android VPNs (tun*) stay.
var skipIfaces = []string{"awdl", "llw", "utun", "ipsec", "bridge", "ap", "anpi", "gif", "stf", "p2p", "dummy", "XHC"}

func usableInterface(name string) bool {
	for _, p := range skipIfaces {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return true
}

// mobileRTC is the Pion setup on phones. Interface listing goes through
// Pion's stdnet, which uses github.com/wlynxg/anet: on Android 11+ (API 30)
// net.Interfaces/InterfaceAddrs fail (golang/go#40569, netlink RTM_GETLINK
// is denied by SELinux) and anet lists them with RTM_GETADDR instead.
func mobileRTC() rtc.Options {
	return rtc.Options{InterfaceFilter: usableInterface, DisableMDNS: true, FailedAfter: 10 * time.Second}
}
