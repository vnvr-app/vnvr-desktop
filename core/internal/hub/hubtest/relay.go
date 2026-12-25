// Package hubtest has a small in-process relay for tests of remote access.
// It follows docs/reference/hub-protocol.md (the real one is relay/ in this repository)
// and can tamper with packets to test that clients refuse them.
package hubtest

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// Relay is a test relay.
type Relay struct {
	URL string // ws://127.0.0.1:port
	srv *httptest.Server

	// ICE is given to both sides on accept.
	ICE []proto.ICEServer
	// Limit, if set, is sent with the ICE servers as the relay does when
	// the Hub is over a TURN cap (turn_quota, turn_sessions).
	Limit string
	// Usage, if set, is sent in a hub's ready and answers usage requests,
	// with Licence set to "ok" when the hub presented one.
	Usage *proto.RelayUsage
	// Tamper, if set, may change a packet going to a client.
	Tamper func(p *proto.Packet)

	mu       sync.Mutex
	hubs     map[string]*websocket.Conn
	licences map[string]string // hub id -> licence presented at auth
	asked    int
	clients  map[string]*websocket.Conn
	sessions map[string]string // session -> client conn id
	wmu      sync.Mutex
}

func (r *Relay) usageFor(lic string) *proto.RelayUsage {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Usage == nil {
		return nil
	}
	u := *r.Usage
	if lic != "" {
		u.Licence = "ok"
	}
	return &u
}

// Licence is what hub id presented at auth.
func (r *Relay) Licence(hub string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.licences[hub]
}

// Asked counts usage requests.
func (r *Relay) Asked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

// NewRelay starts a relay; Close it when done.
func NewRelay() *Relay {
	r := &Relay{hubs: map[string]*websocket.Conn{}, licences: map[string]string{}, clients: map[string]*websocket.Conn{}, sessions: map[string]string{}}
	r.srv = httptest.NewServer(http.HandlerFunc(r.serve))
	r.URL = strings.Replace(r.srv.URL, "http", "ws", 1)
	return r
}

// Close stops the relay.
func (r *Relay) Close() { r.srv.CloseClientConnections(); r.srv.Close() }

// Hubs counts connected hubs.
func (r *Relay) Hubs() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.hubs)
}

func (r *Relay) write(c *websocket.Conn, m proto.RelayMsg) {
	b, _ := json.Marshal(m)
	r.wmu.Lock()
	defer r.wmu.Unlock()
	_ = c.Write(context.Background(), websocket.MessageText, b)
}

func read(c *websocket.Conn) (proto.RelayMsg, error) {
	_, b, err := c.Read(context.Background())
	if err != nil {
		return proto.RelayMsg{}, err
	}
	var m proto.RelayMsg
	return m, json.Unmarshal(b, &m)
}

func (r *Relay) serve(w http.ResponseWriter, req *http.Request) {
	if req.URL.Path != proto.RelayPath {
		http.NotFound(w, req)
		return
	}
	c, err := websocket.Accept(w, req, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(proto.MaxPacket)
	nonce := make([]byte, 32)
	_, _ = rand.Read(nonce)
	r.write(c, proto.RelayMsg{T: proto.RelayChallenge, Nonce: proto.B64(nonce), Proto: proto.Version})
	m, err := read(c)
	if err != nil {
		return
	}
	var id string
	hub := false
	switch m.T {
	case proto.RelayAuth:
		pk, err1 := proto.PublicKey(m.PK)
		sig, err2 := proto.UnB64(m.Sig, ed25519.SignatureSize)
		if err1 != nil || err2 != nil || !ed25519.Verify(pk, proto.RelayAuthSigned(nonce), sig) {
			r.write(c, proto.RelayMsg{T: proto.RelayError, Code: proto.RelayErrAuth})
			return
		}
		id, hub = proto.ID(pk), true
		r.mu.Lock()
		r.hubs[id] = c
		r.licences[id] = m.Licence
		r.mu.Unlock()
		r.write(c, proto.RelayMsg{T: proto.RelayReady, Hub: id, Usage: r.usageFor(m.Licence)})
	case proto.RelayClient:
		b := make([]byte, 9)
		_, _ = rand.Read(b)
		id = proto.B64(b)
		r.mu.Lock()
		r.clients[id] = c
		r.mu.Unlock()
		r.write(c, proto.RelayMsg{T: proto.RelayReady, Conn: id})
	default:
		return
	}
	defer func() {
		r.mu.Lock()
		if hub && r.hubs[id] == c {
			delete(r.hubs, id)
		} else {
			delete(r.clients, id)
		}
		r.mu.Unlock()
	}()
	for {
		m, err := read(c)
		if err != nil {
			return
		}
		if m.T == proto.RelayUsageMsg && hub {
			r.mu.Lock()
			r.asked++
			lic := r.licences[id]
			r.mu.Unlock()
			if u := r.usageFor(lic); u != nil {
				r.write(c, proto.RelayMsg{T: proto.RelayUsageMsg, Usage: u})
			}
			continue
		}
		if m.T != proto.RelaySignal {
			continue
		}
		r.mu.Lock()
		if hub {
			cl := r.clients[m.To]
			ok := r.sessions[m.Session] == m.To
			r.mu.Unlock()
			if cl == nil || !ok {
				r.write(c, proto.RelayMsg{T: proto.RelayError, Code: proto.RelayErrUnavailable, Session: m.Session})
				continue
			}
			out := proto.RelayMsg{T: proto.RelaySignal, From: id, Session: m.Session, Packet: m.Packet}
			if r.Tamper != nil {
				var p proto.Packet
				_ = json.Unmarshal(m.Packet, &p)
				r.Tamper(&p)
				out.Packet, _ = json.Marshal(p)
			}
			if m.Accept {
				ice := r.ICE
				if ice == nil {
					ice = []proto.ICEServer{}
				}
				out.ICE, out.Limit = ice, r.Limit
				r.write(c, proto.RelayMsg{T: proto.RelayICE, Session: m.Session, ICE: ice, Limit: r.Limit})
			}
			r.write(cl, out)
			continue
		}
		h := r.hubs[m.To]
		if h != nil {
			r.sessions[m.Session] = id
		}
		r.mu.Unlock()
		if h == nil {
			r.write(c, proto.RelayMsg{T: proto.RelayError, Code: proto.RelayErrUnavailable, Session: m.Session})
			continue
		}
		r.write(h, proto.RelayMsg{T: proto.RelaySignal, From: id, Session: m.Session, Packet: m.Packet})
	}
}
