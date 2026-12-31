package discovery

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Host is model.Host: anything seen on the local network by the Tools scan.
type Host = model.Host

// Host kinds.
const (
	KindCamera   = model.KindCamera
	KindRecorder = model.KindRecorder
	KindRouter   = model.KindRouter
	KindComputer = model.KindComputer
	KindPrinter  = model.KindPrinter
	KindPhone    = model.KindPhone
	KindOther    = model.KindOther
)

// CommonPorts are tried on every address of the local /24 to find devices
// that do not answer multicast. A refused connection also counts: the host
// is there.
var CommonPorts = []int{80, 443, 554, 8080, 22, 53, 445, 3389, 9100, 62078}

// HostOptions tune ScanHosts.
type HostOptions struct {
	Timeout    time.Duration // listen time for the protocol scan; 0 means DefaultTimeout
	Interfaces []string
	Subnets    []netip.Prefix // optional routed RFC1918 /24 prefixes

	// Tests.
	scan   func(ctx context.Context, opts Options) ([]model.Found, error)
	hosts  func(ipnet *net.IPNet) []net.IP
	arp    func() (map[string]string, error)
	lookup func(ctx context.Context, ip string) string
	ifaces []ifaceInfo
}

// ScanHosts finds every device on the local networks: the vendor
// protocols and SSDP (as Scan), a TCP connect to CommonPorts on each
// interface's private /24, then the neighbour table, which the connects have
// just filled. Nothing leaves the local subnets and no credentials are sent.
func ScanHosts(ctx context.Context, opts HostOptions) ([]Host, error) {
	ifaces := opts.ifaces
	if ifaces == nil {
		all, err := ListInterfaces()
		if err != nil {
			return nil, err
		}
		cands := make([]ifaceInfo, 0, len(all))
		for _, ifi := range all {
			addrs, _ := InterfaceAddrs(ifi)
			cands = append(cands, ifaceInfo{Iface: ifi, Addrs: addrs})
		}
		ifaces = selectInterfaces(cands, opts.Interfaces)
	}
	if len(ifaces) == 0 && len(opts.Subnets) == 0 {
		return nil, errors.New("discovery: no usable network interface")
	}
	var names []string
	for _, ii := range ifaces {
		names = append(names, ii.Iface.Name)
	}

	var (
		wg      sync.WaitGroup
		found   []model.Found
		scanErr error
		open    = map[string][]int{}
		alive   = map[string]string{} // ip → interface
		mu      sync.Mutex
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		scan := opts.scan
		if scan == nil {
			scan = Scan
		}
		found, scanErr = scan(ctx, Options{Timeout: opts.Timeout, Interfaces: names, Subnets: opts.Subnets, Scanners: append(DefaultScanners(), SSDPScanner{})})
	}()
	for _, ii := range ifaces {
		wg.Add(1)
		go func(ii ifaceInfo) {
			defer wg.Done()
			hosts := opts.hosts
			if hosts == nil {
				hosts = subnetHosts
			}
			sweep(ctx, hosts(ii.Net), func(ip string, port int, isOpen bool) {
				mu.Lock()
				defer mu.Unlock()
				alive[ip] = ii.Iface.Name
				if isOpen && !slices.Contains(open[ip], port) {
					open[ip] = append(open[ip], port)
				}
			})
		}(ii)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	readARP := opts.arp
	if readARP == nil {
		readARP = arpTable
	}
	neigh, _ := readARP() // best effort: some systems hide it

	byIP := map[string]*Host{}
	get := func(ip string) *Host {
		h, ok := byIP[ip]
		if !ok {
			h = &Host{IP: ip}
			byIP[ip] = h
		}
		return h
	}
	inScope := func(ip string) (string, bool) {
		a := net.ParseIP(ip)
		for _, ii := range ifaces {
			if ii.Net.Contains(a) {
				return ii.Iface.Name, true
			}
		}
		if na, err := netip.ParseAddr(ip); err == nil {
			for _, pf := range opts.Subnets {
				if pf.Contains(na) {
					return "routed", true
				}
			}
		}
		return "", false
	}
	for _, ii := range ifaces {
		h := get(ii.Net.IP.String())
		h.Self, h.Interface, h.Kind = true, ii.Iface.Name, KindComputer
		h.Via = append(h.Via, "self")
		if mac := normMAC(ii.Iface.HardwareAddr.String()); mac != "" {
			h.MAC = mac
		}
	}
	for _, f := range found {
		if _, ok := inScope(f.Host); !ok && f.Via != "sadp" && f.Via != "dhip" {
			continue // a factory-default camera on another subnet still counts
		}
		h := get(f.Host)
		h.Via = appendUnique(h.Via, strings.Split(f.Via, ",")...)
		if f.Via != "ssdp" {
			h.Vendor = f.Vendor
			h.Port = f.Port
		}
		h.MAC = first(h.MAC, f.MAC)
		h.Model, h.Serial, h.Brand = first(h.Model, f.Model), first(h.Serial, f.Serial), first(h.Brand, f.Brand)
		h.Server = first(h.Server, f.Server)
		h.Interface = first(h.Interface, f.Interface)
		if f.Activated != nil {
			h.Activated = f.Activated
		}
	}
	for ip, ifn := range alive {
		h := get(ip)
		h.Via = appendUnique(h.Via, "tcp")
		h.Interface = first(h.Interface, ifn)
		h.Ports = open[ip]
		sort.Ints(h.Ports)
	}
	for ip, mac := range neigh {
		ifn, ok := inScope(ip)
		if !ok {
			continue
		}
		h := get(ip)
		h.Via = appendUnique(h.Via, "arp")
		h.Interface = first(h.Interface, ifn)
		if h.MAC == "" {
			h.MAC = mac
		}
	}

	lookup := opts.lookup
	if lookup == nil {
		lookup = reverseName
	}
	names2 := lookupAll(ctx, byIP, lookup)

	out := make([]Host, 0, len(byIP))
	for ip, h := range byIP {
		h.Hostname = names2[ip]
		h.Maker = ouiMaker(h.MAC)
		if h.Kind == "" {
			h.Kind = classify(*h)
		}
		if h.Via == nil {
			h.Via = []string{}
		}
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return ipLess(out[i].IP, out[j].IP) })
	if len(out) == len(ifaces) && scanErr != nil {
		return out, scanErr
	}
	return out, nil
}

// sweep tries a TCP connect to CommonPorts on each address. report gets
// every address that answered, open (connected) or not (refused).
func sweep(ctx context.Context, ips []net.IP, report func(ip string, port int, open bool)) {
	if len(ips) == 0 {
		return
	}
	type job struct {
		ip   string
		port int
	}
	jobs := make(chan job)
	var wg sync.WaitGroup
	d := net.Dialer{Timeout: 350 * time.Millisecond}
	for range 256 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(j.ip, strconv.Itoa(j.port)))
				switch {
				case err == nil:
					_ = c.Close()
					report(j.ip, j.port, true)
				case errors.Is(err, syscall.ECONNREFUSED):
					report(j.ip, j.port, false)
				}
			}
		}()
	}
feed:
	for _, ip := range ips {
		for _, p := range CommonPorts {
			select {
			case jobs <- job{ip.String(), p}:
			case <-ctx.Done():
				break feed
			}
		}
	}
	close(jobs)
	wg.Wait()
}

// classify guesses what a host is from how it was found and its ports.
func classify(h Host) string {
	camera := false
	for _, v := range h.Via {
		switch v {
		case "onvif", "sadp", "dhip":
			camera = true
		case "port":
			camera = camera || h.Vendor != "" || h.Brand != ""
		}
	}
	has := func(p int) bool { return slices.Contains(h.Ports, p) }
	srv := strings.ToLower(h.Server)
	switch {
	case camera && isRecorderModel(h.Model):
		return KindRecorder
	case camera:
		return KindCamera
	case has(62078):
		return KindPhone
	case has(53), strings.Contains(srv, "miniupnpd"), strings.Contains(srv, "igd"):
		return KindRouter
	case has(9100):
		return KindPrinter
	case has(3389), has(445):
		return KindComputer
	case has(554):
		return KindCamera
	}
	return KindOther
}

// isRecorderModel recognises recorder model numbers: NVR/DVR/XVR in the
// name, or Hikvision recorders (DS-7…, DS-8…, DS-9…, iDS-7…).
func isRecorderModel(m string) bool {
	u := strings.ToUpper(m)
	for _, w := range []string{"NVR", "DVR", "XVR", "HCVR", "NVS"} {
		if strings.Contains(u, w) {
			return true
		}
	}
	for _, p := range []string{"DS-7", "DS-8", "DS-9", "IDS-7", "IDS-9"} {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

// reverseName asks the system resolver for the host's name (the router's
// DNS usually knows DHCP clients).
func reverseName(ctx context.Context, ip string) string {
	names, err := net.DefaultResolver.LookupAddr(ctx, ip)
	if err != nil || len(names) == 0 {
		return ""
	}
	return strings.TrimSuffix(names[0], ".")
}

func lookupAll(ctx context.Context, hosts map[string]*Host, lookup func(context.Context, string) string) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	out := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 32)
	for ip := range hosts {
		wg.Add(1)
		go func(ip string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			if n := lookup(ctx, ip); n != "" && n != ip {
				mu.Lock()
				out[ip] = n
				mu.Unlock()
			}
		}(ip)
	}
	wg.Wait()
	return out
}

func appendUnique(l []string, vs ...string) []string {
	for _, v := range vs {
		if v != "" && !slices.Contains(l, v) {
			l = append(l, v)
		}
	}
	return l
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func ipLess(a, b string) bool {
	x, y := net.ParseIP(a).To4(), net.ParseIP(b).To4()
	if x == nil || y == nil {
		return a < b
	}
	return string(x) < string(y)
}

// MACOf returns the MAC address this computer's neighbour table has for ip, or
// "". It reads the table only: nothing is sent.
func MACOf(ip string) string {
	table, err := arpTable()
	if err != nil {
		return ""
	}
	return table[ip]
}
