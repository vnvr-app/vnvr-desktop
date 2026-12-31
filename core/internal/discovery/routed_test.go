package discovery

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestParsePrivateSubnets(t *testing.T) {
	ok, err := ParsePrivateSubnets([]string{"192.168.1.0/24", "192.168.10.0/24", "10.0.5.0/24", "172.16.2.0/24", "192.168.1.0/24"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ok) != 4 {
		t.Fatalf("want 4 deduplicated prefixes, got %d: %v", len(ok), ok)
	}
	bad := [][]string{
		{"192.168.1.1/24"},
		{"192.168.0.0/16"},
		{"192.168.1.0/25"},
		{"100.64.1.0/24"},
		{"8.8.8.0/24"},
		{"127.0.0.0/24"},
		{"::ffff:192.168.1.0/120"},
		{"fd00::/24"},
		{
			"10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24", "10.0.4.0/24",
			"10.0.5.0/24", "10.0.6.0/24", "10.0.7.0/24", "10.0.8.0/24",
			"10.0.9.0/24",
		},
	}
	for _, tc := range bad {
		if _, err := ParsePrivateSubnets(tc); err == nil {
			t.Errorf("expected error for %v, got nil", tc)
		}
	}
}

func TestScanPrefixesCoalescingPartialAndBounds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pf := netip.MustParsePrefix("192.168.250.0/24")
	out := make(chan model.Found, 4)
	if err := (PortScanner{}).ScanPrefixes(ctx, []netip.Prefix{pf}, out); err == nil {
		t.Fatal("expected cancellation error")
	}

	var active, peak, totalDials atomic.Int32
	var seenTargets sync.Map
	var dupes atomic.Int32
	ps := PortScanner{
		Workers: 64,
		dial: func(ctx context.Context, _, addr string) (net.Conn, error) {
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			defer active.Add(-1)
			totalDials.Add(1)
			if _, loaded := seenTargets.LoadOrStore(addr, true); loaded {
				dupes.Add(1)
			}
			// Simulate one camera answering immediately while others return quickly.
			if addr == "192.168.250.10:37777" {
				return nil, nil
			}
			return nil, errors.New("refused")
		},
	}

	results := make([]chan model.Found, 3)
	var wg sync.WaitGroup
	for i := range results {
		results[i] = make(chan model.Found, 16)
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cctx, ccancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer ccancel()
			_ = ps.ScanPrefixes(cctx, []netip.Prefix{pf}, results[i])
			close(results[i])
		}(i)
	}
	wg.Wait()

	if peak.Load() > routedMaxWorkers {
		t.Fatalf("peak concurrency %d exceeded limit %d", peak.Load(), routedMaxWorkers)
	}
	if totalDials.Load() == 0 {
		t.Fatal("expected fake dialer to be invoked")
	}
	// Each caller must have received the discovered camera.
	for i, ch := range results {
		found := 0
		for f := range ch {
			if f.Host == "192.168.250.10" && f.Vendor == model.VendorDahua {
				found++
			}
		}
		if found == 0 {
			t.Errorf("waiter %d did not receive discovered host", i)
		}
	}
	routedMu.Lock()
	_, leaked := routedActive[pf.String()+","]
	routedMu.Unlock()
	if leaked {
		t.Fatal("inflight map leaked after completion")
	}
}
