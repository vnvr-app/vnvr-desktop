package discovery

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/mdns"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// VNVRScanner finds VNVR Hubs (docs/reference/hub-discovery.md) two ways
// at once: the signed query on UDP proto.DiscoverPort, sent to the
// interface's subnet broadcast address (works where multicast is blocked,
// and proves the Hub's key), and an mDNS query for _vnvr._tcp (works where
// broadcast is blocked). Results are merged by address in Scan.
type VNVRScanner struct {
	// Port overrides proto.DiscoverPort (tests).
	Port int
}

func (VNVRScanner) Name() string { return "vnvr" }

func (s VNVRScanner) Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error {
	port := s.Port
	if port == 0 {
		port = proto.DiscoverPort
	}
	nonce := make([]byte, proto.DiscoverNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	query, err := proto.DiscoverQuery(nonce)
	if err != nil {
		return err
	}
	var qid [2]byte
	_, _ = rand.Read(qid[:])
	mq, err := mdns.Query(binary.BigEndian.Uint16(qid[:]))
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		errs[0] = runProbe(ctx, iface, probeSpec{
			via: s.Name(),
			dests: func(ipnet *net.IPNet) []*net.UDPAddr {
				if b := broadcastAddr(ipnet); b != nil && !b.Equal(ipnet.IP) {
					return []*net.UDPAddr{{IP: b, Port: port}}
				}
				return nil
			},
			payloads: func() [][]byte { return [][]byte{query} },
			parse:    func(b []byte, src *net.UDPAddr) (model.Found, bool) { return parseHubAnswer(b, nonce, src) },
		}, out)
	}()
	go func() {
		defer wg.Done()
		// Sent from an ephemeral port, the query is "legacy unicast": Hubs
		// answer straight to us, so we need not share port 5353.
		errs[1] = runProbe(ctx, iface, probeSpec{
			via:      s.Name(),
			dests:    func(*net.IPNet) []*net.UDPAddr { return []*net.UDPAddr{mdns.Group} },
			payloads: func() [][]byte { return [][]byte{mq} },
			parse:    parseHubMDNS,
		}, out)
	}()
	wg.Wait()
	// The scan works as long as one of the two could send.
	if errs[0] != nil && errs[1] != nil {
		return errs[0]
	}
	return nil
}

// parseHubAnswer reads a signed answer to our query.
func parseHubAnswer(b, nonce []byte, src *net.UDPAddr) (model.Found, bool) {
	info, _, err := proto.ParseDiscoverAnswer(b, nonce)
	if err != nil {
		return model.Found{}, false
	}
	return model.Found{
		Host: src.IP.String(),
		Port: info.Port,
		Hub: &model.FoundHub{ID: info.ID, Name: info.Name, Verified: true, PK: info.PK,
			Headscale: info.Headscale},
	}, true
}

// parseHubMDNS reads an mDNS answer. It is not proof of anything: the ID is
// only a hint until a signed answer or a TLS handshake checks the key.
func parseHubMDNS(b []byte, src *net.UDPAddr) (model.Found, bool) {
	hubs, err := mdns.Parse(b)
	if err != nil || len(hubs) == 0 {
		return model.Found{}, false
	}
	h := hubs[0]
	host := src.IP.String()
	// Trust the A record only when it is the sender itself, so one machine
	// cannot list another address as a Hub.
	for _, ip := range h.IPs {
		if ip.Equal(src.IP) {
			host = ip.String()
		}
	}
	if !proto.ValidID(h.ID) {
		return model.Found{}, false
	}
	return model.Found{
		Host: host,
		Port: h.Port,
		Hub:  &model.FoundHub{ID: h.ID, Name: h.Name, Headscale: h.Headscale},
	}, true
}
