package discovery

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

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
