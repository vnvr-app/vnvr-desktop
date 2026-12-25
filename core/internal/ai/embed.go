package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
)

// Embed returns the face vector of a picture (JPEG or PNG), to enrol
// somebody. The sidecar is started for it when no channel keeps it up.
func (m *Manager) Embed(ctx context.Context, picture []byte) (proto.Embedding, error) {
	m.mu.Lock()
	m.scans++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.scans--
		m.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, sidecarWait)
	defer cancel()
	addr, err := m.sidecarAddr(ctx)
	if err != nil {
		if st := m.Status(); st.Error != "" {
			return proto.Embedding{}, errors.New(st.Error)
		}
		return proto.Embedding{}, err
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return proto.Embedding{}, err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	defer context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })()
	if err := json.NewEncoder(conn).Encode(proto.Hello{V: proto.Version, Token: m.token, Channel: "enrol", Embed: picture}); err != nil {
		return proto.Embedding{}, err
	}
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), proto.MaxLine)
	for sc.Scan() {
		var msg proto.Message
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			return proto.Embedding{}, err
		}
		switch {
		case msg.Type == proto.TypeError:
			return proto.Embedding{}, errors.New(msg.Message)
		case msg.Type == proto.TypeEmbedding && msg.Embedding != nil:
			return *msg.Embedding, nil
		}
	}
	if err := sc.Err(); err != nil {
		return proto.Embedding{}, err
	}
	return proto.Embedding{}, errors.New("no answer from the analyser")
}
