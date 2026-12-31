package discovery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// [VERIFIED-GOLDEN: vnvr-vm-discovery | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
const (
	// MaxScanSubnets caps routed RFC1918 /24 prefixes configured via --scan-subnets.
	MaxScanSubnets = 8
	// routedMaxWorkers bounds process-wide concurrent TCP probes for routed subnets.
	routedMaxWorkers = 32
)

var routedProbeSem = make(chan struct{}, routedMaxWorkers)

type routedWaiter struct {
	ch chan model.Found
}

type routedInflight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	mu      sync.Mutex
	found   []model.Found
	waiters map[*routedWaiter]struct{}
	err     error
}

var (
	routedMu     sync.Mutex
	routedActive = map[string]*routedInflight{}
)

func (f *routedInflight) publish(item model.Found) {
	f.mu.Lock()
	f.found = append(f.found, item)
	for w := range f.waiters {
		select {
		case w.ch <- item:
		default:
		}
	}
	f.mu.Unlock()
}

// ParsePrivateSubnets validates canonical IPv4 RFC1918 /24 prefixes (no host
// bits, no mapped IPv6, no CGNAT, no duplicates, capped at MaxScanSubnets).
func ParsePrivateSubnets(raw []string) ([]netip.Prefix, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	seen := make(map[netip.Prefix]bool, len(raw))
	out := make([]netip.Prefix, 0, len(raw))
	for _, s := range raw {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, fmt.Errorf("discovery: invalid subnet %q: %w", s, err)
		}
		if !p.Addr().Is4() || p.Addr().Is4In6() || !p.Addr().IsPrivate() {
			return nil, fmt.Errorf("discovery: subnet %q must be an IPv4 RFC1918 prefix", s)
		}
		if p.Bits() != 24 {
			return nil, fmt.Errorf("discovery: subnet %q must be a /24 prefix", s)
		}
		if p != p.Masked() {
			return nil, fmt.Errorf("discovery: subnet %q must not set host bits", s)
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) > MaxScanSubnets {
			return nil, fmt.Errorf("discovery: at most %d subnets may be scanned", MaxScanSubnets)
		}
	}
	return out, nil
}

// ScanPrefixes probes vendor service ports on canonical RFC1918 /24 prefixes
// using a process-wide 32-worker bound, interleaving across prefixes and
// streaming partial results immediately to all coalesced callers.
func (p PortScanner) ScanPrefixes(ctx context.Context, prefixes []netip.Prefix, out chan<- model.Found) error {
	if len(prefixes) == 0 {
		return nil
	}
	strs := make([]string, len(prefixes))
	for i, pf := range prefixes {
		strs[i] = pf.String()
	}
	validated, err := ParsePrivateSubnets(strs)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	key := ""
	for _, pf := range validated {
		key += pf.String() + ","
	}

	w := &routedWaiter{ch: make(chan model.Found, 256)}
	routedMu.Lock()
	flight := routedActive[key]
	if flight == nil {
		flightCtx, flightCancel := context.WithTimeout(context.Background(), MaxTimeout)
		flight = &routedInflight{
			done:    make(chan struct{}),
			cancel:  flightCancel,
			waiters: map[*routedWaiter]struct{}{w: {}},
		}
		routedActive[key] = flight
		go func() {
			defer flightCancel()
			rerr := p.runPrefixes(flightCtx, validated, flight.publish)
			flight.err = rerr
			routedMu.Lock()
			delete(routedActive, key)
			routedMu.Unlock()
			close(flight.done)
		}()
	} else {
		flight.mu.Lock()
		for _, prev := range flight.found {
			select {
			case w.ch <- prev:
			default:
			}
		}
		flight.waiters[w] = struct{}{}
		flight.mu.Unlock()
	}
	routedMu.Unlock()

	defer func() {
		flight.mu.Lock()
		delete(flight.waiters, w)
		empty := len(flight.waiters) == 0
		flight.mu.Unlock()
		if empty {
			flight.cancel()
		}
	}()

	for {
		select {
		case f := <-w.ch:
			select {
			case out <- f:
			case <-ctx.Done():
				return ctx.Err()
			}
		case <-flight.done:
			for {
				select {
				case f := <-w.ch:
					select {
					case out <- f:
					case <-ctx.Done():
						return ctx.Err()
					}
				default:
					return flight.err
				}
			}
		case <-ctx.Done():
			// Drain any already-buffered partial results before returning.
			for {
				select {
				case f := <-w.ch:
					select {
					case out <- f:
					default:
					}
				default:
					return ctx.Err()
				}
			}
		}
	}
}

func (p PortScanner) runPrefixes(ctx context.Context, prefixes []netip.Prefix, emit func(model.Found)) error {
	timeout := p.DialTimeout
	if timeout <= 0 {
		timeout = 400 * time.Millisecond
	}
	workers := p.Workers
	if workers <= 0 || workers > routedMaxWorkers {
		workers = routedMaxWorkers
	}
	dialFn := p.dial
	if dialFn == nil {
		d := net.Dialer{Timeout: timeout}
		dialFn = d.DialContext
	}
	type job struct {
		ip   netip.Addr
		port int
		v    model.Vendor
		b    string
	}
	jobs := make(chan job, workers)
	var (
		wg  sync.WaitGroup
		got bool
		mu  sync.Mutex
	)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				select {
				case routedProbeSem <- struct{}{}:
				case <-ctx.Done():
					return
				}
				c, err := dialFn(ctx, "tcp4", net.JoinHostPort(j.ip.String(), strconv.Itoa(j.port)))
				<-routedProbeSem
				if err != nil {
					continue
				}
				if c != nil {
					_ = c.Close()
				}
				port := 80
				if j.port == 2020 {
					port = 2020
				}
				mu.Lock()
				got = true
				mu.Unlock()
				emit(model.Found{Via: "port", Vendor: j.v, Brand: j.b, Host: j.ip.String(), Port: port, Interface: "routed"})
			}
		}()
	}
	// Interleave host octets across all prefixes so slow subnets do not starve others.
feed:
	for i := 1; i < 255; i++ {
		for _, pf := range prefixes {
			base := pf.Addr().As4()
			ip := netip.AddrFrom4([4]byte{base[0], base[1], base[2], byte(i)})
			for _, sp := range servicePorts {
				select {
				case jobs <- job{ip, sp.port, sp.vendor, sp.brand}:
				case <-ctx.Done():
					break feed
				}
			}
		}
	}
	close(jobs)
	wg.Wait()
	mu.Lock()
	anyFound := got
	mu.Unlock()
	if err := ctx.Err(); err != nil && !anyFound && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}
// [/VERIFIED-GOLDEN]

// PortScanner finds recorders and cameras that do not answer multicast
// discovery (many NVRs ship with it off) by trying a TCP connection to each
// vendor's service port on every address of the interface's own /24. It sends
// no data and no credentials: a connect, then close. It never leaves the local
// subnet, and only runs on private (RFC 1918) networks.
type PortScanner struct {
	// DialTimeout per address; 0 means 400 ms.
	DialTimeout time.Duration
	// Workers is the number of parallel connects; 0 means 128.
	Workers int
	// hosts overrides the address list (tests).
	hosts func(ipnet *net.IPNet) []net.IP
	// dial overrides TCP dialing for ScanPrefixes (tests).
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// servicePorts maps a vendor's own service port to the vendor. The device's
// web (CGI/ISAPI) port is assumed to be 80, which the user can change when
// adding it.
var servicePorts = []struct {
	port   int
	vendor model.Vendor
	brand  string // hint for the UI brand picker; see model.Found.Brand
}{
	{37777, model.VendorDahua, ""},    // Dahua, KBVision, Imou with LAN access
	{8000, model.VendorHikvision, ""}, // Hikvision, HiLook, EZVIZ SDK port
	{34567, "", "xmeye"},              // Xiongmai DVRIP (XMeye/iCSee and rebrands)
	{2020, model.VendorONVIF, "tapo"}, // TP-Link Tapo ONVIF
	// Not 6668 (Tuya): every Tuya plug and bulb answers it, and most Tuya
	// cameras have no local stream anyway.
}

// Name implements Scanner.
func (PortScanner) Name() string { return "port" }

// Scan implements Scanner.
func (p PortScanner) Scan(ctx context.Context, iface net.Interface, out chan<- model.Found) error {
	ipnet, err := ifaceIPv4(iface)
	if err != nil && p.hosts == nil {
		return err
	}
	hosts := p.hosts
	if hosts == nil {
		hosts = subnetHosts
	}
	list := hosts(ipnet)
	if len(list) == 0 {
		return nil
	}
	timeout := p.DialTimeout
	if timeout <= 0 {
		timeout = 400 * time.Millisecond
	}
	workers := p.Workers
	if workers <= 0 {
		workers = 128
	}
	type job struct {
		ip   net.IP
		port int
		v    model.Vendor
		b    string
	}
	jobs := make(chan job)
	var wg sync.WaitGroup
	d := net.Dialer{Timeout: timeout}
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(j.ip.String(), strconv.Itoa(j.port)))
				if err != nil {
					continue
				}
				_ = c.Close()
				port := 80
				if j.port == 2020 {
					port = 2020 // the ONVIF service itself
				}
				f := model.Found{Via: "port", Vendor: j.v, Brand: j.b, Host: j.ip.String(), Port: port, Interface: iface.Name}
				select {
				case out <- f:
				case <-ctx.Done():
				}
			}
		}()
	}
feed:
	for _, ip := range list {
		for _, sp := range servicePorts {
			select {
			case jobs <- job{ip, sp.port, sp.vendor, sp.brand}:
			case <-ctx.Done():
				break feed
			}
		}
	}
	close(jobs)
	wg.Wait()
	return nil
}

// subnetHosts lists the other addresses of the /24 that holds ipnet's address,
// or nothing when the network is not private. A wider subnet is cut to that
// /24, so a scan never sends more than 254 x len(servicePorts) connects.
func subnetHosts(ipnet *net.IPNet) []net.IP {
	own := ipnet.IP.To4()
	if own == nil || !own.IsPrivate() {
		return nil
	}
	ones, _ := ipnet.Mask.Size()
	if ones > 24 {
		// A smaller subnet: only its own hosts.
		var out []net.IP
		base := own.Mask(ipnet.Mask)
		size := 1 << (32 - ones)
		for i := 1; i < size-1; i++ {
			ip := net.IPv4(base[0], base[1], base[2], base[3]+byte(i)).To4()
			if !ip.Equal(own) {
				out = append(out, ip)
			}
		}
		return out
	}
	out := make([]net.IP, 0, 253)
	for i := 1; i < 255; i++ {
		ip := net.IPv4(own[0], own[1], own[2], byte(i)).To4()
		if !ip.Equal(own) {
			out = append(out, ip)
		}
	}
	return out
}
