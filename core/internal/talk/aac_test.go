package talk

import (
	"math"
	"testing"

	"github.com/AlexxIT/go2rtc/pkg/aac"
	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/pcm"
	"github.com/AlexxIT/go2rtc/pkg/transcode"
	"github.com/pion/rtp"
)

// What a device that takes AAC only (many recorders) gets is really the sound spoken.
func TestSpeechReachesAACDevice(t *testing.T) {
	dst := &core.Codec{Name: core.CodecAAC, ClockRate: 16000, PayloadType: 97, FmtpLine: "streamtype=5;profile-level-id=1;mode=AAC-hbr;sizelength=13;indexlength=3;indexdeltalength=3;config=1408"}
	src := sourceCodec(dst)
	dec, err := aac.NewDecoder([]byte{0x14, 0x08})
	if err != nil {
		t.Fatal(err)
	}
	var got []int16
	var last uint32
	n := 0
	h := transcode.Handler(dst, src, func(p *rtp.Packet) {
		if n > 0 && p.Timestamp-last != aac.AUTime {
			t.Fatalf("timestamp step %d", p.Timestamp-last)
		}
		last = p.Timestamp
		n++
		if int(p.Payload[2])<<8|int(p.Payload[3]) != (len(p.Payload)-4)<<3 {
			t.Fatal("AU size")
		}
		if got, err = dec.Decode(got, p.Payload[4:]); err != nil {
			t.Fatal(err)
		}
	})
	if h == nil {
		t.Fatal("no conversion")
	}
	for i := 0; i < 50; i++ { // 1 s of 500 Hz
		b := make([]byte, packetSamples)
		for j := range b {
			b[j] = pcm.PCMtoPCMA(int16(8000 * math.Sin(2*math.Pi*500*float64(i*packetSamples+j)/SampleRate)))
		}
		h(&rtp.Packet{Payload: b})
	}
	var sum float64
	crossings := 0
	mid := got[4000:12000]
	for i, v := range mid {
		sum += float64(v) * float64(v)
		if i > 0 && (mid[i-1] < 0) != (v < 0) {
			crossings++
		}
	}
	rms, hz := math.Sqrt(sum/float64(len(mid))), float64(crossings)/2/0.5
	if rms < 4500 || rms > 6800 || math.Abs(hz-500) > 15 {
		t.Fatalf("heard %.0f at %.0f Hz", rms, hz)
	}
}
