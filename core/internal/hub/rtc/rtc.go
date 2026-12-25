// Package rtc holds the Pion setup shared by both ends of a remote session
// (the Hub's peer package and the client's session package) without pulling
// in the Hub side (app, store, recorder). The mobile bridge (core/mobile)
// depends on it through session.
package rtc

import (
	"net"
	"strings"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/webrtc/v4"
)

// Options tune the Pion API. The zero value is what the desktop uses.
type Options struct {
	// InterfaceFilter, if set, limits which network interfaces ICE gathers
	// host candidates on (mobile: skip VPN/cellular-tethering oddities).
	InterfaceFilter func(name string) bool
	// IncludeLoopback gathers loopback candidates (tests on one machine).
	IncludeLoopback bool
	// DisableMDNS turns off mDNS (.local) candidates and queries. Phones
	// skip it: iOS needs a multicast entitlement for it and the Hub sends
	// plain host candidates anyway.
	DisableMDNS bool
	// FailedAfter is how long a silent path is kept once it counts as
	// disconnected (0: Pion's 25 s). Phones change networks: they give up
	// sooner and connect again.
	FailedAfter time.Duration
}

// NewAPI is the Pion API both sides use: detached DataChannels.
func NewAPI() *webrtc.API { return NewAPIWith(Options{}) }

// NewAPIWith is NewAPI with options.
func NewAPIWith(o Options) *webrtc.API {
	var se webrtc.SettingEngine
	se.DetachDataChannels()
	if o.InterfaceFilter != nil {
		se.SetInterfaceFilter(o.InterfaceFilter)
	}
	se.SetIPFilter(usableIP)
	if o.DisableMDNS {
		se.SetICEMulticastDNSMode(ice.MulticastDNSModeDisabled)
	}
	if o.FailedAfter > 0 {
		se.SetICETimeouts(5*time.Second, o.FailedAfter, 2*time.Second)
	}
	if o.IncludeLoopback {
		se.SetIncludeLoopbackCandidate(true)
	}
	return webrtc.NewAPI(webrtc.WithSettingEngine(se))
}

// usableIP leaves out IPv6 link-local addresses (fe80::). They mean nothing
// without the interface they belong to, which a candidate cannot name, and a
// computer has one on every virtual interface (virtual machines, VPNs,
// AirDrop): trying each against each crowds out the path that works.
func usableIP(ip net.IP) bool {
	return ip.To4() != nil || !ip.IsLinkLocalUnicast()
}

// GatherMax bounds the wait for ICE candidates.
const GatherMax = 5 * time.Second

// gatherGrace is left for the other candidates once the needed one is there.
const gatherGrace = 300 * time.Millisecond

// Gather returns a function that waits until pc has the candidates worth
// sending; call Gather before SetLocalDescription. There is no trickle ICE,
// so waiting for every candidate would cost the full GatherMax whenever one
// interface or TURN transport does not answer (usual on mobile networks).
// It is enough to have a relay candidate when there is a TURN server, or a
// server-reflexive one when there is only STUN.
func Gather(pc *webrtc.PeerConnection) (wait func()) {
	need := webrtc.ICECandidateTypeHost
	for _, s := range pc.GetConfiguration().ICEServers {
		for _, u := range s.URLs {
			if strings.HasPrefix(u, "turn") {
				need = webrtc.ICECandidateTypeRelay
			} else if need == webrtc.ICECandidateTypeHost {
				need = webrtc.ICECandidateTypeSrflx
			}
		}
	}
	all := webrtc.GatheringCompletePromise(pc)
	enough := make(chan struct{}, 1)
	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c != nil && c.Typ == need && need != webrtc.ICECandidateTypeHost {
			select {
			case enough <- struct{}{}:
			default:
			}
		}
	})
	return func() {
		select {
		case <-all:
		case <-time.After(GatherMax):
		case <-enough:
			select {
			case <-all:
			case <-time.After(gatherGrace):
			}
		}
	}
}

// Path returns "lan", "p2p" or "relay" for the selected candidate pair, and
// its round-trip time in milliseconds.
func Path(pc *webrtc.PeerConnection) (string, int) {
	sctp := pc.SCTP()
	if sctp == nil {
		return "", 0
	}
	pair, err := sctp.Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || pair == nil || pair.Local == nil || pair.Remote == nil {
		return "", 0
	}
	path := "p2p"
	switch {
	case pair.Local.Typ == webrtc.ICECandidateTypeRelay || pair.Remote.Typ == webrtc.ICECandidateTypeRelay:
		path = "relay"
	case pair.Local.Typ == webrtc.ICECandidateTypeHost && pair.Remote.Typ == webrtc.ICECandidateTypeHost:
		path = "lan"
	}
	rtt := 0
	for _, st := range pc.GetStats() {
		if cp, ok := st.(webrtc.ICECandidatePairStats); ok && cp.Nominated && cp.CurrentRoundTripTime > 0 {
			rtt = int(cp.CurrentRoundTripTime * 1000)
		}
	}
	return path, rtt
}
