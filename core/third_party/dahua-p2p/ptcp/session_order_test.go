package ptcp

import "testing"

// device simulates the device side: it numbers its packets like Session.Send.
type device struct{ s *Session }

func (d device) payload(n int) *Packet { return d.s.Send(NewPayloadBody(7, make([]byte, n))) }

func TestRecvDropsDuplicatesAndGaps(t *testing.T) {
	dev := device{NewSession()}
	us := NewSession()

	p1, p2, p3 := dev.payload(100), dev.payload(50), dev.payload(30)

	if !us.Recv(p1) {
		t.Fatal("first packet refused")
	}
	if us.Recv(p1) {
		t.Fatal("retransmitted packet accepted")
	}
	if us.Recv(p3) {
		t.Fatal("packet after a gap accepted")
	}
	if !us.Recv(p2) || !us.Recv(p3) {
		t.Fatal("in-order packets refused after a retransmission filled the gap")
	}
	want := uint32(p1.Body.Len() + p2.Body.Len() + p3.Body.Len())
	if got := us.Stats().Recv; got != want {
		t.Fatalf("recv = %d, want %d", got, want)
	}
	if d, g := us.Drops(); d != 1 || g != 1 {
		t.Fatalf("drops = %d dups, %d gaps; want 1, 1", d, g)
	}
}

func TestRecvEmptyAlwaysAcksAndKeepsNewestAck(t *testing.T) {
	us := NewSession()
	newer := NewPacket(&Header{Recv: 200}, NewEmptyBody())
	older := NewPacket(&Header{Recv: 100}, NewEmptyBody())
	if !us.Recv(newer) || !us.Recv(older) {
		t.Fatal("empty packet refused")
	}
	if got := us.Stats().PeerRecv; got != 200 {
		t.Fatalf("peer recv = %d, want the newest ack 200", got)
	}
}

func TestRecvLearnsSentAfterMode(t *testing.T) {
	us := NewSession()
	b1 := NewPayloadBody(7, make([]byte, 10))
	b2 := NewPayloadBody(7, make([]byte, 20))
	n1, n2 := uint32(b1.Len()), uint32(b2.Len())
	if !us.Recv(NewPacket(&Header{Sent: n1}, b1)) {
		t.Fatal("first packet refused in sent-after mode")
	}
	if !us.Recv(NewPacket(&Header{Sent: n1 + n2}, b2)) {
		t.Fatal("second packet refused in sent-after mode")
	}
	if us.Recv(NewPacket(&Header{Sent: n1 + n2}, b2)) {
		t.Fatal("duplicate accepted in sent-after mode")
	}
}

func TestAheadAndNext(t *testing.T) {
	dev := device{NewSession()}
	us := NewSession()
	p1, p2 := dev.payload(10), dev.payload(10)
	if !us.Recv(p1) {
		t.Fatal("first packet refused")
	}
	if off, ahead := us.Ahead(p2); ahead {
		t.Fatalf("next packet reported ahead (off %d)", off)
	}
	p3 := dev.payload(10)
	off, ahead := us.Ahead(p3)
	if !ahead || off != p3.Header.Sent {
		t.Fatalf("Ahead(p3) = %d, %v; want %d, true", off, ahead, p3.Header.Sent)
	}
	if us.Next() != p2.Header.Sent {
		t.Fatalf("Next = %d, want %d", us.Next(), p2.Header.Sent)
	}
}

func TestControlKeepaliveIsNotCounted(t *testing.T) {
	us := NewSession()
	ka := NewPacket(&Header{PID: controlPID, Recv: 40},
		NewCommandBody([]byte{0x0a, 0x00, 0x08, 0x28, 0, 0, 0, 0, 0, 0x0f, 0}))
	if !IsControl(ka) {
		t.Fatal("device keepalive not recognised")
	}
	us.Ack(ka)
	if us.Next() != 0 {
		t.Fatalf("keepalive counted as stream data: next = %d", us.Next())
	}
	if us.Stats().PeerRecv != 40 {
		t.Fatal("keepalive ACK not taken")
	}
	// Same body without the PID flag is still recognised.
	if !IsControl(NewPacket(&Header{}, ka.Body)) {
		t.Fatal("keepalive body not recognised without the PID flag")
	}
	mine := us.Keepalive()
	if !IsControl(mine) || us.Stats().Sent != 0 {
		t.Fatal("our keepalive must be a control packet and not advance Sent")
	}
}
