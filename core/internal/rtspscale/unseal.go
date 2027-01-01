package rtspscale

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"strings"
)

// Hikvision's stream encryption ("Stream Encryption", "image encryption"), as
// seen in RTSP from its recorders and cameras and those sold under other
// names. It is told from the packets themselves, not from the brand:
//
//   - RTP packets of an encrypted NAL unit carry a header extension of profile
//     0x4000; packets without it are clear.
//   - AES-128-ECB, the key being the password filled up with zeros to 16 bytes.
//     Only the first 4096 bytes are encrypted, in whole blocks; the rest is clear.
//   - H.264: a copy of the NAL header, then the encrypted unit, header included.
//   - H.265: the NAL header, then the encrypted body.
//
// Measured on a DS-7208HQHI-K1 by github.com/dsameendra/sentinel-eye (MIT,
// tools/NOTES.md). ECB is the devices' format, not a choice made here.
const (
	sealProfile = 0x4000
	sealedBytes = 4096
)

// KeyState says whether the password opens the video.
type KeyState int

const (
	KeyUnknown KeyState = iota
	KeyFits
	KeyWrong
)

// Seal is what the packets of a stream tell about its encryption.
type Seal struct {
	Video bool     // encrypted pictures were seen
	Audio bool     // encrypted sound was seen
	Clear bool     // a key picture came unencrypted
	Key   KeyState // with a key given
	// Foreign: encrypted in a way no password opens here (SRTP).
	Foreign bool
}

func sealCipher(key string) cipher.Block {
	if key == "" {
		return nil
	}
	var k [aes.BlockSize]byte
	copy(k[:], key)
	b, _ := aes.NewCipher(k[:]) // 16 bytes is always a valid size
	return b
}

// unsealer opens the video of one connection.
type unsealer struct {
	block cipher.Block // nil: only look
	h265  bool
	seal  Seal

	good, bad int

	// The unit being received in fragments.
	held    []*frame
	got     int  // bytes of it held
	open    bool // it is encrypted and its encrypted part is not complete
	skip    bool // a fragment is missing: drop up to the next unit
	lastSeq uint16
}

// span finds the payload of an RTP packet and whether it is marked encrypted.
func span(d []byte) (off, end int, marked, ok bool) {
	if len(d) < 12 || d[0]>>6 != 2 {
		return 0, 0, false, false
	}
	off, end = 12+int(d[0]&15)*4, len(d)
	if d[0]&0x10 != 0 {
		if off+4 > end {
			return 0, 0, false, false
		}
		marked = binary.BigEndian.Uint16(d[off:]) == sealProfile
		off += 4 + int(binary.BigEndian.Uint16(d[off+2:]))*4
	}
	if d[0]&0x20 != 0 && end > off {
		end -= int(d[end-1])
	}
	return off, end, marked, off < end
}

func (u *unsealer) hdr() int {
	if u.h265 {
		return 2
	}
	return 1
}

func (u *unsealer) unitType(b byte) int {
	if u.h265 {
		return int(b >> 1 & 63)
	}
	return int(b & 31)
}

func (u *unsealer) keyPicture(typ int) bool {
	if u.h265 {
		return typ >= 16 && typ <= 21
	}
	return typ == 5
}

func (u *unsealer) note(typ int, marked bool) {
	if marked {
		u.seal.Video = true
	} else if u.keyPicture(typ) {
		u.seal.Clear = true
	}
}

// feed takes a video packet and returns the packets to pass on, in order. An
// encrypted unit is held until its encrypted part is complete.
func (u *unsealer) feed(f *frame) []*frame {
	off, end, marked, ok := span(f.data)
	if !ok {
		return []*frame{f}
	}
	p, h := f.data[off:end], u.hdr()
	if len(p) <= h {
		return []*frame{f}
	}
	fragment, group := 28, 24
	if u.h265 {
		fragment, group = 49, 48
	}
	switch typ := u.unitType(p[0]); typ {
	case fragment:
		return u.fragment(f, off, end, marked)
	case group:
		u.reset()
		return u.group(f, off, end, marked)
	default:
		u.reset()
		u.note(typ, marked)
		if !marked || u.block == nil {
			return []*frame{f}
		}
		var out []byte
		if out, ok = u.unit(p); !ok {
			return nil
		}
		f.data = splice(f.data, off, end, out)
		return []*frame{f}
	}
}

func (u *unsealer) reset() { u.held, u.got, u.open, u.skip = nil, 0, false, false }

func splice(d []byte, off, end int, mid []byte) []byte {
	out := make([]byte, 0, len(d))
	out = append(out, d[:off]...)
	out = append(out, mid...)
	return append(out, d[end:]...)
}

func (u *unsealer) group(f *frame, off, end int, marked bool) []*frame {
	p, h := f.data[off:end], u.hdr()
	out := append([]byte(nil), p[:h]...)
	for at := h; at+2 <= len(p); {
		n := int(binary.BigEndian.Uint16(p[at:]))
		at += 2
		if n == 0 || at+n > len(p) {
			break
		}
		nal := p[at : at+n]
		at += n
		u.note(u.unitType(nal[0]), marked)
		if marked && u.block != nil {
			var ok bool
			if nal, ok = u.unit(nal); !ok {
				return nil
			}
		}
		out = binary.BigEndian.AppendUint16(out, uint16(len(nal)))
		out = append(out, nal...)
	}
	if !marked || u.block == nil {
		return []*frame{f}
	}
	f.data = splice(f.data, off, end, out)
	return []*frame{f}
}

// unit opens a whole NAL unit.
func (u *unsealer) unit(nal []byte) ([]byte, bool) {
	h := u.hdr()
	if len(nal) <= h {
		return nal, true
	}
	drop, ok := u.decrypt(nal[0], [][]byte{nal[h:]}, len(nal)-h)
	if drop {
		nal = nal[1:]
	}
	return nal, ok
}

func (u *unsealer) fragment(f *frame, off, end int, marked bool) []*frame {
	h := u.hdr() + 1 // the unit header and the fragment header
	if end-off < h {
		return []*frame{f}
	}
	p := f.data[off:end]
	seq := binary.BigEndian.Uint16(f.data[2:])
	gap := seq != u.lastSeq+1
	u.lastSeq = seq
	fu := p[h-1]
	if fu&0x80 != 0 {
		u.reset()
		typ := int(fu & 31)
		if u.h265 {
			typ = int(fu & 63)
		}
		u.note(typ, marked)
		u.open = marked && u.block != nil
	} else if gap && u.open {
		u.held, u.open, u.skip = nil, false, true
	}
	if u.skip {
		return nil
	}
	if !u.open {
		return []*frame{f}
	}
	u.held = append(u.held, f)
	u.got += len(p) - h
	if u.got < sealedBytes && fu&0x40 == 0 {
		return nil
	}
	held := u.held
	parts := make([][]byte, len(held))
	for i, x := range held {
		o, e, _, _ := span(x.data)
		parts[i] = x.data[o+h : e]
	}
	first, _, _, _ := span(held[0].data)
	b0 := held[0].data[first]&0xE0 | held[0].data[first+h-1]&31
	if u.h265 {
		b0 = held[0].data[first]&0x81 | held[0].data[first+h-1]&63<<1
	}
	drop, ok := u.decrypt(b0, parts, u.got)
	u.held, u.open = nil, false // what is left of the unit is clear
	if !ok {
		u.skip = true
		return nil
	}
	if drop {
		at := first + h
		if len(parts[0]) > 0 {
			held[0].data = append(held[0].data[:at], held[0].data[at+1:]...)
		}
	}
	return held
}

// decrypt opens, in place, the encrypted part of a unit whose bytes after the
// header lie in parts, n in all. drop: the first of them repeats the header
// and must go. ok is false when the key does not fit: the unit is noise.
func (u *unsealer) decrypt(header byte, parts [][]byte, n int) (drop, ok bool) {
	n = min(n, sealedBytes) / aes.BlockSize * aes.BlockSize
	if n == 0 {
		// Too short to be encrypted, but the header may still be there twice.
		return !u.h265 && len(parts[0]) > 0 && parts[0][0] == header, true
	}
	buf := make([]byte, 0, n)
	for _, p := range parts {
		buf = append(buf, p[:min(len(p), n-len(buf))]...)
	}
	for i := 0; i < n; i += aes.BlockSize {
		u.block.Decrypt(buf[i:], buf[i:])
	}
	if !u.judge(header, buf) {
		return false, false
	}
	for _, p := range parts {
		buf = buf[copy(p, buf):]
	}
	return !u.h265, true
}

// judge checks the key on what it opened.
func (u *unsealer) judge(header byte, plain []byte) bool {
	if u.h265 {
		if u.unitType(header) != 32 {
			return u.seal.Key != KeyWrong
		}
		// A VPS has 16 reserved bits, all set.
		if plain[2] == 0xFF && plain[3] == 0xFF {
			u.seal.Key = KeyFits
			return true
		}
		u.seal.Key = KeyWrong
		return false
	}
	// The unit starts with the header that is also in front of it. One match
	// can be chance (1 in 256).
	if plain[0] != header {
		if u.bad++; u.bad >= 3 && u.bad > u.good {
			u.seal.Key = KeyWrong
		}
		return false
	}
	if u.good++; u.good >= 2 && u.good > u.bad {
		u.seal.Key = KeyFits
	}
	return true
}

// ---- SDP ----

type track struct {
	audio, h264, h265 bool
}

// tracks maps RTP payload types to what they carry; srtp: the pictures are
// encrypted the standard way.
func tracks(sdp string) (m map[byte]track, srtp bool) {
	m = map[byte]track{}
	audio, video := false, false
	for _, l := range strings.Split(sdp, "\n") {
		l = strings.TrimSpace(l)
		if r, ok := strings.CutPrefix(l, "m="); ok {
			f := strings.Fields(r)
			audio, video = f != nil && f[0] == "audio", f != nil && f[0] == "video"
			if video && len(f) > 2 && strings.Contains(f[2], "SAVP") {
				srtp = true
			}
			if audio && len(f) > 3 {
				for _, s := range f[3:] {
					if n, ok := payloadType(s); ok {
						m[n] = track{audio: true}
					}
				}
			}
			continue
		}
		if r, ok := strings.CutPrefix(l, "a=rtpmap:"); ok && video {
			pt, codec, _ := strings.Cut(r, " ")
			codec = strings.ToUpper(codec)
			if n, ok := payloadType(pt); ok {
				m[n] = track{h264: strings.HasPrefix(codec, "H264/"), h265: strings.HasPrefix(codec, "H265/")}
			}
		}
	}
	return m, srtp
}

func payloadType(s string) (byte, bool) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' || n > 127 {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return byte(n), s != "" && n < 128
}

// withoutAudio takes the sound out of an SDP.
func withoutAudio(sdp string) string {
	var b strings.Builder
	skip := false
	for _, l := range strings.SplitAfter(sdp, "\n") {
		if strings.HasPrefix(l, "m=") {
			skip = strings.HasPrefix(l, "m=audio")
		}
		if !skip {
			b.WriteString(l)
		}
	}
	return b.String()
}
