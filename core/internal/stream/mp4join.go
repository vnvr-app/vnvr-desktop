package stream

// Joining the camera's sound, untouched, with the converted video: the bundled
// ffmpeg has no sound decoder and loses the sound's durations when copying it.

import (
	"bytes"
	"encoding/binary"
	"errors"
)

type box struct {
	typ string
	// b is the whole box, header included.
	b []byte
}

func (x box) body() []byte { return x.b[8:] }

// boxes splits data into the MP4 boxes it holds, up to the first broken one.
func boxes(data []byte) (out []box) {
	for len(data) >= 8 {
		n := int(binary.BigEndian.Uint32(data))
		if n < 8 || n > len(data) {
			break
		}
		out = append(out, box{string(data[4:8]), data[:n:n]})
		data = data[n:]
	}
	return out
}

func child(data []byte, typ string) (box, bool) {
	for _, x := range boxes(data) {
		if x.typ == typ {
			return x, true
		}
	}
	return box{}, false
}

func wrap(typ string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
	return append(append(out, typ...), body...)
}

// trackID is where a tkhd, tfhd or trex box keeps its track number.
func trackID(x box) []byte {
	at := 4 // version and flags
	if x.typ == "tkhd" {
		at = 12 // and two times
		if len(x.body()) > 0 && x.body()[0] == 1 {
			at = 20
		}
	}
	if len(x.body()) < at+4 {
		return nil
	}
	return x.body()[at : at+4]
}

// sound is the sound track of a source's init segment.
type sound struct {
	trak, trex []byte
	// from is its track number at the source; as is the one it gets beside
	// ffmpeg's video, which is track 1.
	from, as uint32
}

// soundOf finds the sound track; nil when there is none.
func soundOf(init []byte) *sound {
	moov, ok := child(init, "moov")
	if !ok {
		return nil
	}
	var s *sound
	for _, x := range boxes(moov.body()) {
		if x.typ != "trak" {
			continue
		}
		mdia, _ := child(x.body(), "mdia")
		if mdia.b == nil {
			continue
		}
		hdlr, ok := child(mdia.body(), "hdlr")
		if !ok || len(hdlr.body()) < 12 || string(hdlr.body()[8:12]) != "soun" {
			continue
		}
		tkhd, ok := child(x.body(), "tkhd")
		if !ok || trackID(tkhd) == nil {
			continue
		}
		s = &sound{trak: bytes.Clone(x.b), from: binary.BigEndian.Uint32(trackID(tkhd))}
		break
	}
	mvex, ok := child(moov.body(), "mvex")
	if s == nil || !ok {
		return nil
	}
	for _, x := range boxes(mvex.body()) {
		if id := trackID(x); x.typ == "trex" && id != nil && binary.BigEndian.Uint32(id) == s.from {
			s.trex = bytes.Clone(x.b)
		}
	}
	if s.trex == nil {
		return nil
	}
	s.as = max(s.from, 2)
	trak := box{"trak", s.trak}
	tkhd, _ := child(trak.body(), "tkhd")
	binary.BigEndian.PutUint32(trackID(tkhd), s.as)
	binary.BigEndian.PutUint32(trackID(box{"trex", s.trex}), s.as)
	return s
}

// join adds the sound track to the init segment of the converted video.
func (s *sound) join(init []byte) ([]byte, error) {
	var out []byte
	joined := false
	for _, x := range boxes(init) {
		if x.typ != "moov" {
			out = append(out, x.b...)
			continue
		}
		var parts [][]byte
		for _, c := range boxes(x.body()) {
			if c.typ == "mvex" {
				parts = append(parts, s.trak, wrap("mvex", c.body(), s.trex))
				joined = true
				continue
			}
			parts = append(parts, c.b)
		}
		out = append(out, wrap("moov", parts...)...)
	}
	if !joined {
		return nil, errors.New("stream: cannot add the sound to the converted video")
	}
	return out, nil
}

// split parts a message of the source into what goes to ffmpeg and the sound's
// own fragments, which are renumbered in place.
func (s *sound) split(msg []byte) (video, audio []byte) {
	isSound := false
	for _, x := range boxes(msg) {
		if x.typ == "moof" {
			isSound = false
			if traf, ok := child(x.body(), "traf"); ok {
				if tfhd, ok := child(traf.body(), "tfhd"); ok {
					if id := trackID(tfhd); id != nil && binary.BigEndian.Uint32(id) == s.from {
						isSound = true
						binary.BigEndian.PutUint32(id, s.as)
					}
				}
			}
		}
		if isSound && (x.typ == "moof" || x.typ == "mdat") {
			audio = append(audio, x.b...)
		} else {
			video = append(video, x.b...)
		}
	}
	return video, audio
}
