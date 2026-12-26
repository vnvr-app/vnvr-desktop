package hubtest

import (
	"net"
	"testing"

	"github.com/pion/turn/v5"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// StartTURN runs a TURN server over UDP for the length of the test and
// returns its ICE server entry.
//
// It listens on this machine's own network address, not 127.0.0.1: Pion
// reaches a TURN server from a socket bound to a network address (loopback
// is not one it gathers), and Windows cannot send from such a socket to
// 127.0.0.1.
func StartTURN(t testing.TB) proto.ICEServer {
	t.Helper()
	ip := hostIP()
	pc, err := net.ListenPacket("udp4", net.JoinHostPort(ip.String(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := turn.NewServer(turn.ServerConfig{
		Realm: "vnvr-test",
		AuthHandler: func(ra *turn.RequestAttributes) (string, []byte, bool) {
			return ra.Username, turn.GenerateAuthKey(ra.Username, ra.Realm, "pass"), true
		},
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: pc,
			RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{RelayAddress: ip, Address: ip.String()}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return proto.ICEServer{URLs: []string{"turn:" + pc.LocalAddr().String()}, Username: "viewer", Credential: "pass"}
}

// hostIP is the IPv4 address this machine sends to the internet from, or
// 127.0.0.1 without a network. Nothing is sent: connecting a UDP socket only
// picks the route.
func hostIP() net.IP {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return net.IPv4(127, 0, 0, 1)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP
}
