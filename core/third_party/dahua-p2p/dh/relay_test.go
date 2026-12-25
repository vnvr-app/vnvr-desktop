package dh

import (
	"bytes"
	"errors"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/blackjid/dahua-p2p/ptcp"
)

// fakePeer stands in for the device, either reached directly (answerSTUN) or
// through the relay agent. It speaks just enough PTCP for the end of the
// handshake: SYNC, control keepalives, 0x19 sign auth and 0x1B confirm.
type fakePeer struct {
	t    *testing.T
	conn *net.UDPConn
	sess *ptcp.Session

	answerSTUN bool // answer a hole punch (direct path works)
	answerAuth bool // answer 0x19 with 0x1A
	silent     bool // drop everything (device not reachable this way)

	mu         sync.Mutex
	keepalives int
	sign       []byte
	confirmed  bool
}

func newFakePeer(t *testing.T) *fakePeer {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePeer{t: t, conn: conn, sess: ptcp.NewSession()}
	t.Cleanup(func() { conn.Close() })
	return p
}

func (p *fakePeer) addr() string { return p.conn.LocalAddr().String() }

func (p *fakePeer) start() {
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := p.conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if p.silent {
				continue
			}
			p.handle(append([]byte(nil), buf[:n]...), from)
		}
	}()
}

func (p *fakePeer) reply(pkt *ptcp.Packet, to *net.UDPAddr) {
	_, _ = p.conn.WriteToUDP(pkt.Serialize(), to)
}

func (p *fakePeer) handle(data []byte, from *net.UDPAddr) {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe, 0xff, 0xe7}) {
		if p.answerSTUN {
			resp := append([]byte{0xff, 0xfe, 0xff, 0xe8}, data[4:20]...)
			_, _ = p.conn.WriteToUDP(resp, from)
		}
		return
	}
	pkt, err := ptcp.ParsePacket(data)
	if err != nil {
		return // STUN confirmation and anything else
	}
	if ptcp.IsControl(pkt) {
		p.sess.Ack(pkt)
		p.mu.Lock()
		p.keepalives++
		p.mu.Unlock()
		p.reply(p.sess.Keepalive(), from)
		return
	}
	switch pkt.Body.Type {
	case ptcp.BodyTypeSync:
		p.reply(p.sess.Send(ptcp.NewSyncBody()), from)
	case ptcp.BodyTypeCommand:
		p.sess.Recv(pkt)
		cmd := pkt.Body.Command
		switch {
		case len(cmd) >= 12 && cmd[0] == 0x19:
			p.mu.Lock()
			p.sign = append([]byte(nil), cmd[12:]...)
			p.mu.Unlock()
			if p.answerAuth {
				p.reply(p.sess.Send(ptcp.NewCommandBody(append([]byte{0x1a}, make([]byte, 11)...))), from)
			} else {
				p.reply(p.sess.Send(ptcp.NewEmptyBody()), from) // ACK only
			}
		case len(cmd) > 0 && cmd[0] == 0x1b:
			p.mu.Lock()
			p.confirmed = true
			p.mu.Unlock()
			p.reply(p.sess.Send(ptcp.NewEmptyBody()), from)
		}
	}
}

func (p *fakePeer) state() (keepalives int, sign []byte, confirmed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.keepalives, p.sign, p.confirmed
}

// shortTimings makes the path phase fast enough for tests.
func shortTimings(t *testing.T) {
	t.Helper()
	oldRetries, oldStun, oldWarm, oldAuth := directRetries, stunWait, relayWarmInterval, relayAuthWait
	directRetries, stunWait, relayWarmInterval, relayAuthWait = 2, 300*time.Millisecond, 50*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() {
		directRetries, stunWait, relayWarmInterval, relayAuthWait = oldRetries, oldStun, oldWarm, oldAuth
	})
}

// clientTo opens a client socket aimed at addr, the way the handshake leaves
// deviceClient (aimed at the device's public address) and p2pClient (aimed
// at the agent).
func clientTo(t *testing.T, addr string) *UDPClient {
	t.Helper()
	c, err := NewUDPClient(2 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	host, rawPort, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(rawPort)
	if err := c.Connect(host, port); err != nil {
		t.Fatal(err)
	}
	return c
}

type pathFixture struct {
	device, agent         *fakePeer
	deviceConn, agentConn *UDPClient
	agentSession          *ptcp.Session
	sign                  []byte
}

func newPathFixture(t *testing.T) *pathFixture {
	shortTimings(t)
	f := &pathFixture{device: newFakePeer(t), agent: newFakePeer(t), agentSession: ptcp.NewSession(), sign: []byte("test-sign-0123456789")}
	f.deviceConn = clientTo(t, f.device.addr())
	f.agentConn = clientTo(t, f.agent.addr())
	return f
}

func (f *pathFixture) connect(t *testing.T) (*HandshakeResult, error) {
	f.device.start()
	f.agent.start()
	opts := HandshakeOptions{Serial: "TESTSERIAL", Timeout: 2 * time.Second, Trace: t.Logf}
	return connectPath(f.deviceConn, f.agentConn, f.agentSession, RandomBytes(8), f.device.addr(), f.device.addr(), f.sign, opts)
}

func TestConnectPathPrefersDirect(t *testing.T) {
	f := newPathFixture(t)
	f.device.answerSTUN, f.device.answerAuth = true, true
	f.agent.answerAuth = true

	res, err := f.connect(t)
	if err != nil {
		t.Fatalf("connectPath: %v", err)
	}
	if res.Relayed || res.Client != f.deviceConn || res.Session == f.agentSession {
		t.Fatalf("want the direct path, got relayed=%t", res.Relayed)
	}
	if _, sign, ok := f.device.state(); !ok || !bytes.Equal(sign, f.sign) {
		t.Fatalf("device did not get sign and confirm: sign=%q confirmed=%t", sign, ok)
	}
	if _, sign, _ := f.agent.state(); sign != nil {
		t.Fatal("sign was sent through the relay although the direct path worked")
	}
}

func TestConnectPathFallsBackToRelay(t *testing.T) {
	f := newPathFixture(t)
	f.device.silent = true // CGNAT: the punch never arrives
	f.agent.answerAuth = true

	res, err := f.connect(t)
	if err != nil {
		t.Fatalf("connectPath: %v", err)
	}
	if !res.Relayed || res.Client != f.agentConn || res.Session != f.agentSession {
		t.Fatalf("want the relay path, got relayed=%t", res.Relayed)
	}
	keepalives, sign, confirmed := f.agent.state()
	if keepalives == 0 {
		t.Error("agent session got no keepalive while the direct path was tried")
	}
	if !bytes.Equal(sign, f.sign) || !confirmed {
		t.Errorf("relay auth incomplete: sign=%q confirmed=%t", sign, confirmed)
	}
	// Our view of the byte stream must match the device's, or the tunnel
	// that inherits the session would stall on its first BIND.
	st := f.agentSession.Stats()
	if want := uint32(12 + len(f.sign) + 12); st.Sent != want || st.PeerRecv != want {
		t.Errorf("sent=%d peerRecv=%d, want %d", st.Sent, st.PeerRecv, want)
	}
	if st.Recv != 12 {
		t.Errorf("recv=%d, want 12 (the 0x1A)", st.Recv)
	}
}

func TestConnectPathRelayWithoutAuthAnswer(t *testing.T) {
	f := newPathFixture(t)
	f.device.silent = true
	f.agent.answerAuth = false // the device ACKs the sign but never sends 0x1A

	res, err := f.connect(t)
	if err != nil {
		t.Fatalf("connectPath: %v", err)
	}
	if !res.Relayed {
		t.Fatal("want the relay path")
	}
	if _, _, confirmed := f.agent.state(); confirmed {
		t.Error("0x1B sent without a 0x1A")
	}
}

func TestConnectPathNoPath(t *testing.T) {
	f := newPathFixture(t)
	f.device.silent = true
	f.agent.silent = true

	_, err := f.connect(t)
	if err == nil {
		t.Fatal("want an error when neither path answers")
	}
	if !errors.Is(err, ErrRelayFailed) || !errors.Is(err, ErrTimeout) {
		t.Errorf("err = %v, want ErrRelayFailed and ErrTimeout", err)
	}
	// Must stay a no-path error: callers map ErrAuthenticationFailed to a
	// wrong password.
	if errors.Is(err, ErrAuthenticationFailed) || errors.Is(err, ErrDeviceNotFound) {
		t.Errorf("err = %v must not read as auth failure or unknown device", err)
	}
}
