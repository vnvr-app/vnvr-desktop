package discovery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// DefaultTimeout and MaxTimeout match discovery.scan in docs/reference/local-rpc.md.
const (
	DefaultTimeout = 3 * time.Second
	MaxTimeout     = 10 * time.Second
)

// Options tune Scan. The zero value scans every suitable interface with
// every protocol for DefaultTimeout.
type Options struct {
	// Timeout is how long to listen for answers; 0 means DefaultTimeout and
	// values above MaxTimeout are capped. A ctx deadline that comes first wins.
	Timeout time.Duration
	// Interfaces, when not empty, limits the scan to these interface names.
	// Named interfaces skip the virtual-adapter filter but must still be up
	// and have an IPv4 address.
	Interfaces []string
	// Scanners overrides the protocols; nil means DefaultScanners().
	Scanners []Scanner
	// Subnets are optional canonical IPv4 RFC1918 /24 prefixes probed via
	// unicast TCP vendor ports in addition to local NIC discovery (for NAT VMs
	// and L3 Mesh nodes).
	Subnets []netip.Prefix
}

// ListInterfaces and InterfaceAddrs list the interfaces to scan. Phones
// replace them: on Android 11+ the net package cannot list interfaces
// (golang/go#40569), and core/mobile uses github.com/wlynxg/anet instead.
var (
	ListInterfaces = net.Interfaces
	InterfaceAddrs = func(i net.Interface) ([]net.Addr, error) { return i.Addrs() }
)

// DefaultScanners returns ONVIF WS-Discovery, Hikvision SADP, Dahua DHIP,
// the vendor port check (for recorders that do not answer multicast) and
// VNVR Hub discovery.
func DefaultScanners() []Scanner {
	return []Scanner{ONVIFScanner{}, SADPScanner{}, DHIPScanner{}, PortScanner{}, VNVRScanner{}}
}

// Scan runs every scanner on every suitable interface in parallel until the
// timeout, then returns the devices found with duplicates merged, sorted by
// address. It sends to link-local multicast groups and each interface's own
// subnet broadcast address (multicast TTL 1), and PortScanner tries a TCP
// connect to vendor ports on the interface's own private /24; nothing leaves
// the local network.
//
// An error is returned only when nothing could be scanned at all (no usable
// interface, or every scanner failed on every interface); failures on some
// interfaces are ignored when others work.
func Scan(ctx context.Context, opts Options) ([]model.Found, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	if timeout > MaxTimeout {
		timeout = MaxTimeout
	}
	scanners := opts.Scanners
	if scanners == nil {
		scanners = DefaultScanners()
	}

	all, err := ListInterfaces()
	if err != nil {
		return nil, fmt.Errorf("discovery: list interfaces: %w", err)
	}
	cands := make([]ifaceInfo, 0, len(all))
	for _, ifi := range all {
		addrs, _ := InterfaceAddrs(ifi)
		cands = append(cands, ifaceInfo{Iface: ifi, Addrs: addrs})
	}
	ifaces := selectInterfaces(cands, opts.Interfaces)
	if len(ifaces) == 0 && len(opts.Subnets) == 0 {
		return nil, errors.New("discovery: no usable network interface")
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out := make(chan model.Found, 64)
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
		runs int
	)
	nets := map[string]*net.IPNet{}
	for _, ii := range ifaces {
		nets[ii.Iface.Name] = ii.Net
		for _, sc := range scanners {
			runs++
			wg.Add(1)
			go func(sc Scanner, ifi net.Interface) {
				defer wg.Done()
				if err := sc.Scan(ctx, ifi, out); err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			}(sc, ii.Iface)
		}
	}
	if len(opts.Subnets) > 0 {
		runs++
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := (PortScanner{}).ScanPrefixes(ctx, opts.Subnets, out); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}
	go func() {
		wg.Wait()
		close(out)
	}()

	var found []model.Found
	for f := range out {
		found = append(found, f)
	}
	merged := mergeFound(found, nets)
	if len(merged) == 0 && len(errs) == runs && runs > 0 {
		return nil, fmt.Errorf("discovery: %w", errors.Join(errs...))
	}
	return merged, nil
}

// LANInterface is a network interface a scan uses, with its IPv4 network.
type LANInterface struct {
	Iface net.Interface
	Net   *net.IPNet
}

// LANInterfaces lists the interfaces Scan would use: up, multicast or
// broadcast capable, with an IPv4 address, and not a VPN, VM or container
// adapter. The Hub announcer (package hub/announce) advertises on the same
// interfaces a scan listens on.
func LANInterfaces() ([]LANInterface, error) {
	all, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	cands := make([]ifaceInfo, 0, len(all))
	for _, ifi := range all {
		addrs, _ := ifi.Addrs()
		cands = append(cands, ifaceInfo{Iface: ifi, Addrs: addrs})
	}
	var out []LANInterface
	for _, ii := range selectInterfaces(cands, nil) {
		out = append(out, LANInterface{Iface: ii.Iface, Net: ii.Net})
	}
	return out, nil
}

// ifaceInfo is an interface with its addresses, so selection can be tested
// without real interfaces.
type ifaceInfo struct {
	Iface net.Interface
	Addrs []net.Addr
	Net   *net.IPNet // set by selectInterfaces
}

// virtualPrefixes are interface names (lower case) of VPN tunnels, VM and
// container bridges and Apple peer-to-peer links, where no camera lives and
// whose multicast would only leak probes into other networks.
var virtualPrefixes = []string{
	// macOS / BSD
	"utun", "awdl", "llw", "gif", "stf", "anpi", "ap", "bridge", "vmenet", "vmnet", "vboxnet", "feth",
	// Linux
	"docker", "br-", "veth", "virbr", "tun", "tap", "wg", "zt", "tailscale", "lxc", "lxd", "cni", "flannel",
	// Windows friendly names
	"vethernet", "virtualbox", "vmware", "hyper-v", "loopback", "teredo", "isatap", "bluetooth", "npcap",
}

// virtualWords match anywhere in a Windows friendly name or description.
var virtualWords = []string{"virtual", "vpn", "tap-windows", "wireguard", "tailscale", "zerotier", "pseudo"}

func isVirtual(name string) bool {
	l := strings.ToLower(name)
	for _, p := range virtualPrefixes {
		if strings.HasPrefix(l, p) {
			// "ap1" is Apple's AP interface, but do not catch e.g. "apple…".
			if p == "ap" && (len(l) == 2 || l[2] < '0' || l[2] > '9') {
				continue
			}
			return true
		}
	}
	for _, w := range virtualWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

// selectInterfaces keeps interfaces that are up, not loopback, multicast or
// broadcast capable, have an IPv4 address and (unless named) are not virtual.
func selectInterfaces(cands []ifaceInfo, names []string) []ifaceInfo {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var out []ifaceInfo
	for _, c := range cands {
		f := c.Iface.Flags
		if f&net.FlagUp == 0 || f&net.FlagLoopback != 0 {
			continue
		}
		if f&(net.FlagMulticast|net.FlagBroadcast) == 0 {
			continue
		}
		if f&net.FlagPointToPoint != 0 && !want[c.Iface.Name] {
			continue
		}
		if len(want) > 0 {
			if !want[c.Iface.Name] {
				continue
			}
		} else if isVirtual(c.Iface.Name) {
			continue
		}
		ipn, err := pickIPv4(c.Addrs)
		if err != nil {
			continue
		}
		c.Net = ipn
		out = append(out, c)
	}
	return out
}

// mergeFound merges records of the same device (same IP or same MAC, also
// across protocols and interfaces) into one, field by field, starting from
// the richest record. nets maps interface names to their IPv4 network; when
// a device was heard on several interfaces, the one whose subnet contains
// the device wins.
func mergeFound(in []model.Found, nets map[string]*net.IPNet) []model.Found {
	n := len(in)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	union := func(a, b int) { parent[find(a)] = find(b) }

	byHost := map[string]int{}
	byMAC := map[string]int{}
	for i, f := range in {
		if f.Host != "" {
			if j, ok := byHost[f.Host]; ok {
				union(i, j)
			} else {
				byHost[f.Host] = i
			}
		}
		if f.MAC != "" {
			if j, ok := byMAC[f.MAC]; ok {
				union(i, j)
			} else {
				byMAC[f.MAC] = i
			}
		}
	}

	groups := map[int][]int{}
	var roots []int
	for i := range in {
		r := find(i)
		if _, ok := groups[r]; !ok {
			roots = append(roots, r)
		}
		groups[r] = append(groups[r], i)
	}

	out := make([]model.Found, 0, len(roots))
	for _, r := range roots {
		idx := groups[r]
		sort.SliceStable(idx, func(a, b int) bool {
			return richness(in[idx[a]]) > richness(in[idx[b]])
		})
		m := in[idx[0]]
		for _, i := range idx[1:] {
			o := in[i]
			if (m.Vendor == "" || m.Vendor == model.VendorONVIF) && o.Vendor != "" && o.Vendor != model.VendorONVIF {
				m.Vendor = o.Vendor
			}
			if m.Vendor == "" {
				m.Vendor = o.Vendor
			}
			if m.Port == 0 {
				m.Port = o.Port
			}
			if m.Brand == "" {
				m.Brand = o.Brand
			}
			if m.MAC == "" {
				m.MAC = o.MAC
			}
			if m.Model == "" {
				m.Model = o.Model
			}
			if m.Serial == "" {
				m.Serial = o.Serial
			}
			// A signed Hub answer beats an mDNS hint for the same address.
			if o.Hub != nil && (m.Hub == nil || (!m.Hub.Verified && o.Hub.Verified)) {
				h := *o.Hub
				m.Hub = &h
				if o.Port != 0 {
					m.Port = o.Port
				}
			}
			if m.Activated == nil && o.Activated != nil {
				v := *o.Activated
				m.Activated = &v
			}
		}
		// Pick the interface on the device's subnet when there is one.
		if ip := net.ParseIP(m.Host); ip != nil {
			if cur, ok := nets[m.Interface]; !ok || !cur.Contains(ip) {
				for _, i := range idx {
					if nn, ok := nets[in[i].Interface]; ok && nn.Contains(ip) {
						m.Interface = in[i].Interface
						break
					}
				}
			}
		}
		out = append(out, m)
	}

	sort.Slice(out, func(a, b int) bool {
		ia, ib := net.ParseIP(out[a].Host).To4(), net.ParseIP(out[b].Host).To4()
		if ia != nil && ib != nil {
			if c := bytes.Compare(ia, ib); c != 0 {
				return c < 0
			}
		} else if out[a].Host != out[b].Host {
			return out[a].Host < out[b].Host
		}
		return out[a].MAC < out[b].MAC
	})
	return out
}

// richness scores how much a record tells. Vendor protocols (SADP, DHIP)
// outrank ONVIF at equal detail because they also identify the driver.
func richness(f model.Found) int {
	s := 0
	for _, v := range []string{f.MAC, f.Model, f.Serial} {
		if v != "" {
			s += 2
		}
	}
	if f.Port != 0 {
		s++
	}
	if f.Activated != nil {
		s++
	}
	if f.Vendor != "" && f.Vendor != model.VendorONVIF {
		s++
	}
	if f.Hub != nil {
		s++
		if f.Hub.Verified {
			s += 2
		}
	}
	return s
}

// Network is an interface Scan uses and its IPv4 network.
type Network struct {
	Interface string `json:"interface"`
	// Address is the interface's own IPv4 address; Prefix its network
	// ("192.168.1.0/24").
	Address string `json:"address"`
	Prefix  string `json:"prefix"`
}

// Networks lists the interfaces Scan would scan (the phone's Wi-Fi), for
// showing which network a scan covers.
func Networks() ([]Network, error) {
	all, err := ListInterfaces()
	if err != nil {
		return nil, fmt.Errorf("discovery: list interfaces: %w", err)
	}
	cands := make([]ifaceInfo, 0, len(all))
	for _, ifi := range all {
		addrs, _ := InterfaceAddrs(ifi)
		cands = append(cands, ifaceInfo{Iface: ifi, Addrs: addrs})
	}
	out := []Network{}
	for _, ii := range selectInterfaces(cands, nil) {
		p := &net.IPNet{IP: ii.Net.IP.Mask(ii.Net.Mask), Mask: ii.Net.Mask}
		out = append(out, Network{Interface: ii.Iface.Name, Address: ii.Net.IP.String(), Prefix: p.String()})
	}
	return out, nil
}
