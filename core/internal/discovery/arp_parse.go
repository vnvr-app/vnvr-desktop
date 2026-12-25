package discovery

import "strings"

// parseProcARP parses Linux /proc/net/arp:
//
//	IP address       HW type     Flags       HW address            Mask     Device
//	192.168.1.1      0x1         0x2         aa:bb:cc:dd:ee:ff     *        eth0
//
// Flags 0x0 is an incomplete entry.
func parseProcARP(s string) map[string]string {
	out := map[string]string{}
	for i, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 4 || f[2] == "0x0" {
			continue
		}
		if mac := normMAC(f[3]); mac != "" && mac != "00:00:00:00:00:00" {
			out[f[0]] = mac
		}
	}
	return out
}
