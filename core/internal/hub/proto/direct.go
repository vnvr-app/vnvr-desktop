package proto

import (
	"net"
	"strings"
)

// Direct signaling (docs/reference/hub-discovery.md): the Hub speaks the client's part
// of the relay protocol itself, on a TLS port of its private addresses.

// DirectConnPrefix starts the connection id of a client connected straight
// to the Hub. Messages from a relay never carry it.
const DirectConnPrefix = "direct:"

// MaxDirectAddrs bounds the addresses a Hub tells and a client tries.
const MaxDirectAddrs = 8

// IsDirectConn reports whether id belongs to a direct connection.
func IsDirectConn(id string) bool { return strings.HasPrefix(id, DirectConnPrefix) }

// DirectIP reports whether direct signaling may use ip: private,
// link-local or loopback, never a public address.
func DirectIP(ip net.IP) bool {
	return ip != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback())
}

// DirectAddrs keeps the usable, distinct "ip:port" entries of in.
func DirectAddrs(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, a := range in {
		host, port, err := net.SplitHostPort(a)
		if err != nil || port == "" || port == "0" || !DirectIP(net.ParseIP(host)) || seen[a] {
			continue
		}
		seen[a] = true
		if out = append(out, a); len(out) == MaxDirectAddrs {
			break
		}
	}
	return out
}
