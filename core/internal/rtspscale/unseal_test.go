package rtspscale

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"encoding/binary"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

const sealKey = "ABCDEF12"

// seal encrypts a unit the way the devices do: the inverse of unsealer.unit,
// written apart from it from the description.
func seal(t *testing.T, nal []byte, key string, h265 bool) []byte {
	t.Helper()
	k := make([]byte, 16)
	copy(k, key)
	b, err := aes.NewCipher(k)
	if err != nil {
		t.Fatal(err)
	}
	head, body := []byte{nal[0]}, append([]byte(nil), nal...)
	if h265 {
		head, body = append([]byte(nil), nal[:2]...), append([]byte(nil), nal[2:]...)
	}
	for i := 0; i+16 <= len(body) && i < 4096; i += 16 {
		b.Encrypt(body[i:i+16], body[i:i+16])
	}
	return append(head, body...)
}

type packer struct {
	seq    uint16
	pt     byte
	h265   bool
	marked bool
	size   int
}

func (p *packer) packet(payload []byte, marked bool) *frame {
	d := make([]byte, 12, 24+len(payload))
	d[0], d[1] = 0x80, p.pt
	binary.BigEndian.PutUint16(d[2:], p.seq)
	p.seq++
	if marked {
		d[0] |= 0x10
		d = append(d, 0x40, 0x00, 0x00, 0x02, 0x80, 0x06, 0x00, 0x01, 0x11, 0x21, 0x02, 0x01)
	}
	return &frame{data: append(d, payload...)}
}

func (p *packer) pack(nal []byte) (out []*frame) {
	if len(nal) <= p.size {
		return []*frame{p.packet(nal, p.marked)}
	}
	head, body := []byte{nal[0]&0xE0 | 28, nal[0] & 31}, nal[1:]
	if p.h265 {
		head, body = []byte{nal[0]&0x81 | 49<<1, nal[1], nal[0] >> 1 & 63}, nal[2:]
	}
	fu := len(head) - 1
	for first := true; len(body) > 0; first = false {
		n := min(p.size, len(body))
		h := append([]byte(nil), head...)
		if first {
			h[fu] |= 0x80
		}
		if n == len(body) {
			h[fu] |= 0x40
		}
		out = append(out, p.packet(append(h, body[:n]...), p.marked))
		body = body[n:]
	}
	return out
}

// units puts packets back together to NAL units.
func units(fs []*frame, h265 bool) (out [][]byte) {
	for _, f := range fs {
		off, end, _, _ := span(f.data)
		p := f.data[off:end]
		switch {
		case !h265 && p[0]&31 == 28:
			if p[1]&0x80 != 0 {
				out = append(out, []byte{p[0]&0xE0 | p[1]&31})
			}
			out[len(out)-1] = append(out[len(out)-1], p[2:]...)
		case h265 && p[0]>>1&63 == 49:
			if p[2]&0x80 != 0 {
				out = append(out, []byte{p[0]&0x81 | p[2]&63<<1, p[1]})
			}
			out[len(out)-1] = append(out[len(out)-1], p[3:]...)
		default:
			out = append(out, append([]byte(nil), p...))
		}
	}
	return out
}

func sample(t *testing.T, name string) (out [][]byte) {
	t.Helper()
	b, err := os.ReadFile("../stream/testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range bytes.Split(b, []byte{0, 0, 1}) {
		if p = bytes.TrimRight(p, "\x00"); len(p) > 2 {
			out = append(out, p)
		}
	}
	// Lengths around the edges of a block and of the encrypted part.
	x := byte(0x41)
	if strings.HasSuffix(name, "h265") {
		x = 0x02
	}
	for _, n := range []int{3, 15, 16, 17, 18, 19, 4095, 4096, 4097, 4098, 4099, 20000} {
		u := bytes.Repeat([]byte{0x5A, 0x31, 0x07}, n/3+1)[:n]
		u[0], u[1] = x, 1
		out = append(out, u)
	}
	return out
}

func TestUnsealGivesBackTheVideo(t *testing.T) {
	for _, name := range []string{"testsrc.h264", "testsrc.h265"} {
		for _, size := range []int{100, 1400, 5000} {
			h265 := strings.HasSuffix(name, "h265")
			want := sample(t, name)
			pk := &packer{pt: 96, h265: h265, marked: true, size: size}
			u := &unsealer{block: sealCipher(sealKey), h265: h265}
			var got []*frame
			for _, n := range want {
				for _, f := range pk.pack(seal(t, n, sealKey, h265)) {
					got = append(got, u.feed(f)...)
				}
			}
			have := units(got, h265)
			if len(have) != len(want) {
				t.Fatalf("%s/%d: %d units, want %d", name, size, len(have), len(want))
			}
			for i := range want {
				if !bytes.Equal(have[i], want[i]) {
					t.Fatalf("%s/%d: unit %d (type %x, %d bytes) differs", name, size, i, want[i][0], len(want[i]))
				}
			}
			if u.seal != (Seal{Video: true, Key: KeyFits}) {
				t.Fatalf("%s/%d: %+v", name, size, u.seal)
			}
		}
	}
}

func TestUnsealLeavesClearVideoAlone(t *testing.T) {
	for _, name := range []string{"testsrc.h264", "testsrc.h265"} {
		h265 := strings.HasSuffix(name, "h265")
		pk := &packer{pt: 96, h265: h265, size: 1400}
		u := &unsealer{block: sealCipher(sealKey), h265: h265}
		for _, n := range sample(t, name) {
			for _, f := range pk.pack(n) {
				before := bytes.Clone(f.data)
				if out := u.feed(f); len(out) != 1 || !bytes.Equal(out[0].data, before) {
					t.Fatalf("%s: a clear packet was changed", name)
				}
			}
		}
		if u.seal != (Seal{Clear: true}) {
			t.Fatalf("%s: %+v", name, u.seal)
		}
	}
}

func TestUnsealWrongKeyAndLostPacket(t *testing.T) {
	for _, name := range []string{"testsrc.h264", "testsrc.h265"} {
		h265 := strings.HasSuffix(name, "h265")
		pk := &packer{pt: 96, h265: h265, marked: true, size: 1400}
		u := &unsealer{block: sealCipher("other"), h265: h265}
		for _, n := range sample(t, name) {
			for _, f := range pk.pack(seal(t, n, sealKey, h265)) {
				u.feed(f)
			}
		}
		if u.seal.Key != KeyWrong {
			t.Fatalf("%s: %+v", name, u.seal)
		}
		u = &unsealer{block: sealCipher(sealKey), h265: h265}
		nal := bytes.Repeat([]byte{2, 1, 9}, 3000)
		fs := pk.pack(seal(t, nal, sealKey, h265))
		var got []*frame
		for i, f := range fs {
			if i != 1 {
				got = append(got, u.feed(f)...)
			}
		}
		if len(got) != 0 {
			t.Fatalf("%s: %d packets of a broken unit passed", name, len(got))
		}
		for _, f := range pk.pack(seal(t, nal, sealKey, h265)) {
			got = append(got, u.feed(f)...)
		}
		if have := units(got, h265); len(have) != 1 || !bytes.Equal(have[0], nal) {
			t.Fatalf("%s: the unit after a broken one did not pass", name)
		}
	}
}

func TestUnsealNeverPanics(t *testing.T) {
	for i := 0; i < 200000; i++ {
		d := make([]byte, i%60)
		x := uint32(i)*2654435761 + 7
		for j := range d {
			x = x*1664525 + 1013904223
			d[j] = byte(x >> 24)
		}
		if len(d) > 0 {
			d[0] = 0x80 | d[0]&0x31
		}
		if len(d) > 13 && i%3 == 0 {
			d[0], d[12], d[13] = 0x90, 0x40, 0
		}
		u := &unsealer{block: sealCipher(sealKey), h265: i%2 == 0}
		u.feed(&frame{data: bytes.Clone(d)})
		u.feed(&frame{data: d})
	}
}

// sealedCam is a device that plays the given packets after PLAY, once around
// every 20 ms per packet group, without asking for a login.
func sealedCam(t *testing.T, sdp string, play func(write func(ch byte, f *frame))) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					v, err := read(r)
					if err != nil {
						return
					}
					m, ok := v.(*message)
					if !ok {
						continue
					}
					method, _ := m.request()
					res := &message{first: "RTSP/1.0 200 OK", hdr: [][2]string{{"CSeq", m.get("CSeq")}, {"Session", "7;timeout=60"}}}
					if method == "SETUP" {
						res.hdr = append(res.hdr, [2]string{"Transport", m.get("Transport")})
					}
					if method == "DESCRIBE" {
						res.hdr = append(res.hdr, [2]string{"Content-Type", "application/sdp"})
						res.body = []byte(sdp)
					}
					if _, err := c.Write(res.bytes()); err != nil {
						return
					}
					if method == "PLAY" {
						play(func(ch byte, f *frame) { f.ch = ch; _, _ = c.Write(f.bytes()) })
					}
				}
			}()
		}
	}()
	return "rtsp://" + ln.Addr().String() + "/Streaming/Channels/101"
}

const sdpH264 = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:trackID=1\r\n"
const sdpSound = "m=audio 0 RTP/AVP 8\r\na=control:trackID=2\r\n"

func TestLook(t *testing.T) {
	video := func(marked, sound bool) func(func(byte, *frame)) {
		return func(w func(byte, *frame)) {
			pk := &packer{pt: 96, size: 1400, marked: marked}
			for _, n := range sample(t, "testsrc.h264") {
				if marked {
					n = seal(t, n, sealKey, false)
				}
				for _, f := range pk.pack(n) {
					w(0, f)
				}
			}
			if sound {
				a := &packer{pt: 8}
				w(2, a.packet(make([]byte, 160), marked))
			}
		}
	}
	p := New(nil)
	t.Cleanup(p.Close)
	for _, c := range []struct {
		name, sdp, key string
		play           func(func(byte, *frame))
		want           Seal
	}{
		{"clear", sdpH264, "", video(false, false), Seal{Clear: true}},
		{"clear with sound", sdpH264 + sdpSound, "", video(false, true), Seal{Clear: true}},
		{"encrypted", sdpH264, "", video(true, false), Seal{Video: true}},
		{"right key", sdpH264, sealKey, video(true, false), Seal{Video: true, Key: KeyFits}},
		{"right key, sound too", sdpH264 + sdpSound, sealKey, video(true, true), Seal{Video: true, Audio: true, Key: KeyFits}},
		{"wrong key", sdpH264, "nope", video(true, false), Seal{Video: true, Key: KeyWrong}},
		{"SRTP", strings.Replace(sdpH264, "RTP/AVP", "RTP/SAVP", 1), "", video(false, false), Seal{Foreign: true}},
		{"silent", sdpH264, "", func(func(byte, *frame)) {}, Seal{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			defer cancel()
			got, err := p.Look(ctx, sealedCam(t, c.sdp, c.play), c.key)
			if err != nil || got != c.want {
				t.Fatalf("got %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.names) != 0 || len(p.regs) != 0 {
		t.Fatalf("%d registrations left", len(p.names))
	}
}

func TestSoundIsLeftOutOnceKnownEncrypted(t *testing.T) {
	if got := withoutAudio(sdpH264 + sdpSound + "m=application 0 RTP/AVP 107\r\n"); got != sdpH264+"m=application 0 RTP/AVP 107\r\n" {
		t.Fatalf("%q", got)
	}
	p := New(nil)
	t.Cleanup(p.Close)
	up := sealedCam(t, sdpH264+sdpSound, func(w func(byte, *frame)) { w(2, (&packer{pt: 8}).packet(make([]byte, 160), true)) })
	for i, want := range []bool{true, false} {
		local, err := p.Register("cam", up, Options{Key: sealKey})
		if err != nil {
			t.Fatal(err)
		}
		c := dialClient(t, local)
		if got := strings.Contains(string(c.do("DESCRIBE", local).body), "m=audio"); got != want {
			t.Fatalf("connection %d: sound announced: %v", i, got)
		}
		if i == 0 {
			c.do("PLAY", local)
			if _, err := read(c.r); err == nil {
				t.Fatal("the encrypted sound passed")
			}
		}
	}
}
