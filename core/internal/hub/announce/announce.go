// Package announce makes a Hub findable on the local network
// (docs/reference/hub-discovery.md): it answers the signed discovery query
// on UDP proto.DiscoverPort and advertises _vnvr._tcp over mDNS. It runs only
// while this machine is a Hub and "discoverable" is on; package hub starts
// and stops it.
//
// Nothing it sends lets anyone do anything: sessions still need a paired
// client key. It answers only private, link-local and loopback sources, never
// sends more bytes than it received, and is rate limited.
package announce

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"net"
	"strconv"
	"sync"
	"time"

	"golang.org/x/net/ipv4"

	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/mdns"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// Rate limits of answers (docs/reference/hub-discovery.md).
const (
	maxPerSecond      = 10
	maxPerIPPerSecond = 2
)

// Options configures an Announcer.
type Options struct {
	Logger *slog.Logger
	// ProbeAddr is where the discovery query is heard; "" means
	// ":<proto.DiscoverPort>". Tests use "127.0.0.1:0".
	ProbeAddr string
	// NoMDNS turns the mDNS responder off (tests).
	NoMDNS bool
	// Interfaces lists the LAN interfaces; nil means discovery.LANInterfaces.
	Interfaces func() ([]discovery.LANInterface, error)
}

// Info returns what the Hub tells about itself now (name, port, Headscale).
type Info = func() proto.DiscoverInfo

// Announcer answers discovery queries while started.
type Announcer struct {
	o   Options
	log *slog.Logger

	mu  sync.Mutex
	run *run
}

type run struct {
	key    ed25519.PrivateKey
	info   Info
	cancel context.CancelFunc
	done   chan struct{}
	probe  net.PacketConn
	mdns   *ipv4.PacketConn
	last   mdns.Service // last announced, for the goodbye
	mu     sync.Mutex
	lim    limiter
}

// New returns a stopped Announcer.
func New(o Options) *Announcer {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.ProbeAddr == "" {
		o.ProbeAddr = net.JoinHostPort("", strconv.Itoa(proto.DiscoverPort))
	}
	if o.Interfaces == nil {
		o.Interfaces = discovery.LANInterfaces
	}
	return &Announcer{o: o, log: o.Logger.With("component", "hub-announce")}
}

// Start answers as the Hub key, or, already started with that key, sends a
// fresh mDNS announcement (the name may have changed). Errors opening a
// socket are logged, not returned: the Hub works without being findable.
func (a *Announcer) Start(key ed25519.PrivateKey, info Info) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.run; r != nil {
		if r.key.Equal(key) {
			r.mu.Lock()
			r.info = info
			r.mu.Unlock()
			if r.mdns != nil { // nil: mDNS off or its socket did not open
				go a.announce(r, false)
			}
			return
		}
		a.stopLocked()
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &run{key: key, info: info, cancel: cancel, done: make(chan struct{})}
	var wg sync.WaitGroup
	if pc, err := net.ListenPacket("udp4", a.o.ProbeAddr); err != nil {
		a.log.Warn("discovery query port unavailable", "addr", a.o.ProbeAddr, "err", err)
	} else {
		r.probe = pc
		wg.Add(1)
		go func() { defer wg.Done(); a.probeLoop(ctx, r) }()
	}
	if !a.o.NoMDNS {
		if pc, err := a.openMDNS(); err != nil {
			a.log.Warn("mDNS unavailable", "err", err)
		} else {
			r.mdns = pc
			wg.Add(1)
			go func() { defer wg.Done(); a.mdnsLoop(ctx, r) }()
			go a.announce(r, false)
		}
	}
	go func() { wg.Wait(); close(r.done) }()
	a.run = r
	a.log.Info("discoverable on the local network", "probe", r.probe != nil, "mdns", r.mdns != nil)
}

// Stop stops answering and says goodbye over mDNS.
func (a *Announcer) Stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
}

func (a *Announcer) stopLocked() {
	r := a.run
	if r == nil {
		return
	}
	a.run = nil
	if r.mdns != nil {
		a.announce(r, true)
	}
	r.cancel()
	if r.probe != nil {
		r.probe.Close()
	}
	if r.mdns != nil {
		r.mdns.Close()
	}
	<-r.done
	a.log.Info("no longer discoverable")
}

// ProbeAddr is the address the query socket listens on (nil when stopped);
// for tests.
func (a *Announcer) ProbeAddr() net.Addr {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.run == nil || a.run.probe == nil {
		return nil
	}
	return a.run.probe.LocalAddr()
}

func (r *run) currentInfo() proto.DiscoverInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.info()
}

// allowedSource: only the local network may ask (and loopback, for a second
// core on the same machine and for tests).
func allowedSource(ip net.IP) bool {
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback()
}

func (a *Announcer) probeLoop(ctx context.Context, r *run) {
	buf := make([]byte, 2048)
	for {
		n, src, err := r.probe.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue // e.g. Windows WSAECONNRESET after an ICMP unreachable
		}
		ua, ok := src.(*net.UDPAddr)
		if !ok || !allowedSource(ua.IP) {
			continue
		}
		nonce, err := proto.ParseDiscoverQuery(buf[:n])
		if err != nil {
			continue
		}
		if !r.lim.allow(ua.IP.String(), time.Now()) {
			continue
		}
		ans, err := proto.DiscoverAnswer(r.key, nonce, r.currentInfo())
		if err != nil || len(ans) > n {
			continue
		}
		_, _ = r.probe.WriteTo(ans, ua)
	}
}

// limiter caps answers per second, in total and per source address.
type limiter struct {
	mu    sync.Mutex
	sec   int64
	total int
	perIP map[string]int
}

func (l *limiter) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := now.Unix(); s != l.sec {
		l.sec, l.total, l.perIP = s, 0, map[string]int{}
	}
	if l.total >= maxPerSecond || l.perIP[ip] >= maxPerIPPerSecond {
		return false
	}
	l.total++
	l.perIP[ip]++
	return true
}
