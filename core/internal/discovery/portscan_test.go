package discovery

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestSubnetHosts(t *testing.T) {
	if got := subnetHosts(&net.IPNet{IP: net.IPv4(8, 8, 8, 8), Mask: net.CIDRMask(24, 32)}); got != nil {
		t.Fatalf("public network scanned: %d hosts", len(got))
	}
	got := subnetHosts(&net.IPNet{IP: net.IPv4(192, 168, 1, 10), Mask: net.CIDRMask(16, 32)})
	if len(got) != 253 || !got[0].Equal(net.IPv4(192, 168, 1, 1)) || !got[252].Equal(net.IPv4(192, 168, 1, 254)) {
		t.Fatalf("wide subnet not cut to its /24: %d hosts", len(got))
	}
	for _, ip := range got {
		if ip.Equal(net.IPv4(192, 168, 1, 10)) {
			t.Fatal("own address listed")
		}
	}
	if got := subnetHosts(&net.IPNet{IP: net.IPv4(10, 0, 0, 5), Mask: net.CIDRMask(30, 32)}); len(got) != 1 || !got[0].Equal(net.IPv4(10, 0, 0, 6)) {
		t.Fatalf("/30: %v", got)
	}
}

func TestPortScannerFindsListener(t *testing.T) {
	// A listener on a service port is only possible as root, so remap: point
	// the scanner at 127.0.0.1 and swap the port table for one test port.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	saved := servicePorts
	servicePorts = []struct {
		port   int
		vendor model.Vendor
		brand  string
	}{{port, model.VendorDahua, ""}}
	defer func() { servicePorts = saved }()

	lo := loopbackIface(t)
	ps := PortScanner{DialTimeout: 200 * time.Millisecond, hosts: func(*net.IPNet) []net.IP {
		return []net.IP{net.IPv4(127, 0, 0, 1), net.IPv4(127, 0, 0, 2)}
	}}
	out := make(chan model.Found, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := ps.Scan(ctx, lo, out); err != nil {
		t.Fatal(err)
	}
	close(out)
	var got []model.Found
	for f := range out {
		got = append(got, f)
	}
	if len(got) != 1 || got[0].Host != "127.0.0.1" || got[0].Vendor != model.VendorDahua || got[0].Via != "port" {
		t.Fatalf("got %+v", got)
	}
}

func loopbackIface(t *testing.T) net.Interface {
	t.Helper()
	ifs, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 {
			return i
		}
	}
	t.Skip("no loopback interface")
	return net.Interface{}
}
