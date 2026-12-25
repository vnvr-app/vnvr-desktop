// Package dc adapts Pion DataChannels for remote access: Stream makes the
// "rpc" channel a byte stream (net.Conn) for the JSON-RPC server and client,
// cutting writes into small messages; Media frames fMP4 fragments on
// "media:<trackId>" channels (docs/reference/hub-protocol.md).
package dc

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/pion/datachannel"
	"github.com/pion/webrtc/v4"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// ReadBuf is large enough for any single message we send.
const ReadBuf = 64 << 10

// Stream is a detached DataChannel used as a byte stream.
type Stream struct {
	ch  *webrtc.DataChannel
	rwc datachannel.ReadWriteCloser

	rmu  sync.Mutex
	rbuf []byte
	rest []byte

	wmu sync.Mutex
}

// NewStream wraps a detached channel.
func NewStream(ch *webrtc.DataChannel, rwc datachannel.ReadWriteCloser) *Stream {
	return &Stream{ch: ch, rwc: rwc, rbuf: make([]byte, ReadBuf)}
}

var _ net.Conn = (*Stream)(nil)

// Read returns bytes of the stream, across message boundaries.
func (s *Stream) Read(p []byte) (int, error) {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	for len(s.rest) == 0 {
		n, err := s.rwc.Read(s.rbuf)
		if err != nil {
			return 0, err
		}
		s.rest = s.rbuf[:n]
	}
	n := copy(p, s.rest)
	s.rest = s.rest[n:]
	return n, nil
}

// Write sends p as messages of at most proto.RPCChunk bytes.
func (s *Stream) Write(p []byte) (int, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	total := 0
	for len(p) > 0 {
		n := min(len(p), proto.RPCChunk)
		if _, err := s.rwc.Write(p[:n]); err != nil {
			return total, err
		}
		total += n
		p = p[n:]
	}
	return total, nil
}

// Close closes the channel.
func (s *Stream) Close() error { return s.rwc.Close() }

type addr string

func (a addr) Network() string { return "webrtc" }
func (a addr) String() string  { return string(a) }

func (s *Stream) LocalAddr() net.Addr  { return addr("local") }
func (s *Stream) RemoteAddr() net.Addr { return addr("remote:" + s.ch.Label()) }

// Deadlines are not supported by detached channels; closing the peer
// connection ends blocked reads and writes instead.
func (s *Stream) SetDeadline(time.Time) error      { return nil }
func (s *Stream) SetReadDeadline(time.Time) error  { return nil }
func (s *Stream) SetWriteDeadline(time.Time) error { return nil }

// ---- media framing ----

// ErrTooBig is a fragment over proto.MediaMaxSize.
var ErrTooBig = errors.New("dc: media fragment too large")

// WriteFragment sends one fragment as 'c' chunks ending with an 'e' chunk.
func WriteFragment(w io.Writer, frag []byte) error {
	buf := make([]byte, 0, proto.MediaChunk+1)
	for {
		n := min(len(frag), proto.MediaChunk)
		t := byte(proto.MediaChunkByte)
		if n == len(frag) {
			t = proto.MediaEndByte
		}
		buf = append(append(buf[:0], t), frag[:n]...)
		if _, err := w.Write(buf); err != nil {
			return err
		}
		frag = frag[n:]
		if t == proto.MediaEndByte {
			return nil
		}
	}
}

// Assembler rebuilds fragments from media messages on the client.
type Assembler struct{ buf []byte }

// Add takes one message. It returns a complete fragment when the message
// ends one, the mime for an 'm' message, or an error for 'x'.
func (a *Assembler) Add(msg []byte) (frag []byte, mime string, err error) {
	if len(msg) == 0 {
		return nil, "", nil
	}
	switch msg[0] {
	case proto.MediaMimeByte:
		return nil, string(msg[1:]), nil
	case proto.MediaErrByte:
		return nil, "", errors.New(string(msg[1:]))
	case proto.MediaChunkByte, proto.MediaEndByte:
		if len(a.buf)+len(msg)-1 > proto.MediaMaxSize {
			a.buf = a.buf[:0]
			return nil, "", ErrTooBig
		}
		a.buf = append(a.buf, msg[1:]...)
		if msg[0] == proto.MediaEndByte {
			out := a.buf
			a.buf = nil
			return out, "", nil
		}
	}
	return nil, "", nil
}
