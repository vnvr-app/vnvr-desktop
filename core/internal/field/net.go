package field

// Ping, port and route tests of an address. Nothing is sent to the device
// beyond opening and closing connections (and echo requests for the route).

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/security"
)

const (
	// PingCount is how many tries one ping makes.
	PingCount   = 4
	pingTimeout = 1500 * time.Millisecond
)

// Ports tried to see whether something answers at an address.
var pingPorts = []int{80, 554, 8000, 37777, 443}

// Ports of a port test when the app names none.
var commonPorts = []int{80, 443, 554, 8000, 37777, 34567, 2020, 8899}

var (
	// ErrBadHost: the address or a port is not valid.
	ErrBadHost = errors.New("field: not a valid address")
	// ErrNoAnswer: the name does not resolve, or no socket could be made.
	ErrNoAnswer = errors.New("field: address not reachable")
)

// PingResult of one ping.
type PingResult struct {
	Sent     int `json:"sent"`
	Received int `json:"received"`
	// Ms is the average time of the answers, at least 1.
	Ms int `json:"ms,omitempty"`
}

// Ping times TCP connects: an accepted or refused connection is an answer.
// A phone app cannot send ICMP everywhere, and cameras answer on these ports.
func Ping(ctx context.Context, host string, ports []int, count int) PingResult {
	out := PingResult{Sent: count}
	var total time.Duration
	dialer := net.Dialer{Timeout: pingTimeout}
	answering := 0
	for i := 0; i < count && ctx.Err() == nil; i++ {
		try := ports
		if answering != 0 {
			try = []int{answering}
		}
		type answer struct {
			port int
			took time.Duration
		}
		ch := make(chan answer, len(try))
		for _, port := range try {
			go func() {
				start := time.Now()
				c, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
				took := time.Since(start)
				if c != nil {
					c.Close()
				}
				if err == nil || errors.Is(err, syscall.ECONNREFUSED) {
					ch <- answer{port, took}
					return
				}
				ch <- answer{}
			}()
		}
		for range try {
			if a := <-ch; a.port != 0 {
				answering = a.port
				out.Received++
				total += a.took
				break
			}
		}
	}
	if out.Received > 0 {
		out.Ms = max(1, int((total / time.Duration(out.Received)).Milliseconds()))
	}
	return out
}

// PortResult says whether one port accepts connections.
type PortResult struct {
	Port int  `json:"port"`
	Open bool `json:"open"`
}

// PortScan tries each port.
func PortScan(ctx context.Context, host string, ports []int) []PortResult {
	byName := map[string]int{}
	for _, p := range ports {
		byName[strconv.Itoa(p)] = p
	}
	open := security.OpenPorts(ctx, nil, host, byName)
	out := make([]PortResult, len(ports))
	for i, p := range ports {
		out[i] = PortResult{Port: p, Open: open[strconv.Itoa(p)]}
	}
	return out
}

func unique(ports ...int) []int {
	var out []int
	for _, p := range ports {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// resolve checks what a person typed and looks a name up once, so a name
// that does not exist says so.
func resolve(ctx context.Context, host string, ports []int) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" || len(host) > 253 || strings.ContainsAny(host, "/@ ?#") || len(ports) > 32 ||
		slices.ContainsFunc(ports, func(n int) bool { return n < 1 || n > 65535 }) {
		return "", ErrBadHost
	}
	addrs, err := net.DefaultResolver.LookupHost(ctx, host)
	if err != nil || len(addrs) == 0 {
		return "", ErrNoAnswer
	}
	return addrs[0], nil
}

// PingHost pings host on ports (common camera ports when none).
func PingHost(ctx context.Context, host string, ports []int) (PingResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	addr, err := resolve(ctx, host, ports)
	if err != nil {
		return PingResult{}, err
	}
	if len(ports) == 0 {
		ports = pingPorts
	}
	return Ping(ctx, addr, unique(ports...), PingCount), nil
}

// ScanHost tests ports of host (the common ones when none).
func ScanHost(ctx context.Context, host string, ports []int) ([]PortResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	addr, err := resolve(ctx, host, ports)
	if err != nil {
		return nil, err
	}
	if len(ports) == 0 {
		ports = commonPorts
	}
	return PortScan(ctx, addr, unique(ports...)), nil
}

// ---- route ----

const (
	traceHops    = 30
	traceWait    = time.Second
	traceSilence = 5 // hops in a row without an answer end the trace
	traceLimit   = 40 * time.Second
)

// ErrTraceUnsupported: this system keeps the routers' answers from apps.
var ErrTraceUnsupported = errors.New("trace: not supported on this system")

// Hop is one router on the way.
type Hop struct {
	TTL int `json:"ttl"`
	// IP is "" when nothing answered at this distance.
	IP string `json:"ip,omitempty"`
	Ms int    `json:"ms,omitempty"`
}

// TraceResult of a route test.
type TraceResult struct {
	// Supported is false where an app may not read the routers' answers.
	Supported bool  `json:"supported"`
	Reached   bool  `json:"reached"`
	Hops      []Hop `json:"hops"`
}

// Prober sends one echo request with the given TTL and says who answered;
// reached means the destination itself did. A zero address is silence.
type Prober func(ctx context.Context, ttl int) (from netip.Addr, reached bool, err error)

// TraceHost lists the routers between here and host.
func TraceHost(ctx context.Context, host string) (TraceResult, error) {
	out := TraceResult{Supported: true, Hops: []Hop{}}
	host = strings.TrimSpace(host)
	if host == "" || len(host) > 253 {
		return out, ErrBadHost
	}
	ctx, cancel := context.WithTimeout(ctx, traceLimit)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return out, ErrBadHost
	}
	probe, done, err := NewProber(ips[0].Unmap())
	switch {
	case errors.Is(err, ErrTraceUnsupported):
		out.Supported = false
	case err != nil:
		return out, ErrNoAnswer
	default:
		defer done()
		out.Hops, out.Reached = Trace(ctx, probe)
	}
	return out, nil
}

// Trace asks one hop further each time until the destination answers, the
// routers stay silent or time runs out. Trailing silence is not listed.
func Trace(ctx context.Context, probe Prober) (hops []Hop, reached bool) {
	hops = []Hop{}
	silent := 0
	for ttl := 1; ttl <= traceHops && silent < traceSilence && ctx.Err() == nil; ttl++ {
		start := time.Now()
		from, done, err := probe(ctx, ttl)
		if err != nil {
			break
		}
		h := Hop{TTL: ttl}
		if from.IsValid() {
			h.IP, h.Ms = from.String(), max(1, int(time.Since(start).Milliseconds()))
			silent = 0
		} else {
			silent++
		}
		hops = append(hops, h)
		if done {
			return hops, true
		}
	}
	return hops[:len(hops)-silent], false
}
