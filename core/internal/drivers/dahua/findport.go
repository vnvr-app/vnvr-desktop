package dahua

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// A recorder whose HTTP port is not the one typed looks like a device without
// CGI: only its first channel is found, over RTSP. FindPort asks the device
// for the right port, as a scan would have.

// usualPorts are HTTP ports installers often move a recorder to.
var usualPorts = []int{80, 8080, 81, 82, 88, 8000, 8081, 8088, 8888}

var askDahua = discovery.AskDahua // replaced in tests

// FindPort implements drivers.PortFinder: the HTTP port CGI answers on, other
// than t.Port, or 0. It asks the device's discovery service, then its own port
// (37777), then looks at the usual ports. Only on a private address: behind a
// public one each port may lead to another device.
func (Driver) FindPort(ctx context.Context, t drivers.Target) int {
	ip := net.ParseIP(t.Host)
	if t.RTSPPort > 0 || t.HTTPS || ip == nil || !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
		return 0
	}
	good := func(p int) bool { return p > 0 && p < 65536 && p != t.Port && hasCGI(ctx, t.Host, p) }

	actx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	f, ok := askDahua(actx, t.Host)
	cancel()
	if ok && good(f.Port) {
		return f.Port
	}
	octx, cancel := context.WithTimeout(ctx, 2*time.Second)
	p := ownPortHTTP(octx, t)
	cancel()
	if good(p) {
		return p
	}
	found := make([]bool, len(usualPorts))
	drivers.Each(len(usualPorts), len(usualPorts), func(i int) { found[i] = good(usualPorts[i]) })
	for i, ok := range found {
		if ok {
			return usualPorts[i]
		}
	}
	return 0
}

// hasCGI reports whether a Dahua device asks for a login at port. No login is
// sent.
func hasCGI(ctx context.Context, host string, port int) bool {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, strconv.Itoa(port))+"/cgi-bin/magicBox.cgi?action=getSystemInfo", nil)
	if err != nil {
		return false
	}
	c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := c.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusUnauthorized && strings.Contains(strings.Join(res.Header.Values("WWW-Authenticate"), " "), `realm="Login to `)
}

// ownPortHTTP reads the HTTP port over the device's own port, or 0.
// [CẦN KIỂM CHỨNG] the "Web" table, as Dahua's config export names it.
func ownPortHTTP(ctx context.Context, t drivers.Target) int {
	r, _, err := openOwnPort(ctx, t)
	if err != nil {
		return 0
	}
	defer r.Close()
	res, err := r.Call(ctx, "configManager.getConfig", 0, map[string]any{"name": "Web"})
	if err != nil {
		return 0
	}
	var p struct {
		Table struct{ Port int } `json:"table"`
	}
	if json.Unmarshal(res.Params, &p) != nil {
		return 0
	}
	return p.Table.Port
}
