// Package clipfile shows a part of this computer's recordings as one
// ordinary MP4 file. The recorder writes fragmented MP4, which keeps what was
// written when the power fails but which many players, and the previews of
// Google Drive and others, do not open. Here the index is built in memory and
// the pictures are read from the recordings where they are: nothing is
// converted, copied or written. The same part always gives the same bytes, so
// an upload can go on after a restart.
package clipfile

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sort"
	"time"
)

// Errors.
var (
	// ErrEmpty: nothing was recorded in the part asked for.
	ErrEmpty  = errors.New("no video in this part")
	ErrFormat = errors.New("not a VNVR recording")
)

// Source is one recording file and when it began.
type Source struct {
	Path  string
	Start time.Time
}

// maxGap is the most missing time shown as a still picture; over a longer
// gap the video goes straight on.
const maxGap = 2 * time.Second

// File is the MP4. ReadAt may be called from several goroutines.
type File struct {
	Start, End time.Time // of the video in it

	head   []byte
	pieces []piece
	size   int64
	files  []*os.File
}

type piece struct {
	at, off, n int64 // place in the MP4, place in the recording, length
	file       int
}

type sample struct {
	dts  int64 // ticks since the first source began
	size uint32
	cts  int32
	key  bool
}

// run is samples of one track that lie together in a recording.
type run struct {
	file    int
	off     int64
	track   int // index in tracks
	samples []sample
	end     int64 // dts after the last sample
}

type track struct {
	id                       uint32
	scale                    int64
	video                    bool
	trak                     []byte
	defDur, defSize, defFlag uint32
}

func u32(b []byte) uint32 { return binary.BigEndian.Uint32(b) }

// boxes calls fn for each box in b with its type and the whole box.
func boxes(b []byte, fn func(typ string, box []byte)) {
	for len(b) >= 8 {
		n := int(u32(b))
		if n < 8 || n > len(b) {
			return
		}
		fn(string(b[4:8]), b[:n])
		b = b[n:]
	}
}

// Open shows the recordings in sources (in time order) from the keyframe at
// or before from until to. Zero times mean from the beginning and to the end.
func Open(sources []Source, from, to time.Time) (*File, error) {
	if len(sources) == 0 {
		return nil, ErrEmpty
	}
	f := &File{}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()
	zero := sources[0].Start
	var tracks []track
	var runs []run
	var moov []byte
	last := time.Duration(0) // where the video so far ends
	for i, s := range sources {
		file, err := os.Open(s.Path)
		if err != nil {
			if i > 0 && errors.Is(err, os.ErrNotExist) {
				break
			}
			return nil, err
		}
		f.files = append(f.files, file)
		shift := s.Start.Sub(zero)
		if i > 0 && (shift < last || shift > last+maxGap) {
			shift = last
		}
		m, r, err := index(file, i, shift, &tracks, moov)
		if err != nil {
			if i > 0 {
				break // another format: the clip ends here
			}
			return nil, err
		}
		if moov == nil {
			moov = m
		}
		runs = append(runs, r...)
		for _, x := range r {
			if t := tracks[x.track]; t.video {
				last = max(last, ticks(x.end, t.scale))
			}
		}
		if !to.IsZero() && zero.Add(last).After(to) {
			break
		}
	}
	return f, func() error {
		err := f.build(moov, tracks, runs, zero, from, to)
		ok = err == nil
		return err
	}()
}

func ticks(n, scale int64) time.Duration {
	return time.Duration(n/scale)*time.Second + time.Duration(n%scale)*time.Second/time.Duration(scale)
}

func toTicks(d time.Duration, scale int64) int64 {
	return int64(d/time.Second)*scale + int64(d%time.Second)*scale/int64(time.Second)
}

// index reads where every sample of a recording is. want is the moov the
// file must have, nil for the first.
func index(file *os.File, n int, shift time.Duration, tracks *[]track, want []byte) (moov []byte, runs []run, err error) {
	st, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	end := st.Size()
	buf := make([]byte, 4096)
	for off := int64(0); off+8 <= end; {
		// A fragment's index and the head of its pictures fit in one read.
		got, rerr := file.ReadAt(buf[:min(int64(len(buf)), end-off)], off)
		if got < 8 {
			if rerr != nil && rerr != io.EOF {
				return nil, nil, rerr
			}
			break
		}
		b := buf[:got]
		size, typ := int64(u32(b)), string(b[4:8])
		if size == 1 && got >= 16 {
			size = int64(binary.BigEndian.Uint64(b[8:]))
		}
		if size < 8 {
			return nil, nil, ErrFormat
		}
		if off+size > end {
			break // still being written, or cut off by a power failure
		}
		if typ == "moov" || typ == "moof" {
			if size > 16<<20 {
				return nil, nil, ErrFormat
			}
			box := b
			if int64(got) < size {
				box = make([]byte, size)
				if _, err := file.ReadAt(box, off); err != nil {
					return nil, nil, err
				}
			}
			box = box[:size]
			if typ == "moov" {
				moov = append([]byte(nil), box...)
				if want != nil {
					if string(want) != string(moov) {
						return nil, nil, ErrFormat
					}
				} else if *tracks = readTracks(moov); len(*tracks) == 0 {
					return nil, nil, ErrFormat
				}
			} else {
				if moov == nil {
					return nil, nil, ErrFormat
				}
				r, err := readMoof(box, off, n, shift, *tracks)
				if err != nil {
					return nil, nil, err
				}
				for _, x := range r {
					var total int64
					for _, s := range x.samples {
						total += int64(s.size)
					}
					if x.off+total <= end {
						runs = append(runs, x)
					}
				}
			}
		}
		off += size
	}
	if moov == nil {
		return nil, nil, ErrFormat
	}
	return moov, runs, nil
}

func readTracks(moov []byte) (out []track) {
	boxes(moov[8:], func(typ string, trak []byte) {
		if typ != "trak" {
			return
		}
		t := track{trak: trak}
		boxes(trak[8:], func(typ string, b []byte) {
			switch {
			case typ == "tkhd" && len(b) >= 84:
				if t.id = u32(b[20:]); b[8] == 1 {
					t.id = u32(b[28:])
				}
			case typ == "mdia":
				boxes(b[8:], func(typ string, b []byte) {
					switch {
					case typ == "mdhd" && len(b) >= 32:
						if t.scale = int64(u32(b[20:])); b[8] == 1 {
							t.scale = int64(u32(b[28:]))
						}
					case typ == "hdlr" && len(b) >= 20:
						t.video = string(b[16:20]) == "vide"
					}
				})
			}
		})
		if t.id != 0 && t.scale > 0 {
			out = append(out, t)
		}
	})
	boxes(moov[8:], func(typ string, b []byte) {
		if typ != "mvex" {
			return
		}
		boxes(b[8:], func(typ string, b []byte) {
			if typ != "trex" || len(b) < 32 {
				return
			}
			for i := range out {
				if out[i].id == u32(b[12:]) {
					out[i].defDur, out[i].defSize, out[i].defFlag = u32(b[20:]), u32(b[24:]), u32(b[28:])
				}
			}
		})
	})
	return out
}

const notSync = 0x10000

func readMoof(moof []byte, at int64, file int, shift time.Duration, tracks []track) (out []run, err error) {
	boxes(moof[8:], func(typ string, traf []byte) {
		if typ != "traf" || err != nil {
			return
		}
		ti := -1
		base := at
		var dur, size, flag uint32
		var dts int64
		boxes(traf[8:], func(typ string, b []byte) {
			if err != nil || len(b) < 16 {
				return
			}
			fl := u32(b[8:]) & 0xffffff
			p := 12
			next := func() uint32 {
				if p+4 > len(b) {
					err = ErrFormat
					return 0
				}
				v := u32(b[p:])
				p += 4
				return v
			}
			switch typ {
			case "tfhd":
				id := next()
				for i, t := range tracks {
					if t.id == id {
						ti, dur, size, flag = i, t.defDur, t.defSize, t.defFlag
					}
				}
				if fl&1 != 0 {
					base = int64(next())<<32 | int64(next())
				}
				if fl&2 != 0 {
					next()
				}
				if fl&8 != 0 {
					dur = next()
				}
				if fl&0x10 != 0 {
					size = next()
				}
				if fl&0x20 != 0 {
					flag = next()
				}
			case "tfdt":
				if dts = int64(next()); b[8] == 1 {
					dts = dts<<32 | int64(next())
				}
				if ti >= 0 {
					dts += toTicks(shift, tracks[ti].scale)
				}
			case "trun":
				count := next()
				if ti < 0 || count > 1<<20 {
					return
				}
				r := run{file: file, track: ti, off: base}
				if fl&1 != 0 {
					r.off += int64(int32(next()))
				}
				first, hasFirst := uint32(0), fl&4 != 0
				if hasFirst {
					first = next()
				}
				for i := uint32(0); i < count && err == nil; i++ {
					d, s, g, c := dur, size, flag, int32(0)
					if fl&0x100 != 0 {
						d = next()
					}
					if fl&0x200 != 0 {
						s = next()
					}
					if fl&0x400 != 0 {
						g = next()
					} else if i == 0 && hasFirst {
						g = first
					}
					if fl&0x800 != 0 {
						c = int32(next())
					}
					r.samples = append(r.samples, sample{dts: dts, size: s, cts: c, key: g&notSync == 0})
					dts += int64(d)
				}
				r.end = dts
				if len(r.samples) > 0 {
					out = append(out, r)
				}
			}
		})
	})
	return out, err
}

// build chooses the samples and lays out the MP4.
func (f *File) build(moov []byte, tracks []track, runs []run, zero, from, to time.Time) error {
	vi := -1
	for i, t := range tracks {
		if t.video {
			vi = i
			break
		}
	}
	if vi < 0 {
		return ErrEmpty
	}
	scale := tracks[vi].scale
	begin, first := int64(-1), int64(-1)
	for _, r := range runs {
		if r.track != vi {
			continue
		}
		for _, s := range r.samples {
			if !s.key {
				continue
			}
			if first < 0 {
				first = s.dts
			}
			if from.IsZero() || ticks(s.dts, scale) <= from.Sub(zero) {
				if from.IsZero() && begin >= 0 {
					continue
				}
				begin = max(begin, s.dts)
			}
		}
	}
	if begin < 0 {
		begin = first
	}
	start := ticks(begin, scale)
	if begin < 0 || !to.IsZero() && start >= to.Sub(zero) {
		return ErrEmpty
	}
	type chosen struct {
		samples []sample
		chunks  []int64 // places in the media data
		counts  []uint32
		end     int64
	}
	out := make([]chosen, len(tracks))
	var data int64
	lastTrack := -1
	for _, r := range runs {
		sc := tracks[r.track].scale
		off, began := r.off, false
		for i, s := range r.samples {
			at := ticks(s.dts, sc)
			c := &out[r.track]
			// Times only go forward, whatever the stream said.
			if at < start || !to.IsZero() && at >= to.Sub(zero) || len(c.samples) > 0 && s.dts < c.samples[len(c.samples)-1].dts {
				off += int64(s.size)
				began = false
				continue
			}
			if k := len(f.pieces) - 1; k >= 0 && f.pieces[k].file == r.file && f.pieces[k].off+f.pieces[k].n == off {
				f.pieces[k].n += int64(s.size)
			} else {
				f.pieces = append(f.pieces, piece{at: data, off: off, n: int64(s.size), file: r.file})
			}
			if !began && lastTrack != r.track || len(c.chunks) == 0 {
				c.chunks = append(c.chunks, data)
				c.counts = append(c.counts, 0)
			}
			began, lastTrack = true, r.track
			c.counts[len(c.counts)-1]++
			c.samples = append(c.samples, s)
			c.end = r.end
			if i+1 < len(r.samples) {
				c.end = r.samples[i+1].dts
			}
			data += int64(s.size)
			off += int64(s.size)
		}
	}
	v := out[vi]
	if len(v.samples) == 0 {
		return ErrEmpty
	}
	f.Start = zero.Add(start)
	f.End = zero.Add(ticks(v.end, scale))

	// The index comes first, so that a player can start before it has the
	// whole file; its size does not depend on the places it holds.
	wide := data > 1<<32-64<<20
	compose := func(base int64) []byte {
		ftyp := box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2avc1mp41"))
		var body []byte
		longest := time.Duration(0)
		for i, c := range out {
			if len(c.samples) > 0 {
				longest = max(longest, ticks(c.end, tracks[i].scale)-start)
			}
		}
		boxes(moov[8:], func(typ string, b []byte) {
			if typ == "mvhd" {
				body = append(body, movieHead(b, longest)...)
			}
		})
		for i, c := range out {
			if len(c.samples) == 0 {
				continue
			}
			t := tracks[i]
			var places []byte
			for _, x := range c.chunks {
				if wide {
					places = binary.BigEndian.AppendUint64(places, uint64(x+base))
				} else {
					places = binary.BigEndian.AppendUint32(places, uint32(x+base))
				}
			}
			body = append(body, trackBox(t, c.samples, c.end, c.counts, places, wide, toTicks(start, t.scale))...)
		}
		head := append(ftyp, box("moov", body)...)
		if wide {
			head = binary.BigEndian.AppendUint32(head, 1)
			head = append(head, "mdat"...)
			return binary.BigEndian.AppendUint64(head, uint64(data+16))
		}
		head = binary.BigEndian.AppendUint32(head, uint32(data+8))
		return append(head, "mdat"...)
	}
	f.head = compose(int64(len(compose(0))))
	f.size = int64(len(f.head)) + data
	for i := range f.pieces {
		f.pieces[i].at += int64(len(f.head))
	}
	return nil
}

func box(typ string, parts ...[]byte) []byte {
	n := 8
	for _, p := range parts {
		n += len(p)
	}
	b := binary.BigEndian.AppendUint32(make([]byte, 0, n), uint32(n))
	b = append(b, typ...)
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// fullBox is a box that starts with a version and flags.
func fullBox(typ string, version uint32, nums ...uint32) []byte {
	b := binary.BigEndian.AppendUint32(nil, version<<24)
	for _, n := range nums {
		b = binary.BigEndian.AppendUint32(b, n)
	}
	return box(typ, b)
}

// withLength writes a duration at v0 (32 bits) or, in version 1, at v1.
func withLength(b []byte, v0, v1 int, n int64) []byte {
	b = append([]byte(nil), b...)
	if b[8] == 1 && len(b) >= v1+8 {
		binary.BigEndian.PutUint64(b[v1:], uint64(n))
	} else if len(b) >= v0+4 {
		binary.BigEndian.PutUint32(b[v0:], uint32(min(n, 1<<32-1)))
	}
	return b
}

func movieHead(mvhd []byte, d time.Duration) []byte {
	// 1000 ticks a second, whatever was there: trackBox counts on it.
	b := append([]byte(nil), mvhd...)
	if b[8] == 1 {
		binary.BigEndian.PutUint32(b[28:], 1000)
	} else {
		binary.BigEndian.PutUint32(b[20:], 1000)
	}
	return withLength(b, 24, 32, d.Milliseconds())
}

func trackBox(t track, samples []sample, end int64, counts []uint32, places []byte, wide bool, start int64) []byte {
	length := end - samples[0].dts
	late := ticks(samples[0].dts-start, t.scale).Milliseconds()
	shown := ticks(length, t.scale).Milliseconds()
	var body []byte
	boxes(t.trak[8:], func(typ string, b []byte) {
		switch typ {
		case "tkhd":
			h := withLength(b, 28, 36, late+shown)
			h[11] |= 3 // enabled, in the movie
			body = append(body, h...)
			if late > 0 {
				// Sound that begins after the first picture stays in step.
				body = append(body, box("edts", fullBox("elst", 0, 2, uint32(late), 1<<32-1, 1<<16, uint32(shown), 0, 1<<16))...)
			}
		case "mdia":
			var mdia []byte
			boxes(b[8:], func(typ string, b []byte) {
				switch typ {
				case "mdhd":
					mdia = append(mdia, withLength(b, 24, 32, length)...)
				case "minf":
					var minf []byte
					boxes(b[8:], func(typ string, b []byte) {
						if typ == "stbl" {
							b = tables(t, b, samples, end, counts, places, wide)
						}
						minf = append(minf, b...)
					})
					mdia = append(mdia, box("minf", minf)...)
				default:
					mdia = append(mdia, b...)
				}
			})
			body = append(body, box("mdia", mdia)...)
		}
	})
	return box("trak", body)
}

// tables is the sample table: how long, how big and where every sample is.
func tables(t track, stbl []byte, samples []sample, end int64, counts []uint32, places []byte, wide bool) []byte {
	var stsd []byte
	boxes(stbl[8:], func(typ string, b []byte) {
		if typ == "stsd" {
			stsd = append([]byte(nil), b...)
		}
	})
	quickTimeH265(stsd)
	var stts, ctts, stss, stsc []uint32
	sizes := []uint32{0, uint32(len(samples))}
	shifted := false
	for i, s := range samples {
		d := end - s.dts
		if i+1 < len(samples) {
			d = samples[i+1].dts - s.dts
		}
		stts = pairs(stts, uint32(d))
		ctts = pairs(ctts, uint32(s.cts))
		shifted = shifted || s.cts != 0
		if s.key {
			stss = append(stss, uint32(i+1))
		}
		sizes = append(sizes, s.size)
	}
	for i, n := range counts {
		if i == 0 || n != counts[i-1] {
			stsc = append(stsc, uint32(i+1), n, 1)
		}
	}
	list := func(typ string, version uint32, each int, l []uint32) []byte {
		return fullBox(typ, version, append([]uint32{uint32(len(l) / each)}, l...)...)
	}
	parts := [][]byte{stsd, list("stts", 0, 2, stts)}
	if shifted {
		parts = append(parts, list("ctts", 1, 2, ctts))
	}
	if t.video && len(stss) < len(samples) {
		parts = append(parts, list("stss", 0, 1, stss))
	}
	parts = append(parts, list("stsc", 0, 3, stsc), fullBox("stsz", 0, sizes...))
	n := binary.BigEndian.AppendUint32([]byte{0, 0, 0, 0}, uint32(len(counts)))
	if wide {
		parts = append(parts, box("co64", n, places))
	} else {
		parts = append(parts, box("stco", n, places))
	}
	return box("stbl", parts...)
}

// pairs adds v to a list of (count, value).
func pairs(l []uint32, v uint32) []uint32 {
	if n := len(l); n > 0 && l[n-1] == v {
		l[n-2]++
		return l
	}
	return append(l, 1, v)
}

// quickTimeH265 renames "hev1" to "hvc1" when the parameter sets are in the
// index: Apple's players open only that name, and the others both.
func quickTimeH265(stsd []byte) {
	if len(stsd) < 16+86 || string(stsd[20:24]) != "hev1" {
		return
	}
	boxes(stsd[16+86:], func(typ string, b []byte) {
		if typ == "hvcC" && len(b) > 8+22 && b[8+22] >= 3 {
			copy(stsd[20:], "hvc1")
		}
	})
}

// Size is the length of the MP4.
func (f *File) Size() int64 { return f.size }

// ReadAt implements io.ReaderAt.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("clipfile: negative offset")
	}
	done := 0
	for done < len(p) {
		at := off + int64(done)
		if at >= f.size {
			return done, io.EOF
		}
		if at < int64(len(f.head)) {
			done += copy(p[done:], f.head[at:])
			continue
		}
		i := sort.Search(len(f.pieces), func(i int) bool { return f.pieces[i].at+f.pieces[i].n > at })
		x := f.pieces[i]
		in := at - x.at
		n := int(min(int64(len(p)-done), x.n-in))
		got, err := f.files[x.file].ReadAt(p[done:done+n], x.off+in)
		done += got
		if got < n {
			if err == nil || err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return done, err
		}
	}
	return done, nil
}

// Close closes the recordings.
func (f *File) Close() error {
	var err error
	for _, x := range f.files {
		err = errors.Join(err, x.Close())
	}
	f.files = nil
	return err
}
