package vnvrmobile

import (
	"bytes"
	"encoding/binary"
	"errors"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/h264"
	"github.com/AlexxIT/go2rtc/pkg/h265"
	"github.com/AlexxIT/go2rtc/pkg/mp4"
	"github.com/pion/rtp"
)

// addVideo links a camera's H.264 or H.265 track to the MP4 consumer with its
// frames mended by splitJoined on the way. go2rtc has no place for that between
// unpacking RTP and writing MP4, so the unpacking is done here and the consumer
// is given whole frames, on the same goroutine and queue as before.
func addVideo(cons *mp4.Consumer, cm *core.Media, cc *core.Codec, track *core.Receiver) error {
	var depay func(*core.Codec, core.HandlerFunc) core.HandlerFunc
	switch track.Codec.Name {
	case core.CodecH264:
		depay = h264.RTPDepay
	case core.CodecH265:
		depay = h265.RTPDepay
	}
	if depay == nil || !track.Codec.IsRTP() {
		return cons.AddTrack(cm, cc, track)
	}
	raw := track.Codec.Clone()
	raw.PayloadType = core.PayloadTypeRAW
	had := len(cons.Senders)
	if err := cons.AddTrack(cm, cc, core.NewReceiver(track.Media, raw)); err != nil {
		return err
	}
	if len(cons.Senders) != had+1 {
		return errors.New("vnvr: the video track was not added")
	}
	whole := cons.Senders[had]
	write := whole.Handler
	whole.Close() // called directly below, its queue is not needed
	in := core.NewSender(cm, track.Codec)
	in.Handler = depay(track.Codec, func(p *rtp.Packet) {
		p.Payload = splitJoined(p.Payload)
		write(p)
	})
	in.HandleRTP(track)
	cons.Senders[had] = in // closed with the consumer
	return nil
}

// splitJoined gives every NAL unit of a frame its own length. Some cameras cut a
// picture into slices and send them as one RTP NAL unit, joined by Annex B start
// codes; a decoder reading by length takes that for one broken slice, and refuses
// every frame without a word. A start code never occurs inside a valid NAL unit.
func splitJoined(avcc []byte) []byte {
	code := []byte{0, 0, 1}
	if !joined(avcc, code) {
		return avcc
	}
	out := make([]byte, 0, len(avcc)+64)
	add := func(nal []byte) {
		nal = bytes.TrimRight(nal, "\x00") // zeros before a start code are not part of the unit
		if len(nal) > 0 {
			out = binary.BigEndian.AppendUint32(out, uint32(len(nal)))
			out = append(out, nal...)
		}
	}
	for len(avcc) >= 4 {
		n := int(binary.BigEndian.Uint32(avcc))
		if n < 0 || n > len(avcc)-4 {
			break
		}
		nal := avcc[4 : 4+n]
		avcc = avcc[4+n:]
		for {
			i := bytes.Index(nal, code)
			if i < 0 {
				break
			}
			add(nal[:i])
			nal = nal[i+len(code):]
		}
		add(nal)
	}
	return out
}

func joined(avcc, code []byte) bool {
	for len(avcc) >= 4 {
		n := int(binary.BigEndian.Uint32(avcc))
		if n < 0 || n > len(avcc)-4 {
			return false
		}
		if bytes.Contains(avcc[4:4+n], code) {
			return true
		}
		avcc = avcc[4+n:]
	}
	return false
}
