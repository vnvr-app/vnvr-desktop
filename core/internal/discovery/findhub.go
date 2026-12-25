package discovery

import (
	"context"
	"net"
	"strconv"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// FindHub looks for the Hub hubID on the local network until ctx ends and
// sends the "ip:port" of its direct signaling port as answers come in
// (docs/reference/hub-discovery.md). The channel is closed at the end. An mDNS answer
// is not proof of identity; the caller pins the Hub key when it connects.
func FindHub(ctx context.Context, hubID string) <-chan string {
	out := make(chan string, 16)
	go func() {
		defer close(out)
		ifs, err := LANInterfaces()
		if err != nil {
			return
		}
		found := make(chan model.Found, 32)
		var wg sync.WaitGroup
		for _, li := range ifs {
			wg.Add(1)
			go func() { defer wg.Done(); _ = VNVRScanner{}.Scan(ctx, li.Iface, found) }()
		}
		go func() { wg.Wait(); close(found) }()
		for f := range found { // always drained, so the scanners can end
			if f.Hub == nil || f.Hub.ID != hubID || f.Port == 0 {
				continue
			}
			select {
			case out <- net.JoinHostPort(f.Host, strconv.Itoa(f.Port)):
			default:
			}
		}
	}()
	return out
}
