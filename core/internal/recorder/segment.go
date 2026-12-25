package recorder

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// maxBox bounds one top-level box of the incoming fMP4 stream.
const maxBox = 64 << 20

// fragmenter cuts go2rtc's fragmented MP4 stream (ftyp, moov, then moof+mdat
// pairs) into its init segment and its fragments, and says which fragments
// start with a video keyframe, so files can be cut where a player can start.
type fragmenter struct {
	buf      []byte
	init     []byte // ftyp+moov, with hev1/avc3 tags fixed
	video    uint32 // video track id (0 until the moov is read)
	pending  []byte // a moof waiting for its mdat
	keyframe bool

	// onInit gets the init segment once; onFragment each moof+mdat.
	onInit     func(init []byte) error
	onFragment func(frag []byte, keyframe bool) error
}

var errBigBox = errors.New("recorder: box too large")

func (f *fragmenter) Write(p []byte) (int, error) {
	f.buf = append(f.buf, p...)
	for {
		if len(f.buf) < 8 {
			return len(p), nil
		}
		size := int(binary.BigEndian.Uint32(f.buf))
		typ := string(f.buf[4:8])
		if size == 1 || size < 8 || size > maxBox {
			return 0, errBigBox
		}
		if len(f.buf) < size {
			return len(p), nil
		}
		box := f.buf[:size:size]
		if err := f.box(typ, box); err != nil {
			return 0, err
		}
		f.buf = append([]byte(nil), f.buf[size:]...)
	}
}

func (f *fragmenter) box(typ string, box []byte) error {
	switch typ {
	case "ftyp":
		f.init = append(f.init[:0], box...)
	case "moov":
		moov := append([]byte(nil), box...)
		for _, r := range [][2]string{{"hev1", "hvc1"}, {"avc3", "avc1"}} {
			if i := bytes.Index(moov, []byte(r[0])); i >= 0 {
				copy(moov[i:], r[1])
			}
		}
		f.video = videoTrack(moov)
		f.init = append(f.init, moov...)
		if f.onInit != nil {
			return f.onInit(f.init)
		}
	case "moof":
		f.pending = append(f.pending[:0], box...)
		f.keyframe = startsWithKeyframe(box, f.video)
	case "mdat":
		if f.pending == nil {
			return nil // mdat without moof: skip
		}
		frag := make([]byte, 0, len(f.pending)+len(box))
		frag = append(append(frag, f.pending...), box...)
		f.pending = nil
		if f.onFragment != nil {
			return f.onFragment(frag, f.keyframe)
		}
	}
	return nil
}

// children calls fn for each box inside b[off:end].
func children(b []byte, off, end int, fn func(typ string, start, size int) bool) {
	for off+8 <= end {
		size := int(binary.BigEndian.Uint32(b[off:]))
		if size < 8 || off+size > end {
			return
		}
		if !fn(string(b[off+4:off+8]), off, size) {
			return
		}
		off += size
	}
}

// videoTrack returns the track id of the moov's video trak (hdlr "vide").
func videoTrack(moov []byte) uint32 {
	var id uint32
	children(moov, 8, len(moov), func(typ string, s, n int) bool {
		if typ != "trak" {
			return true
		}
		var tid uint32
		vide := false
		children(moov, s+8, s+n, func(t2 string, s2, n2 int) bool {
			switch t2 {
			case "tkhd":
				if n2 >= 24 {
					v := moov[s2+8]
					if v == 1 && n2 >= 32 {
						tid = binary.BigEndian.Uint32(moov[s2+28:])
					} else {
						tid = binary.BigEndian.Uint32(moov[s2+20:])
					}
				}
			case "mdia":
				children(moov, s2+8, s2+n2, func(t3 string, s3, n3 int) bool {
					if t3 == "hdlr" && n3 >= 20 && string(moov[s3+16:s3+20]) == "vide" {
						vide = true
					}
					return true
				})
			}
			return true
		})
		if vide {
			id = tid
			return false
		}
		return true
	})
	return id
}

// startsWithKeyframe reads the video traf of a moof: the first sample's
// flags (trun first_sample_flags, else per-sample flags, else tfhd default)
// have sample_is_non_sync_sample clear.
func startsWithKeyframe(moof []byte, video uint32) bool {
	key := false
	children(moof, 8, len(moof), func(typ string, s, n int) bool {
		if typ != "traf" {
			return true
		}
		var tid uint32
		var defFlags uint32
		haveDef := false
		var first uint32
		haveFirst := false
		children(moof, s+8, s+n, func(t2 string, s2, n2 int) bool {
			switch t2 {
			case "tfhd":
				if n2 < 16 {
					return true
				}
				fl := binary.BigEndian.Uint32(moof[s2+8:]) & 0xffffff
				tid = binary.BigEndian.Uint32(moof[s2+12:])
				p := s2 + 16
				if fl&0x1 != 0 {
					p += 8
				}
				if fl&0x2 != 0 {
					p += 4
				}
				if fl&0x8 != 0 {
					p += 4
				}
				if fl&0x10 != 0 {
					p += 4
				}
				if fl&0x20 != 0 && p+4 <= s2+n2 {
					defFlags, haveDef = binary.BigEndian.Uint32(moof[p:]), true
				}
			case "trun":
				if n2 < 16 {
					return true
				}
				fl := binary.BigEndian.Uint32(moof[s2+8:]) & 0xffffff
				cnt := binary.BigEndian.Uint32(moof[s2+12:])
				p := s2 + 16
				if fl&0x1 != 0 {
					p += 4
				}
				if fl&0x4 != 0 && p+4 <= s2+n2 {
					first, haveFirst = binary.BigEndian.Uint32(moof[p:]), true
					return true
				}
				if fl&0x4 != 0 {
					p += 4
				}
				if fl&0x400 != 0 && cnt > 0 {
					q := p
					if fl&0x100 != 0 {
						q += 4
					}
					if fl&0x200 != 0 {
						q += 4
					}
					if q+4 <= s2+n2 {
						first, haveFirst = binary.BigEndian.Uint32(moof[q:]), true
					}
				}
			}
			return true
		})
		if video != 0 && tid != video {
			return true
		}
		flags, ok := first, haveFirst
		if !ok {
			flags, ok = defFlags, haveDef
		}
		// No flags at all: treat as a keyframe (all-intra or audio-only).
		key = !ok || flags&0x10000 == 0
		return false
	})
	return key
}

// rebase makes a file's media time start at zero: each traf's tfdt
// (baseMediaDecodeTime) is lowered by the track's first value in the file,
// kept in base. go2rtc's times run from the start of the stream, so without
// this a player would show a file cut after an hour as starting at 1:00:00.
// frag is changed in place.
func rebase(frag []byte, base map[uint32]uint64) {
	children(frag, 0, len(frag), func(typ string, s, n int) bool {
		if typ != "moof" {
			return true
		}
		children(frag, s+8, s+n, func(t2 string, s2, n2 int) bool {
			if t2 != "traf" {
				return true
			}
			var tid uint32
			children(frag, s2+8, s2+n2, func(t3 string, s3, n3 int) bool {
				switch t3 {
				case "tfhd":
					if n3 >= 16 {
						tid = binary.BigEndian.Uint32(frag[s3+12:])
					}
				case "tfdt":
					if n3 < 16 {
						return true
					}
					v1 := frag[s3+8] == 1 && n3 >= 20
					var t uint64
					if v1 {
						t = binary.BigEndian.Uint64(frag[s3+12:])
					} else {
						t = uint64(binary.BigEndian.Uint32(frag[s3+12:]))
					}
					b, ok := base[tid]
					if !ok {
						b = t
						base[tid] = t
					}
					t -= min(b, t)
					if v1 {
						binary.BigEndian.PutUint64(frag[s3+12:], t)
					} else {
						binary.BigEndian.PutUint32(frag[s3+12:], uint32(t))
					}
				}
				return true
			})
			return true
		})
		return false
	})
}

// VideoTrackID returns the video track id of an init segment (ftyp+moov), 0
// if it has none. Remote access uses it to find keyframes in a live stream.
func VideoTrackID(init []byte) uint32 {
	var id uint32
	children(init, 0, len(init), func(typ string, s, n int) bool {
		if typ == "moov" {
			id = videoTrack(init[s : s+n])
			return false
		}
		return true
	})
	return id
}

// FragmentKeyframe reports whether a media fragment (moof+mdat) starts with a
// keyframe of track video.
func FragmentKeyframe(frag []byte, video uint32) bool {
	key := false
	children(frag, 0, len(frag), func(typ string, s, n int) bool {
		if typ == "moof" {
			key = startsWithKeyframe(frag[s:s+n], video)
			return false
		}
		return true
	})
	return key
}
