package announce

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"time"

	"golang.org/x/net/ipv4"

	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/mdns"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// openMDNS listens on 224.0.0.251:5353 on every LAN interface. The socket
// shares the port (SO_REUSEADDR, and SO_REUSEPORT on BSD) with the system's
// own responder (mDNSResponder, Avahi, Windows Dnscache).
func (a *Announcer) openMDNS() (*ipv4.PacketConn, error) {
	ifs, err := a.o.Interfaces()
	if err != nil {
		return nil, err
	}
	if len(ifs) == 0 {
		return nil, errors.New("no LAN interface")
	}
	first := ifs[0].Iface
	c, err := net.ListenMulticastUDP("udp4", &first, mdns.Group)
	if err != nil {
		return nil, err
	}
	pc := ipv4.NewPacketConn(c)
	for _, li := range ifs[1:] {
		ifi := li.Iface
		_ = pc.JoinGroup(&ifi, &net.UDPAddr{IP: mdns.Group.IP})
	}
	_ = pc.SetMulticastTTL(255) // RFC 6762 §11
	// Loopback on: mDNS browsers on this same machine (other apps, the
	// system's own) see the Hub too. Our own responses come back but are
	// ignored, since only queries are answered.
	_ = pc.SetMulticastLoopback(true)
	return pc, nil
}

// service is what mDNS advertises for the address ip (the Hub's address on
// one interface).
func service(key ed25519.PrivateKey, info proto.DiscoverInfo, ip net.IP) mdns.Service {
	return mdns.Service{
		ID:        proto.ID(key.Public().(ed25519.PublicKey)),
		Name:      info.Name,
		Port:      info.Port,
		Headscale: info.Headscale,
		IPs:       []net.IP{ip},
	}
}

// localFor returns the LAN interface whose subnet contains ip.
func localFor(ifs []discovery.LANInterface, ip net.IP) (discovery.LANInterface, bool) {
	for _, li := range ifs {
		if li.Net.Contains(ip) {
			return li, true
		}
	}
	return discovery.LANInterface{}, false
}

func (a *Announcer) mdnsLoop(ctx context.Context, r *run) {
	buf := make([]byte, 9000)
	var (
		ifs     []discovery.LANInterface
		ifsTime time.Time
	)
	for {
		n, _, src, err := r.mdns.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		ua, ok := src.(*net.UDPAddr)
		if !ok || !allowedSource(ua.IP) || ua.IP.IsLoopback() {
			continue
		}
		// The interface list changes rarely (Wi-Fi joins, DHCP renews).
		if time.Since(ifsTime) > 10*time.Second {
			if l, err := a.o.Interfaces(); err == nil {
				ifs, ifsTime = l, time.Now()
			}
		}
		li, ok := localFor(ifs, ua.IP)
		if !ok {
			continue // not from one of our subnets
		}
		svc := service(r.key, r.currentInfo(), li.Net.IP)
		rep, ok, err := mdns.Answer(buf[:n], ua.Port, svc)
		if err != nil || !ok {
			continue
		}
		a.log.Debug("mDNS query answered", "from", ua.String(), "unicast", rep.Unicast)
		if !r.lim.allow(ua.IP.String(), time.Now()) {
			continue
		}
		dst := mdns.Group
		if rep.Unicast {
			dst = ua
		} else {
			ifi := li.Iface
			_ = r.mdns.SetMulticastInterface(&ifi)
		}
		if _, err := r.mdns.WriteTo(rep.Msg, nil, dst); err != nil {
			a.log.Debug("mDNS answer not sent", "to", dst.String(), "err", err)
		}
	}
}

// announce multicasts an unsolicited announcement (or goodbye) on every LAN
// interface, with that interface's address. An announcement is sent twice,
// a second apart (RFC 6762 §8.3).
func (a *Announcer) announce(r *run, goodbye bool) {
	if r.mdns == nil {
		return // mDNS is off or its socket did not open
	}
	ifs, err := a.o.Interfaces()
	if err != nil {
		a.log.Debug("mDNS announcement skipped: no interfaces", "err", err)
		return
	}
	send := func() {
		// A goodbye repeats the last announcement and never calls info,
		// so Stop does not depend on the caller's locks.
		var info proto.DiscoverInfo
		r.mu.Lock()
		last := r.last
		if !goodbye {
			info = r.info()
		}
		r.mu.Unlock()
		for _, li := range ifs {
			svc := service(r.key, info, li.Net.IP)
			if goodbye {
				svc.Name, svc.Port, svc.Headscale = last.Name, last.Port, last.Headscale
			}
			msg, err := mdns.Announcement(svc, goodbye)
			if err != nil {
				continue
			}
			ifi := li.Iface
			_ = r.mdns.SetMulticastInterface(&ifi)
			_, _ = r.mdns.WriteTo(msg, nil, mdns.Group)
		}
		if !goodbye {
			r.mu.Lock()
			r.last = service(r.key, info, nil)
			r.mu.Unlock()
		}
	}
	if goodbye {
		r.mu.Lock()
		announced := r.last.ID != ""
		r.mu.Unlock()
		if announced {
			send()
		}
		return
	}
	// A renamed Hub first says goodbye to its old instance name.
	r.mu.Lock()
	old := r.last
	r.mu.Unlock()
	if old.ID != "" {
		if info := r.currentInfo(); info.Name != old.Name {
			a.announce(r, true)
		}
	}
	send()
	time.Sleep(time.Second)
	send()
}
