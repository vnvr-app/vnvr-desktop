package vnvrmobile

import (
	"bytes"
	"encoding/binary"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/mp4"
	"github.com/pion/rtp"
)

func avccOf(nals ...[]byte) (b []byte) {
	for _, n := range nals {
		b = binary.BigEndian.AppendUint32(b, uint32(len(n)))
		b = append(b, n...)
	}
	return b
}

func TestSplitJoined(t *testing.T) {
	a, b, c := []byte{0x65, 0xb8, 1, 2, 3}, []byte{0x65, 0x11, 4, 5}, []byte{0x65, 0x12, 6}
	sps := []byte{0x67, 0x64, 0, 0x32}
	four, three := []byte{0, 0, 0, 1}, []byte{0, 0, 1}
	whole := avccOf(sps, a, b)
	for name, tc := range map[string]struct{ in, want []byte }{
		"nothing joined":   {whole, whole},
		"long start codes": {avccOf(sps, bytes.Join([][]byte{a, b, c}, four)), avccOf(sps, a, b, c)},
		"short":            {avccOf(bytes.Join([][]byte{a, b, c}, three)), avccOf(a, b, c)},
		"starts with one":  {avccOf(append(bytes.Clone(four), a...)), avccOf(a)},
		"bad length":       {[]byte{0, 0, 9, 9, 1}, []byte{0, 0, 9, 9, 1}},
		"empty":            {nil, nil},
	} {
		if got := splitJoined(tc.in); !bytes.Equal(got, tc.want) {
			t.Errorf("%s: %x, want %x", name, got, tc.want)
		}
	}
}

// A camera that joins a picture's slices in one RTP NAL unit: they come out as units of their own.
func TestJoinedSlicesReachThePlayerApart(t *testing.T) {
	codec := &core.Codec{Name: core.CodecH264, ClockRate: 90000, PayloadType: 96, FmtpLine: "packetization-mode=1"}
	media := &core.Media{Kind: core.KindVideo, Direction: core.DirectionRecvonly, Codecs: []*core.Codec{codec}}
	track := core.NewReceiver(media, codec)
	cons := mp4.NewConsumer(nil)
	if err := addVideo(cons, cons.GetMedias()[0], codec, track); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var out []byte
	pr, pw := io.Pipe()
	go func() { _, _ = cons.WriteTo(pw) }()
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := pr.Read(b)
			mu.Lock()
			out = append(out, b[:n]...)
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	defer pr.Close()

	slice := func(first byte) []byte { return append([]byte{0x65, first}, bytes.Repeat([]byte{0xAB}, 900)...) }
	s1, s2, s3 := slice(0xb8), slice(0x12), slice(0x13)
	seq := uint16(0)
	send := func(ts uint32, nal []byte, last bool) {
		put := func(p []byte, m bool) {
			seq++
			track.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq, Timestamp: ts, Marker: m}, Payload: p})
		}
		if len(nal) < 1000 {
			put(nal, last)
			return
		}
		for i, rest := 0, nal[1:]; len(rest) > 0; i++ {
			n := min(1000, len(rest))
			h := nal[0] & 0x1f
			if i == 0 {
				h |= 0x80
			}
			if n == len(rest) {
				h |= 0x40
			}
			put(append([]byte{nal[0]&0xe0 | 28, h}, rest[:n]...), last && n == len(rest))
			rest = rest[n:]
		}
	}
	for i := range uint32(3) {
		send(i*3600, []byte{0x67, 0x64, 0x00, 0x32, 0xac, 0x2c, 0x6a, 0x80, 0x90, 0x02, 0x8e, 0x9b, 0x80, 0x80, 0x80, 0x81}, false)
		send(i*3600, []byte{0x68, 0xee, 0x31, 0xb2, 0x1b}, false)
		send(i*3600, bytes.Join([][]byte{s1, s2, s3}, []byte{0, 0, 0, 1}), true)
	}
	want := avccOf(s1, s2, s3)
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		mu.Lock()
		ok, n := bytes.Contains(out, want), len(out)
		mu.Unlock()
		if ok {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the slices did not come out apart (%d bytes written)", n)
		}
	}
	in := cons.Senders[0]
	_ = cons.Stop()
	in.Wait() // hangs if closing the stream leaves its goroutine behind
	if got := in.State(); got != "closed" {
		t.Errorf("after closing the stream its queue is %s", got)
	}
}
