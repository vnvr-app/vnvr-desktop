package dh

import (
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/blackjid/dahua-p2p/ptcp"
)

// VNVR fork: relay fallback.
//
// The handshake always builds a PTCP session through Dahua's relay agent: it
// is how the sign for the direct path is obtained. After /relay-channel the
// device joins that agent session, and the agent forwards PTCP between us and
// the device (khoanguyen-3fc/dh-p2p `--relay`, ludufre/dahua-p2p). When hole
// punching fails (CGNAT on 4G, symmetric NAT on both ends) that same session
// carries the tunnel instead, so no second relay handshake is needed. A second
// one would be refused anyway for ~15-20 s: a device takes one relay session at
// a time and holds a closed one until its heartbeats time out.
//
// The fallback is automatic and silent by product decision: vendor P2P is a
// user choice, and the user wants the camera, not a NAT diagnosis. Trace says
// which path was taken.

// ErrRelayFailed is wrapped by the handshake error when neither the direct
// path nor the vendor relay reached the device. It never wraps
// ErrAuthenticationFailed: a silent relay says nothing about the password.
var ErrRelayFailed = errors.New("vendor relay did not reach the device")

// Path timings. Variables so tests can shorten them.
var (
	// directRetries is how many hole punches are tried before the relay.
	// A punch that gets no answer rarely gets one on a retry, and with the
	// relay behind it a long direct phase only delays the camera. VNVR fork:
	// one punch (was 2 of 5 s), resent every stunResend inside it.
	directRetries = 1

	// stunWait bounds the wait for the device's answer to one punch. On a
	// path that works the answer comes within one round trip (under 0.5 s
	// measured on LAN); past 1.2 s the vendor relay takes over.
	stunWait = 1200 * time.Millisecond

	// natResend: how long to wait for the agent's NAT info before asking again
	// (VNVR fork; the agent answers within ~150 ms when the packets get through).
	natResend = 1200 * time.Millisecond

	// stunResend is how often the punch is sent again while waiting.
	stunResend = 250 * time.Millisecond

	// drainQuiet is the silence that ends a drain of leftover handshake
	// packets.
	drainQuiet = 150 * time.Millisecond

	// relayWarmInterval is how often the agent session gets a keepalive
	// while the direct path is tried, so the device keeps it.
	relayWarmInterval = 2 * time.Second

	// relayAuthWait bounds the relay's answer to our sign (0x19).
	relayAuthWait = 3 * time.Second
)

// connectPath reaches the device directly through device, and falls back to
// the agent session (agent, agentSession) when that fails. On success the
// caller owns the returned Client and must close the other socket; on error
// the caller closes both.
func connectPath(device, agent *UDPClient, agentSession *ptcp.Session, cid []byte, devicePubAddr, deviceLAddr string, sign []byte, opts HandshakeOptions) (*HandshakeResult, error) {
	warm := keepRelayWarm(agent, agentSession)

	var session *ptcp.Session
	directErr := errors.New("direct path skipped: it failed on this network before")
	tries := directRetries
	if opts.SkipDirect {
		tries = 0
		opts.trace("step 12: direct path skipped (failed on this network before)")
	}
	for attempt := 1; attempt <= tries; attempt++ {
		opts.trace("step 12: attempting direct connection attempt=%d", attempt)
		session, directErr = performDirectHandshake(device, cid, devicePubAddr, deviceLAddr, sign, opts)
		if directErr == nil {
			break
		}
		opts.trace("direct connection attempt %d/%d failed: %s", attempt, directRetries, directErr)
	}
	warm.stop()

	if directErr == nil {
		opts.trace("direct P2P connection established serial=%s", opts.Serial)
		return &HandshakeResult{Client: device, Session: session}, nil
	}
	directErr = fmt.Errorf("direct P2P failed after %d attempts: %w", tries, directErr)

	opts.trace("step 13: direct path failed, using the vendor relay")
	if err := authenticateRelay(agent, agentSession, sign, opts); err != nil {
		return nil, fmt.Errorf("%w; %w: %w", directErr, ErrRelayFailed, err)
	}
	opts.trace("relayed P2P connection established serial=%s", opts.Serial)
	return &HandshakeResult{Client: agent, Session: agentSession, Relayed: true}, nil
}

// relayWarmer keeps the agent session alive while the direct path is tried:
// it sends control keepalives (not counted in the byte stream, so nothing
// needs retransmitting) and takes the device's packets so the session's
// counters stay in step for the tunnel that may inherit it.
type relayWarmer struct {
	quit chan struct{}
	done chan struct{}
}

func keepRelayWarm(c *UDPClient, s *ptcp.Session) *relayWarmer {
	w := &relayWarmer{quit: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		var next time.Time
		for {
			select {
			case <-w.quit:
				return
			default:
			}
			if now := time.Now(); !now.Before(next) {
				_ = c.Send(s.Keepalive().Serialize())
				next = now.Add(relayWarmInterval)
			}
			data, err := c.ReadRaw(200 * time.Millisecond)
			if err != nil {
				var ne net.Error
				if !errors.As(err, &ne) || !ne.Timeout() {
					time.Sleep(50 * time.Millisecond) // never spin on a broken socket
				}
				continue
			}
			if p, err := ptcp.ParsePacket(data); err == nil {
				takeAgentPacket(s, p)
			}
		}
	}()
	return w
}

// stop ends the warmer and waits for it, so the socket and session have one
// user again.
func (w *relayWarmer) stop() {
	close(w.quit)
	<-w.done
}

// takeAgentPacket counts one packet from the agent session the way the
// tunnel's reader does.
func takeAgentPacket(s *ptcp.Session, p *ptcp.Packet) {
	if ptcp.IsControl(p) {
		s.Ack(p)
		return
	}
	s.Recv(p)
}

// authenticateRelay finishes the agent session for use as the tunnel: it
// presents the sign (0x19) and confirms (0x1B) as the direct path does, so the
// device treats both paths alike.
//
// The open implementations disagree on whether the device needs this through
// the agent (dh-p2p and ludufre/dahua-p2p skip both the sign request and the
// auth; RendyPakeY/Dahua-P2P-Relay-Tunnel sends both). So a missing 0x1A is
// not fatal: the session is used as is, the way the implementations that skip
// auth do. Fatal is silence, which means the device is not on the relay.
func authenticateRelay(c *UDPClient, s *ptcp.Session, sign []byte, opts HandshakeOptions) error {
	authCmd := []byte{0x19, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	authCmd = append(authCmd, sign...)
	if err := c.Send(s.Send(ptcp.NewCommandBody(authCmd)).Serialize()); err != nil {
		return fmt.Errorf("send relay auth: %w", err)
	}

	heard, authOK := false, false
	deadline := time.Now().Add(relayAuthWait)
	for !authOK {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		data, err := c.ReadRaw(remaining)
		if err != nil {
			break
		}
		p, err := ptcp.ParsePacket(data)
		if err != nil {
			continue // the agent also sends HTTP-like text
		}
		heard = true
		takeAgentPacket(s, p)
		authOK = p.Body.Type == ptcp.BodyTypeCommand && len(p.Body.Command) > 0 && p.Body.Command[0] == 0x1A
	}

	switch {
	case !heard:
		return fmt.Errorf("no answer through agent within %s: %w", relayAuthWait, ErrTimeout)
	case !authOK:
		opts.trace("relay: device did not acknowledge the sign, using the agent session as is")
		return nil
	}

	ackCmd := []byte{0x1b, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	if err := c.Send(s.Send(ptcp.NewCommandBody(ackCmd)).Serialize()); err != nil {
		return fmt.Errorf("send relay ack: %w", err)
	}
	// Take the device's answer so the counters match what it has sent.
	if data, err := c.ReadRaw(500 * time.Millisecond); err == nil {
		if p, err := ptcp.ParsePacket(data); err == nil {
			takeAgentPacket(s, p)
		}
	}
	return nil
}
