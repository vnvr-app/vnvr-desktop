package discovery

import "os"

// arpTable reads /proc/net/arp. Read only; nothing is sent.
func arpTable() (map[string]string, error) {
	b, err := os.ReadFile("/proc/net/arp")
	if err != nil {
		return nil, err
	}
	return parseProcARP(string(b)), nil
}
