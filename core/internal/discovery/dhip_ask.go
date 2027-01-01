package discovery

import (
	"context"
	"net"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// AskDahua asks one Dahua device what it is, without a login: its model and
// its HTTP port, as a scan finds them. The question goes straight to host, so
// it can also cross to another network. It is sent again every 400 ms until an
// answer comes or ctx ends; give ctx a deadline.
func AskDahua(ctx context.Context, host string) (model.Found, bool) {
	return askDahua(ctx, host, dhipPort)
}

func askDahua(ctx context.Context, host string, port int) (model.Found, bool) {
	ip := net.ParseIP(host).To4()
	if ip == nil {
		return model.Found{}, false
	}
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return model.Found{}, false
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	pkt := dhipSearch()
	buf := make([]byte, maxDatagram)
	for ctx.Err() == nil {
		if _, err := c.WriteToUDP(pkt, &net.UDPAddr{IP: ip, Port: port}); err != nil {
			return model.Found{}, false
		}
		_ = c.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
		for {
			n, src, err := c.ReadFromUDP(buf)
			if err != nil {
				break // nothing yet: ask again
			}
			if !src.IP.Equal(ip) {
				continue
			}
			if f, ok := parseDHIP(buf[:n], src); ok {
				return f, true
			}
		}
	}
	return model.Found{}, false
}
