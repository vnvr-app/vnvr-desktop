// Package dahuap2p reaches Dahua/KBVision devices through Dahua's Easy4IP P2P
// service by serial number.
//
// For each device it keeps two loopback listeners for the life of the core:
// one in front of the device's HTTP port and one in front of its RTSP port.
// The existing dahua driver talks to them as if the device were on the LAN
// (drivers.Target Host 127.0.0.1, Port, RTSPPort). Every accepted connection
// becomes a realm on a P2P tunnel; tunnels are opened on demand, shared by all
// connections to the same device and closed after the library's idle timeout.
//
// The listeners stay put when a tunnel dies and is rebuilt, so the go2rtc
// sources built from them stay valid. Media goes straight between this
// computer and the device (UDP hole punching); Dahua's servers only introduce
// the two. The device password never leaves this process: the library derives
// a key from it for the handshake.
package dahuap2p

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	dahua "github.com/blackjid/dahua-p2p"
	"github.com/blackjid/dahua-p2p/dh"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Errors are link's, so the app handles every provider alike.
var (
	ErrClosed   = link.ErrClosed
	ErrNotFound = link.ErrNotFound
	ErrNoPath   = link.ErrNoPath
)

var _ link.Provider = (*Manager)(nil)

// ID implements link.Provider.
func (m *Manager) ID() model.Link { return model.LinkDahuaP2P }

// Vendor implements link.Provider: the dahua driver talks to the tunnel.
func (m *Manager) Vendor() model.Vendor { return model.VendorDahua }

// Normalize implements link.Provider: upper case, no spaces.
func (m *Manager) Normalize(serial string) (string, error) {
	s := strings.ToUpper(strings.Join(strings.Fields(serial), ""))
	if !ValidSerial(s) {
		return "", link.ErrInvalid
	}
	return s, nil
}

// Target implements link.Provider: loopback ports in front of the tunnel.
func (m *Manager) Target(serial string, c model.Credentials) (drivers.Target, error) {
	hp, rp, err := m.Endpoint(serial, c)
	if err != nil {
		return drivers.Target{Creds: c}, err
	}
	return drivers.Target{Host: "127.0.0.1", Port: hp, RTSPPort: rp, DahuaPort: m.ownPort(serial), Creds: c}, nil
}

// handshakeAttempts: the cloud steps are single UDP request/response pairs
// and one lost reply fails the whole handshake, so retry.
const handshakeAttempts = 3

// playAnswerMax: how long a PLAY may go unanswered before the stream is closed for a retry.
const playAnswerMax = 3 * time.Second

// rtspNegotiateMax bounds how long one RTSP connection may hold the tunnel's
// negotiation lock waiting for PLAY.
const rtspNegotiateMax = 6 * time.Second // was 15 s; over the vendor relay a good negotiation takes up to ~3 s, and a stuck one held every other camera back

var serialRe = regexp.MustCompile(`^[A-Za-z0-9]{8,32}$`)

// ValidSerial reports whether s looks like a Dahua serial number.
func ValidSerial(s string) bool { return serialRe.MatchString(s) }

// Manager owns the loopback endpoints and the shared tunnels.
type Manager struct {
	log *slog.Logger
	sm  *dahua.SessionManager

	mu     sync.Mutex
	eps    map[string]*endpoint // by upper-case serial
	closed bool

	stepMu sync.Mutex
	steps  map[string][]step // by upper-case serial; kept after Forget
}

type step struct {
	at   time.Time
	text string
}

// maxSteps bounds the handshake steps kept for one device.
const maxSteps = 40

var _ link.Tracer = (*Manager)(nil)

func (m *Manager) remember(serial, text string) {
	m.stepMu.Lock()
	defer m.stepMu.Unlock()
	if m.steps == nil {
		m.steps = map[string][]step{}
	}
	key := strings.ToUpper(serial)
	l := append(m.steps[key], step{time.Now(), text})
	m.steps[key] = l[max(0, len(l)-maxSteps):]
}

// Steps implements link.Tracer.
func (m *Manager) Steps(serial string, since time.Time) []string {
	m.stepMu.Lock()
	defer m.stepMu.Unlock()
	var out []string
	for _, s := range m.steps[strings.ToUpper(serial)] {
		if !s.at.Before(since) {
			out = append(out, s.text)
		}
	}
	return out
}

// New returns a manager. Call Close when the core stops.
func New(log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	return &Manager{log: log, sm: dahua.NewSessionManager(), eps: map[string]*endpoint{}}
}

type endpoint struct {
	m        *Manager
	serial   string
	httpLn   net.Listener
	rtspLn   net.Listener
	ownLn    net.Listener // Dahua's own protocol, for talk
	httpPort int
	rtspPort int

	mu    sync.Mutex
	creds model.Credentials

	hsStart sync.Map // handshake start per attempt, for the step trace: key 0

	// The direct path failed on this route (the phone's address) before:
	// handshakes skip it until relayUntil. Guarded by mu.
	relayRoute string
	relayUntil time.Time

	// The device refused a channel without a login, or opened one only with
	// it: later handshakes send the login first-hand. Guarded by mu.
	needsLogin bool
}

// relayMemory is how long a failed direct path is remembered for a route.
const relayMemory = 30 * time.Minute

// LocalRoute is the address this machine would send from to reach the
// internet ("" without a route). A UDP "dial" only looks up the route: no
// packet is sent. It changes between Wi-Fi and mobile data.
func LocalRoute() string {
	c, err := net.Dial("udp", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer c.Close()
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		return a.IP.String()
	}
	return ""
}

// addrRe matches IPv4 and bracketed or bare IPv6 addresses, with a port, so the
// handshake trace can be logged without them.
var addrRe = regexp.MustCompile(`\[?[0-9a-fA-F:]*:[0-9a-fA-F:]+\]?(:\d+)?|\d{1,3}(\.\d{1,3}){3}(:\d+)?`)

// stepTrace logs the handshake's milestones (steps, paths taken, failures)
// with the time since the handshake began. No addresses, serial masked.
func (ep *endpoint) stepTrace(f string, v ...any) {
	if !(strings.HasPrefix(f, "step ") || strings.Contains(f, "established") || strings.Contains(f, "failed") ||
		strings.Contains(f, "timeout") || strings.HasPrefix(f, "relay:")) {
		return
	}
	msg := addrRe.ReplaceAllString(fmt.Sprintf(f, v...), "•")
	msg = strings.ReplaceAll(msg, ep.serial, Mask(ep.serial))
	var ms int64
	if t, ok := ep.hsStart.Load(0); ok {
		ms = time.Since(t.(time.Time)).Milliseconds()
	}
	ep.m.log.Info("dahua p2p: handshake", "serial", Mask(ep.serial), "ms", ms, "step", msg)
	ep.m.remember(ep.serial, fmt.Sprintf("%d ms %s", ms, strings.ReplaceAll(msg, Mask(ep.serial), "•")))
}

// Endpoint returns the loopback HTTP and RTSP ports for the device with this
// serial, starting its listeners on first use. The credentials are used for
// the next tunnel handshake (a running tunnel keeps the ones it was made with).
func (m *Manager) Endpoint(serial string, c model.Credentials) (httpPort, rtspPort int, err error) {
	if !ValidSerial(serial) {
		return 0, 0, link.ErrInvalid
	}
	key := strings.ToUpper(serial)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, 0, ErrClosed
	}
	if ep := m.eps[key]; ep != nil {
		ep.mu.Lock()
		ep.creds = c
		ep.mu.Unlock()
		return ep.httpPort, ep.rtspPort, nil
	}
	ep := &endpoint{m: m, serial: serial, creds: c}
	if ep.httpLn, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		return 0, 0, err
	}
	if ep.rtspLn, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		ep.httpLn.Close()
		return 0, 0, err
	}
	if ep.ownLn, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		ep.httpLn.Close()
		ep.rtspLn.Close()
		return 0, 0, err
	}
	ep.httpPort = ep.httpLn.Addr().(*net.TCPAddr).Port
	ep.rtspPort = ep.rtspLn.Addr().(*net.TCPAddr).Port
	m.eps[key] = ep
	go ep.serve(ep.httpLn, 80)
	go ep.serve(ep.rtspLn, 0)
	go ep.serve(ep.ownLn, ownPort)
	m.log.Info("dahua p2p: endpoint ready", "serial", Mask(serial))
	return ep.httpPort, ep.rtspPort, nil
}

// ownPort is the device's port for Dahua's own protocol.
const ownPort = 37777

// ownPort returns the loopback port of an endpoint's own-protocol listener.
func (m *Manager) ownPort(serial string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ep := m.eps[strings.ToUpper(serial)]; ep != nil {
		return ep.ownLn.Addr().(*net.TCPAddr).Port
	}
	return 0
}

// Check opens (or reuses) a tunnel to the device and releases it. A wrong
// password is reported as drivers.ErrAuth.
func (m *Manager) Check(serial string, c model.Credentials) error {
	if _, _, err := m.Endpoint(serial, c); err != nil {
		return err
	}
	m.mu.Lock()
	ep := m.eps[strings.ToUpper(serial)]
	m.mu.Unlock()
	if ep == nil {
		return ErrClosed
	}
	client, err := ep.acquire()
	if err == nil {
		m.sm.Release(ep.serial, client)
		return nil
	}
	return checkErr(err)
}

// failure names why a handshake failed, from a fixed list.
func failure(err error) string {
	switch {
	case errors.Is(err, dh.ErrDeviceNotFound):
		return "the service does not know this device"
	case errors.Is(err, dh.ErrAuthenticationFailed):
		return "login refused"
	case errors.Is(err, dh.ErrNoAnswerToLogin):
		return "no answer to the login"
	case errors.Is(err, dh.ErrChannelRefused):
		return "the service refused the channel"
	case errors.Is(err, dahua.ErrSessionManagerClosed):
		return "closed"
	}
	return diag.Class(err)
}

// checkErr turns a failed handshake into link's errors.
func checkErr(err error) error {
	switch {
	case errors.Is(err, dh.ErrDeviceNotFound):
		return ErrNotFound
	case errors.Is(err, dh.ErrAuthenticationFailed):
		return fmt.Errorf("%w: %w", drivers.ErrAuth, err)
	case errors.Is(err, dahua.ErrSessionManagerClosed):
		return ErrClosed
	case errors.Is(err, dh.ErrNoAnswerToLogin):
		return fmt.Errorf("%w: %w", link.ErrLogin, err)
	case errors.Is(err, dh.ErrChannelRefused):
		return fmt.Errorf("%w: %w", link.ErrRefused, err)
	}
	return fmt.Errorf("%w: %w", ErrNoPath, err)
}

// Forget stops the listeners for a serial; open connections end with them.
func (m *Manager) Forget(serial string) {
	m.mu.Lock()
	ep := m.eps[strings.ToUpper(serial)]
	delete(m.eps, strings.ToUpper(serial))
	m.mu.Unlock()
	if ep != nil {
		ep.httpLn.Close()
		ep.rtspLn.Close()
		ep.ownLn.Close()
	}
}

// Reset drops every tunnel (the loopback ports stay): the next connection
// handshakes anew over whatever network the device has now.
func (m *Manager) Reset() {
	m.sm.Reset()
}

// Close stops every listener and tunnel.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	eps := m.eps
	m.eps = map[string]*endpoint{}
	m.mu.Unlock()
	for _, ep := range eps {
		ep.httpLn.Close()
		ep.rtspLn.Close()
		ep.ownLn.Close()
	}
	m.sm.CloseAll()
}

// Mask shortens a serial for logs and the UI: first and last three characters.
func Mask(serial string) string {
	if len(serial) <= 6 {
		return "•••"
	}
	return serial[:3] + "•••" + serial[len(serial)-3:]
}

func (ep *endpoint) config() dahua.Config {
	ep.mu.Lock()
	c := ep.creds
	ep.mu.Unlock()
	serial := ep.serial
	return dahua.Config{
		Serial:   serial,
		Username: c.Username,
		Password: c.Password,
		Timeout:  10 * time.Second,
		// The library's protocol trace carries the serial and public
		// addresses: only errors are logged, with the serial masked.
		Trace: ep.stepTrace,
		Error: func(f string, v ...any) {
			ep.m.log.Debug("dahua p2p: " + strings.ReplaceAll(fmt.Sprintf(f, v...), serial, Mask(serial)))
		},
	}
}

// acquire returns a tunnel to the device, retrying the handshake.
func (ep *endpoint) acquire() (*dahua.Client, error) {
	cfg := ep.config()
	route := LocalRoute()
	ep.mu.Lock()
	cfg.SkipDirect = route != "" && route == ep.relayRoute && time.Now().Before(ep.relayUntil)
	needsLogin := ep.needsLogin
	ep.mu.Unlock()
	var opened time.Duration
	var attempt int
	c, withLogin, err := handshake(needsLogin, func(withLogin bool) (*dahua.Client, error) {
		try := cfg
		if !withLogin {
			try.Username, try.Password = "", ""
		}
		attempt++
		start := time.Now()
		ep.hsStart.Store(0, start)
		c, err := ep.m.sm.Acquire(try)
		opened = time.Since(start)
		return c, err
	})
	if err != nil {
		ep.m.remember(ep.serial, "no tunnel: "+failure(err))
		ep.m.log.Info("dahua p2p: no tunnel", "serial", Mask(ep.serial), "err", strings.ReplaceAll(err.Error(), ep.serial, Mask(ep.serial)))
		return nil, err
	}
	if opened <= 50*time.Millisecond {
		return c, nil // a reused tunnel takes microseconds
	}
	path := "direct"
	if c.Relayed() {
		path = "vendor relay"
	}
	if !withLogin {
		path += ", channel without login"
	}
	ep.m.log.Info("dahua p2p: tunnel ready", "serial", Mask(ep.serial), "ms", opened.Milliseconds(), "attempt", attempt, "relayed", c.Relayed(), "login", withLogin)
	ep.m.remember(ep.serial, fmt.Sprintf("%d ms tunnel ready (%s), attempt %d", opened.Milliseconds(), path, attempt))
	ep.mu.Lock()
	ep.needsLogin = withLogin
	if c.Relayed() && !cfg.SkipDirect {
		ep.relayRoute, ep.relayUntil = route, time.Now().Add(relayMemory)
	} else if !c.Relayed() {
		ep.relayRoute = ""
	}
	ep.mu.Unlock()
	return c, nil
}

// handshake runs open up to handshakeAttempts times and reports whether the
// tunnel was opened with the login.
//
// The channel is first asked for without the login. Some cameras (seen on an
// IPC-F22-D) never answer a request that carries it, although the password is
// right, and then ignore every request for the next 20 to 30 seconds, so the
// login cannot be tried first. A device that wants the login refuses at once
// and gets it. Without it here, the camera still checks the password itself,
// on HTTP and RTSP through the tunnel.
func handshake[T any](needsLogin bool, open func(withLogin bool) (T, error)) (c T, withLogin bool, err error) {
	withLogin = needsLogin
	for i := 0; i < handshakeAttempts; i++ {
		c, err = open(withLogin)
		if err == nil || errors.Is(err, dh.ErrDeviceNotFound) || errors.Is(err, dahua.ErrSessionManagerClosed) {
			break
		}
		refused := errors.Is(err, dh.ErrAuthenticationFailed)
		if withLogin && refused {
			break // a wrong password
		}
		// Refused without the login: send it. Silence twice (one lost packet
		// is common): the last attempt sends it too.
		if refused || i == handshakeAttempts-2 {
			withLogin = true
		}
	}
	return c, withLogin, err
}

// serve joins the listener's connections to a port of the device (0: its RTSP port).
func (ep *endpoint) serve(ln net.Listener, port uint32) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go ep.handle(conn, port)
	}
}

// handle joins one loopback connection to a new realm on the device.
//
// BINDs must not overlap RTSP negotiation on a tunnel (the device cannot take
// concurrent DESCRIBE/SETUP), so every realm is opened under the tunnel's
// negotiation lock. An RTSP connection keeps the lock until the device answers
// PLAY (or rtspNegotiateMax); an HTTP connection releases it once bound.
func (ep *endpoint) handle(conn net.Conn, port uint32) {
	rtsp := port == 0
	defer conn.Close()
	start := time.Now()
	client, err := ep.acquire()
	if err != nil {
		return
	}
	defer ep.m.sm.Release(ep.serial, client)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err = client.LockNegotiate(ctx)
	cancel()
	if err != nil {
		ep.m.log.Info("dahua p2p: gave up waiting for the tunnel", "serial", Mask(ep.serial), "rtsp", rtsp, "ms", time.Since(start).Milliseconds())
		return
	}
	var once sync.Once
	release := func() { once.Do(func() { client.DoneNegotiate(); client.UnlockNegotiate() }) }
	defer release()
	locked := time.Now()
	client.WaitSettle()

	if rtsp {
		port = client.RTSPPort()
	}
	dev, err := client.Dial(port)
	if err != nil {
		ep.m.log.Info("dahua p2p: realm refused", "serial", Mask(ep.serial), "port", port, "err", err)
		return
	}
	bound := time.Now()
	defer dev.Close()
	// Only the bind needs the device to itself (concurrent binds fail). The RTSP
	// exchange runs on its own realm, so the next stream may bind now: a grid's
	// streams then negotiate together instead of one after another.
	release()
	if !rtsp {
		pipe(conn, dev, nil, nil)
		return
	}

	playSent := make(chan struct{})
	var sawPlay sync.Once
	// What was said, for the log of a negotiation that did not reach PLAY:
	// request methods and answer codes only (no URLs, no credentials).
	var talkMu sync.Mutex
	var talk []string
	note := func(b []byte, answers bool) {
		talkMu.Lock()
		defer talkMu.Unlock()
		if len(talk) >= 16 {
			return
		}
		for _, line := range bytes.Split(b, []byte("\n")) {
			line = bytes.TrimSpace(line)
			if answers && bytes.HasPrefix(line, []byte("RTSP/1.0 ")) && len(line) >= 12 {
				talk = append(talk, string(line[9:12]))
			} else if !answers {
				for _, m := range []string{"OPTIONS ", "DESCRIBE ", "SETUP ", "PLAY ", "TEARDOWN ", "GET_PARAMETER "} {
					if bytes.HasPrefix(line, []byte(m)) {
						talk = append(talk, strings.TrimSpace(m))
					}
				}
			}
		}
	}
	said := func() string {
		talkMu.Lock()
		defer talkMu.Unlock()
		return strings.Join(talk, ">")
	}
	timer := time.AfterFunc(rtspNegotiateMax, func() {
		ep.m.log.Info("dahua p2p: rtsp still negotiating, letting the next stream go", "serial", Mask(ep.serial), "ms", time.Since(bound).Milliseconds(), "said", said())
		release()
	})
	defer timer.Stop()
	// Over the vendor relay a PLAY sometimes gets no answer at all, and the
	// stream would hang until the player gives up (10 s). A device that answers
	// does so well within playAnswerMax: past it, close so the player retries at once.
	answered := make(chan struct{})
	var answer sync.Once
	toDevice := func(b []byte) {
		note(b, false)
		if bytes.HasPrefix(b, []byte("PLAY ")) || bytes.Contains(b, []byte("\nPLAY ")) {
			sawPlay.Do(func() {
				close(playSent)
				sent := time.Now()
				time.AfterFunc(playAnswerMax, func() {
					select {
					case <-answered:
					default:
						ep.m.log.Info("dahua p2p: no answer to PLAY, closing for a retry", "serial", Mask(ep.serial), "ms", time.Since(sent).Milliseconds())
						dev.Close()
						conn.Close()
					}
				})
			})
		}
	}
	var logged sync.Once
	fromDevice := func(b []byte) {
		select {
		case <-playSent:
		default:
			note(b, true)
		}
		select {
		case <-playSent:
			answer.Do(func() { close(answered); timer.Stop() })
			logged.Do(func() {
				// Where the time to a picture goes, for tuning (no addresses).
				ep.m.log.Info("dahua p2p: rtsp playing", "serial", Mask(ep.serial),
					"tunnel_ms", locked.Sub(start).Milliseconds(),
					"bind_ms", bound.Sub(locked).Milliseconds(),
					"rtsp_ms", time.Since(bound).Milliseconds())
			})
			release() // the device has answered PLAY: negotiation is over
		default:
		}
	}
	pipe(conn, dev, toDevice, fromDevice)
	select {
	case <-playSent:
	default:
		ep.m.log.Info("dahua p2p: rtsp ended before PLAY", "serial", Mask(ep.serial), "ms", time.Since(bound).Milliseconds(), "said", said())
	}
}

// pipe copies both ways until either side closes. The hooks see every chunk
// before it is written.
func pipe(local, dev net.Conn, toDevice, fromDevice func([]byte)) {
	done := make(chan struct{})
	go func() {
		copyWith(dev, local, toDevice)
		dev.Close()
		close(done)
	}()
	copyWith(local, dev, fromDevice)
	local.Close()
	<-done
}

func copyWith(dst io.Writer, src io.Reader, hook func([]byte)) {
	if hook == nil {
		_, _ = io.Copy(dst, src)
		return
	}
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			hook(buf[:n])
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
