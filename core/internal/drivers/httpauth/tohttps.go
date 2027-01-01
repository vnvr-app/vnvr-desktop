package httpauth

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// A device set to send HTTP on to HTTPS ("Enable Redirect") answers every
// request on its HTTP port with a redirect, before it looks at the login.
// toHTTPS asks again over HTTPS and remembers it, so that the drivers need not
// know. It never goes where the device points: only the port is taken, the host
// stays the one the user gave. When HTTPS does not work, the caller gets the
// redirect.
type toHTTPS struct {
	base http.RoundTripper // under it, nil: the shared transports
	t    drivers.Target
}

type httpsKey struct {
	host     string
	port, to int
}

type httpsState struct {
	port  int // the HTTPS port, 0: it did not work
	until time.Time
}

const httpsFor = 10 * time.Minute

var (
	httpsMu   sync.Mutex
	httpsSeen = map[httpsKey]httpsState{}
)

func (u toHTTPS) key() httpsKey { return httpsKey{u.t.Host, u.t.Port, u.t.HTTPSPort} }

func (u toHTTPS) known() (httpsState, bool) {
	httpsMu.Lock()
	defer httpsMu.Unlock()
	s, ok := httpsSeen[u.key()]
	return s, ok && time.Now().Before(s.until)
}

func (u toHTTPS) learn(port int) {
	httpsMu.Lock()
	defer httpsMu.Unlock()
	httpsSeen[u.key()] = httpsState{port, time.Now().Add(httpsFor)}
}

func (u toHTTPS) forget() {
	httpsMu.Lock()
	defer httpsMu.Unlock()
	delete(httpsSeen, u.key())
}

func (u toHTTPS) RoundTrip(req *http.Request) (*http.Response, error) {
	plain := traceTransport{u.base}
	replay := req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
	if req.URL.Scheme != "http" || !replay {
		return plain.RoundTrip(req)
	}
	s, ok := u.known()
	if ok && s.port > 0 {
		resp, err := u.secure(req, s.port)
		if err == nil || !notSent(err) {
			return resp, err
		}
		u.forget() // turned off on the device since
		ok = false
	}
	first, err := again(req)
	if err != nil {
		return nil, err
	}
	resp, err := plain.RoundTrip(first)
	if err != nil || ok {
		return resp, err
	}
	port := u.redirect(resp)
	if port == 0 {
		return resp, nil
	}
	sec, err := u.secure(req, port)
	if err != nil {
		if req.Context().Err() == nil && notSent(err) {
			u.learn(0)
		}
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	u.learn(port)
	return sec, nil
}

// redirect is the port to ask over HTTPS after resp, or 0.
func (u toHTTPS) redirect(resp *http.Response) int {
	if resp.StatusCode < 300 || resp.StatusCode > 399 {
		return 0
	}
	to, err := resp.Location()
	if err != nil || to.Scheme != "https" {
		return 0
	}
	port := 443
	if p := to.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 {
			return 0
		}
	}
	if u.t.RTSPPort > 0 || u.t.HTTPSPort > 0 { // behind a tunnel, which carries 443 only
		if port != 443 {
			return 0
		}
		return u.t.HTTPSPort
	}
	// Behind a public address each port may lead to another device, which
	// should not get this one's login.
	ip := net.ParseIP(u.t.Host)
	if ip == nil || !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
		return 0
	}
	return port
}

func (u toHTTPS) secure(req *http.Request, port int) (*http.Response, error) {
	r, err := again(req)
	if err != nil {
		return nil, err
	}
	to := *req.URL
	to.Scheme, to.Host = "https", net.JoinHostPort(u.t.Host, strconv.Itoa(port))
	r.URL, r.Host = &to, ""
	var base http.RoundTripper = deviceTLS
	if tr, ok := u.base.(*http.Transport); ok {
		c := forDevices(tr)
		c.DisableKeepAlives = true // it is not kept
		base = c
	}
	return traceTransport{base}.RoundTrip(r)
}

// again is a copy of req that can be sent.
func again(req *http.Request) (*http.Request, error) {
	r := req.Clone(req.Context())
	if req.GetBody != nil {
		b, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		r.Body = b
	}
	return r, nil
}

// notSent: no HTTPS connection came about, so the request was not seen.
func notSent(err error) bool {
	var oe *net.OpError
	return errors.Is(err, errHandshake) || errors.As(err, &oe) && oe.Op == "dial"
}

var errHandshake = errors.New("no TLS")

var deviceTLS = forDevices(http.DefaultTransport.(*http.Transport))

// forDevices is tr for the HTTPS of cameras and recorders. Their certificates
// are self-signed, so they are not checked: this is no less safe than the HTTP
// the driver would use otherwise, and the login goes as a digest. Old firmware
// knows old TLS only.
func forDevices(tr *http.Transport) *http.Transport {
	c := tr.Clone()
	cfg := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}
	for _, s := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
		cfg.CipherSuites = append(cfg.CipherSuites, s.ID)
	}
	dial := c.DialContext
	if dial == nil {
		dial = (&net.Dialer{Timeout: 5 * time.Second}).DialContext
	}
	c.ForceAttemptHTTP2 = false
	c.DialTLSContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		raw, err := dial(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		hctx, cancel := context.WithTimeout(ctx, handshakeMax)
		defer cancel()
		t := tls.Client(raw, cfg)
		if err := t.HandshakeContext(hctx); err != nil {
			raw.Close()
			return nil, errors.Join(errHandshake, err)
		}
		return t, nil
	}
	return c
}

// handshakeMax also covers a tunnel that is not let through to the port.
const handshakeMax = 10 * time.Second
