package ptcp

import (
	"encoding/binary"
	"sync"
)

// Session manages the PTCP session state
type Session struct {
	mu    sync.Mutex
	sent  uint32 // Total bytes sent
	recv  uint32 // Total bytes received
	count uint32 // Packet counter (excluding sync/empty)
	id    uint32 // Local message ID counter
	rmid  uint32 // Remote message ID (from last received packet)

	// The peer's view of the same conversation, taken from the last packet
	// it sent us. peerRecv/peerRMID are its acknowledgement of our data;
	// peerSent is how much it believes it has sent us.
	peerSent uint32
	peerRecv uint32
	peerRMID uint32

	// modeKnown/sentAfter record how the device fills Header.Sent (see Recv);
	// dups/gaps count refused packets.
	modeKnown bool
	sentAfter bool
	dups      uint64
	gaps      uint64
}

// Stats is a snapshot of both endpoints' counters, used to detect loss.
type Stats struct {
	Sent uint32 // body bytes we have sent
	Recv uint32 // body bytes we have counted as received
	LMID uint32 // messages we have sent

	PeerSent uint32 // body bytes the device says it has sent
	PeerRecv uint32 // body bytes the device says it has received from us
	PeerRMID uint32 // last message of ours the device acknowledged
}

// delta subtracts two wrapping uint32 counters as a signed value, so a
// counter that has run slightly ahead reads as a small negative number
// rather than ~4 billion.
func delta(a, b uint32) int64 { return int64(int32(a - b)) }

// OutBytes is our data the device has not acknowledged. It is normally a
// small in-flight amount that keeps returning to 0; a value that only grows
// means outbound packets are being lost.
func (t Stats) OutBytes() int64 { return delta(t.Sent, t.PeerRecv) }

// OutMsgs is the same signal at message rather than byte granularity. It
// settles at a steady non-zero lag, because the device advances RMID more
// slowly than we emit coalesced ACKs; only growth indicates loss.
func (t Stats) OutMsgs() int64 { return delta(t.LMID, t.PeerRMID) }

// InBytes is data the device claims to have sent that we never counted.
// Slightly negative is normal and means the opposite: the device's Sent in
// the header we are reading predates packets we have already consumed, so we
// are up to one packet ahead of its snapshot. Only sustained growth is loss.
func (t Stats) InBytes() int64 { return delta(t.PeerSent, t.Recv) }

// Stats returns a snapshot of both endpoints' counters.
func (s *Session) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{
		Sent: s.sent, Recv: s.recv, LMID: s.id,
		PeerSent: s.peerSent, PeerRecv: s.peerRecv, PeerRMID: s.peerRMID,
	}
}

// NewSession creates a new PTCP session
func NewSession() *Session {
	return &Session{}
}

// Send creates a packet for the given body and updates session state
func (s *Session) Send(body *Body) *Packet {
	s.mu.Lock()
	defer s.mu.Unlock()

	header := &Header{
		Sent: s.sent,
		Recv: s.recv,
		LMID: s.id,
		RMID: s.rmid,
	}

	// Calculate PID based on body type. The counter is masked to 16 bits so
	// the high half stays zero: without the mask, PID underflows past
	// 0x0000FFFF after 65536 packets (~20min of streaming, since coalesced
	// ACKs run at up to 50/s) and sets bits the device never sees us use.
	switch body.Type {
	case BodyTypeSync:
		header.PID = 0x0002FFFF
	default:
		header.PID = 0x0000FFFF - (s.count & 0xFFFF)
	}

	// Update counters
	s.sent += uint32(body.Len())
	s.id++

	// Increment count for all non-sync packets so each gets a unique PID.
	// The device uses PID for deduplication and will discard duplicate PIDs.
	if body.Type != BodyTypeSync {
		s.count++
	}

	return NewPacket(header, body)
}

// Recv processes a received packet and reports whether it is the next one in
// the device's byte stream.
//
// PTCP runs over UDP and the device retransmits anything we have not
// acknowledged, so the same packet can arrive twice, and a later packet can
// arrive before an earlier one is resent. Every non-empty packet carries in
// Header.Sent the device's byte offset, so only a packet whose offset equals
// what we have counted is taken: a duplicate (offset behind) or a packet after
// a gap (offset ahead) is not counted and must not be delivered. The caller
// ACKs anyway, which tells the device where we are so it resends the gap.
// (VNVR fork: upstream counted every packet, so one retransmission put the
// counters and the RTSP byte stream out of step for the rest of the session.)
//
// The device's acknowledgement of our data (Recv, RMID) is taken from every
// packet, keeping the newest.
func (s *Session) Recv(packet *Packet) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	h := packet.Header
	if delta(h.Recv, s.peerRecv) > 0 || s.peerRecv == 0 {
		s.peerRecv = h.Recv
	}
	if delta(h.RMID, s.peerRMID) > 0 || s.peerRMID == 0 {
		s.peerRMID = h.RMID
	}

	n := uint32(packet.Body.Len())
	if n == 0 {
		// An empty packet is a pure ACK and carries no stream bytes.
		return true
	}

	// Learn on the first data packet whether the device's Sent is the
	// offset before this packet (as ours is) or after it.
	if !s.modeKnown {
		switch {
		case h.Sent == s.recv:
			s.modeKnown = true
		case h.Sent == s.recv+n:
			s.modeKnown, s.sentAfter = true, true
		}
	}
	off := h.Sent
	if s.sentAfter {
		off -= n
	}

	switch d := delta(off, s.recv); {
	case d < 0:
		s.dups++
		return false
	case d > 0:
		s.gaps++
		return false
	}

	s.recv += n
	s.rmid = h.LMID
	s.peerSent = h.Sent
	return true
}

// Ahead reports whether p is a data packet beyond the next expected offset,
// i.e. one that arrived before an earlier, lost packet; it returns the
// packet's offset so the caller can hold it until the gap is filled.
func (s *Session) Ahead(p *Packet) (uint32, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := uint32(p.Body.Len())
	if n == 0 || !s.modeKnown {
		return 0, false
	}
	off := p.Header.Sent
	if s.sentAfter {
		off -= n
	}
	return off, delta(off, s.recv) > 0
}

// Next is the device stream offset of the next packet we expect.
func (s *Session) Next() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recv
}

// Control packets (VNVR fork). A header whose PID has 0x0100 in its high 16
// bits is a session control packet, not stream data: the device sends an
// 11-byte keepalive "0a 00 08 <its Recv, little-endian> 00 00 .. .." this way
// and expects ours in return. Control packets are not counted in Sent/Recv;
// counting the device's keepalive put our Recv 11 bytes ahead of what it had
// sent, after which it ignored our ACKs and the tunnel stalled. Layout seen
// in amithkk/dahua-p2p-rs (src/protocol/ptcp.rs) and on a real NVR.
const controlPID = 0x0100FFFF

// IsControl reports whether p is a session control packet.
func IsControl(p *Packet) bool {
	if p.Header.PID>>16 == 0x0100 {
		return true
	}
	c := p.Body.Command
	return p.Body.Type == BodyTypeCommand && len(c) == 11 && c[0] == 0x0a && c[1] == 0x00 && c[2] == 0x08
}

// Ack takes the device's acknowledgement from a packet without counting it.
func (s *Session) Ack(p *Packet) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if delta(p.Header.Recv, s.peerRecv) > 0 || s.peerRecv == 0 {
		s.peerRecv = p.Header.Recv
	}
}

// Keepalive builds our control keepalive carrying what we have received. It
// does not advance Sent or the message counters.
func (s *Session) Keepalive() *Packet {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload := []byte{0x0a, 0x00, 0x08, 0, 0, 0, 0, 0x00, 0x00, 0x0b, 0x05}
	binary.LittleEndian.PutUint32(payload[3:7], s.recv)
	h := &Header{Sent: s.sent, Recv: s.recv, PID: controlPID, LMID: s.id, RMID: s.rmid}
	return NewPacket(h, NewCommandBody(payload))
}

// Drops returns how many packets Recv refused as duplicates and as arriving
// after a gap.
func (s *Session) Drops() (dups, gaps uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dups, s.gaps
}
