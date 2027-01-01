package stream

// Some cameras pack H.264 in a way that only forgiving decoders read:
//
//   - the slices of a picture glued into one NAL unit with Annex B start codes
//     between them, which go2rtc passes on as one unit;
//   - no SPS and PPS when the connection is set up. go2rtc then declares made-up
//     ones, and the real ones come with the first picture only;
//   - a good SPS when the connection is set up, and an unreadable one with
//     every picture, which then takes the place of the good one.
//
// The decoder in a graphics chip, and with it a webview or the AI's ffmpeg,
// gives no picture at all. Both are faults of the packing, not of the video:
// they are put right here without touching a single picture.

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"iter"
	"slices"
	"sync/atomic"
)

const (
	nalSPS = 7
	nalPPS = 8
	// mendQueue is how many fragments may wait for the first picture.
	mendQueue = 64
)

// mender puts right the fragmented MP4 of one stream as go2rtc writes it: an
// init segment, then one sample per moof and mdat. Anything it does not know
// passes unchanged.
type mender struct {
	video uint32 // the H.264 track; 0: none
	ftyp  []byte
	head  []byte   // the init segment, waiting for the first picture
	queue [][]byte // what came after it
	moof  []byte
	// declared: the init segment has real parameters of the camera's.
	declared bool
	// broken: the last SPS beside a picture was unreadable.
	broken bool
	// found: there was something to put right.
	found atomic.Bool
}

// box takes one whole box and returns the pieces that are ready: the init
// segment, and each fragment, as one piece.
func (m *mender) box(b []byte) [][]byte {
	x := box{string(b[4:8]), b}
	switch x.typ {
	case "ftyp":
		m.ftyp = b
		return nil
	case "moov":
		m.video = h264Track(x)
		m.declared = declaresReal(x)
		init := slices.Concat(m.ftyp, b)
		m.ftyp = nil
		if m.video == 0 {
			return [][]byte{init}
		}
		m.head = init
		return nil
	case "moof":
		out := m.pass(m.moof)
		m.moof = b
		return out
	case "mdat":
		moof := m.moof
		m.moof = nil
		video := m.video != 0 && len(moof) >= 8 && fragmentTrack(moof) == m.video
		if video {
			moof, b = m.split(moof, b)
			moof, b = m.strip(moof, b)
			if m.head != nil {
				if h, ok := declare(m.head, b[8:]); ok {
					m.head = h
					m.found.Store(true)
				}
				return append(m.release(), slices.Concat(moof, b))
			}
		}
		return m.pass(slices.Concat(moof, b))
	}
	return m.pass(b)
}

func (m *mender) pass(b []byte) [][]byte {
	if len(b) == 0 {
		return nil
	}
	if m.head == nil {
		return [][]byte{b}
	}
	m.queue = append(m.queue, b)
	if len(m.queue) < mendQueue {
		return nil
	}
	return m.release()
}

// release lets go of everything that waits for the first picture.
func (m *mender) release() [][]byte {
	var out [][]byte
	if m.head != nil {
		out = append(out, m.head)
	}
	out = append(out, m.queue...)
	m.head, m.queue = nil, nil
	return out
}

// flush gives what is left when the stream ends.
func (m *mender) flush() [][]byte {
	var out [][]byte
	if m.ftyp != nil {
		out = append(out, m.ftyp)
	}
	out = append(out, m.release()...)
	if m.moof != nil {
		out = append(out, m.moof)
	}
	m.ftyp, m.moof = nil, nil
	return out
}

var startCode = []byte{0, 0, 1}

// split gives every slice of a sample a NAL unit of its own. A start code
// cannot occur inside a correct unit (the encoder escapes it).
func (m *mender) split(moof, mdat []byte) (_, _ []byte) {
	data := mdat[8:]
	if !bytes.Contains(data, startCode) {
		return moof, mdat
	}
	out := make([]byte, 8, len(mdat)+16)
	copy(out, mdat[:8])
	n := 0
	add := func(unit []byte) {
		if len(unit) > 0 {
			out = binary.BigEndian.AppendUint32(out, uint32(len(unit)))
			out = append(out, unit...)
			n++
		}
	}
	units := 0
	for len(data) > 0 {
		if len(data) < 4 {
			return moof, mdat
		}
		size := int(binary.BigEndian.Uint32(data))
		if size > len(data)-4 {
			return moof, mdat
		}
		unit := data[4 : 4+size]
		data = data[4+size:]
		units++
		for from := 0; ; {
			i := bytes.Index(unit[from:], startCode)
			if i < 0 {
				break
			}
			i += from
			if i+3 >= len(unit) || !nalStart(unit[i+3]) {
				from = i + 3
				continue
			}
			end := i
			if end > 0 && unit[end-1] == 0 {
				end-- // the four byte start code
			}
			add(unit[:end])
			unit, from = unit[i+3:], 0
		}
		add(unit)
	}
	if n <= units {
		return moof, mdat
	}
	return m.repacked(moof, mdat, out)
}

// repacked is the fragment with out as its mdat.
func (m *mender) repacked(moof, mdat, out []byte) (_, _ []byte) {
	if len(out) != len(mdat) {
		var ok bool
		if moof, ok = resized(moof, uint32(len(mdat)-8), uint32(len(out)-8)); !ok {
			return moof, mdat
		}
		binary.BigEndian.PutUint32(out, uint32(len(out)))
	}
	m.found.Store(true)
	return moof, out
}

// strip leaves out the parameters beside a picture when their SPS cannot be
// read and the init segment has good ones: those then stay in force.
func (m *mender) strip(moof, mdat []byte) (_, _ []byte) {
	if !m.declared {
		return moof, mdat
	}
	parameters := false
	for u := range nalUnits(mdat[8:]) {
		switch u[0] & 0x1f {
		case nalSPS:
			parameters = true
			m.broken = !readableSPS(u)
		case nalPPS:
			parameters = true
		}
	}
	if !parameters || !m.broken {
		return moof, mdat
	}
	out := bytes.Clone(mdat[:8])
	size := 0
	for u := range nalUnits(mdat[8:]) {
		size += 4 + len(u)
		if t := u[0] & 0x1f; t != nalSPS && t != nalPPS {
			out = binary.BigEndian.AppendUint32(out, uint32(len(u)))
			out = append(out, u...)
		}
	}
	// Not whole units to the end, or nothing but parameters: not ours to judge.
	if size != len(mdat)-8 || len(out) == 8 {
		return moof, mdat
	}
	return m.repacked(moof, mdat, out)
}

// nalUnits goes through the units of a sample, as far as they are whole.
func nalUnits(sample []byte) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		for len(sample) > 4 {
			n := int(binary.BigEndian.Uint32(sample))
			if n <= 0 || n > len(sample)-4 || !yield(sample[4:4+n]) {
				return
			}
			sample = sample[4+n:]
		}
	}
}

// The H.264 profiles there are; a webview refuses a stream with another one
// ("Unrecognized video codec profile").
var profiles = []byte{66, 77, 88, 100, 110, 122, 244, 118, 128, 83, 86}

func readableSPS(sps []byte) bool {
	return len(sps) >= 4 && len(sps) <= 1024 && slices.Contains(profiles, sps[1])
}

// go2rtcSPS is what go2rtc declares for a camera that sent no SPS.
var go2rtcSPS = []byte{0x67, 0x42, 0x00, 0x0a, 0xf8, 0x41, 0xa2}

// declaresReal: the init segment holds a readable SPS that is the camera's own.
func declaresReal(moov box) bool {
	for _, x := range boxes(moov.body()) {
		if x.typ != "trak" {
			continue
		}
		path := inTrak(x)
		if path == nil {
			continue
		}
		conf := path[len(path)-1].body()
		if len(conf) < 8 || conf[5]&0x1f == 0 {
			return false
		}
		n := int(binary.BigEndian.Uint16(conf[6:]))
		if len(conf) < 8+n+1 || conf[8+n] == 0 { // no PPS
			return false
		}
		sps := conf[8 : 8+n]
		return readableSPS(sps) && !bytes.Equal(sps, go2rtcSPS)
	}
	return false
}

// nalStart: a header byte that begins a slice, parameters or the like.
func nalStart(b byte) bool {
	t := b & 0x1f
	return b&0x80 == 0 && (t >= 1 && t <= 9)
}

// resized is moof with another size of its one sample, which go2rtc keeps in
// the tfhd (version, flags, track, duration, size).
func resized(moof []byte, from, to uint32) ([]byte, bool) {
	const flags = 0x020038 // default-base-is-moof, duration, size and flags
	moof = bytes.Clone(moof)
	traf, _ := child(moof[8:], "traf")
	if traf.b == nil {
		return moof, false
	}
	tfhd, _ := child(traf.body(), "tfhd")
	if tfhd.b == nil || len(tfhd.body()) != 20 || binary.BigEndian.Uint32(tfhd.body())&0xffffff != flags ||
		binary.BigEndian.Uint32(tfhd.body()[12:]) != from {
		return moof, false
	}
	binary.BigEndian.PutUint32(tfhd.body()[12:], to)
	return moof, true
}

func fragmentTrack(moof []byte) uint32 {
	if traf, ok := child(moof[8:], "traf"); ok {
		if tfhd, ok := child(traf.body(), "tfhd"); ok {
			if id := trackID(tfhd); id != nil {
				return binary.BigEndian.Uint32(id)
			}
		}
	}
	return 0
}

// The boxes around avcC, and where their children start.
var toAvcC = []struct {
	typ  string
	skip int
}{{"mdia", 0}, {"minf", 0}, {"stbl", 0}, {"stsd", 8}, {"avc1", 78}, {"avcC", 0}}

// inTrak follows toAvcC into a trak and returns each box on the way; nil
// when the track is not H.264.
func inTrak(trak box) []box {
	var path []box
	body := trak.body()
	for _, s := range toAvcC {
		x, ok := child(body, s.typ)
		if !ok || len(x.body()) < s.skip {
			return nil
		}
		path = append(path, x)
		body = x.body()[s.skip:]
	}
	return path
}

func h264Track(moov box) uint32 {
	for _, x := range boxes(moov.body()) {
		if x.typ != "trak" || inTrak(x) == nil {
			continue
		}
		if tkhd, ok := child(x.body(), "tkhd"); ok {
			if id := trackID(tkhd); id != nil {
				return binary.BigEndian.Uint32(id)
			}
		}
	}
	return 0
}

// declare puts the SPS and PPS of the first picture into the init segment;
// false: they are there already, or the picture has none.
func declare(init, sample []byte) ([]byte, bool) {
	var sps, pps []byte
	for u := range nalUnits(sample) {
		switch u[0] & 0x1f {
		case nalSPS:
			if readableSPS(u) {
				sps = u
			}
		case nalPPS:
			pps = u
		}
	}
	if sps == nil || len(pps) == 0 || len(pps) > 1024 {
		return init, false
	}
	conf := []byte{1, sps[1], sps[2], sps[3], 0xff, 0xe1}
	conf = append(binary.BigEndian.AppendUint16(conf, uint16(len(sps))), sps...)
	conf = append(binary.BigEndian.AppendUint16(append(conf, 1), uint16(len(pps))), pps...)
	width, height := spsSize(sps)
	done := false
	var out []byte
	for _, x := range boxes(init) {
		if x.typ != "moov" {
			out = append(out, x.b...)
			continue
		}
		var parts [][]byte
		for _, c := range boxes(x.body()) {
			if c.typ == "trak" && !done {
				if path := inTrak(c); path != nil {
					if old := path[len(path)-1].body(); bytes.HasPrefix(old, conf) {
						return init, false
					}
					parts = append(parts, redeclared(c, conf, width, height))
					done = true
					continue
				}
			}
			parts = append(parts, c.b)
		}
		out = append(out, wrap("moov", parts...)...)
	}
	if !done {
		return init, false
	}
	return out, true
}

// redeclared is trak with another avcC and picture size.
func redeclared(trak box, conf []byte, width, height int) []byte {
	trak = box{trak.typ, bytes.Clone(trak.b)}
	path := inTrak(trak)
	if width > 0 && height > 0 {
		avc1 := path[4].body()
		binary.BigEndian.PutUint16(avc1[24:], uint16(width))
		binary.BigEndian.PutUint16(avc1[26:], uint16(height))
		if tkhd, ok := child(trak.body(), "tkhd"); ok && len(tkhd.body()) >= 84 {
			at := tkhd.body()[len(tkhd.body())-8:]
			binary.BigEndian.PutUint32(at, uint32(width)<<16)
			binary.BigEndian.PutUint32(at[4:], uint32(height)<<16)
		}
	}
	inner := wrap("avcC", conf)
	for i := len(path) - 2; i >= -1; i-- {
		parent, skip := trak, 0
		if i >= 0 {
			parent, skip = path[i], toAvcC[i].skip
		}
		parts := [][]byte{parent.body()[:skip]}
		for _, x := range boxes(parent.body()[skip:]) {
			if x.typ == toAvcC[i+1].typ && inner != nil {
				parts = append(parts, inner)
				inner = nil
				continue
			}
			parts = append(parts, x.b)
		}
		inner = wrap(parent.typ, parts...)
	}
	return inner
}

// spsSize reads the picture's size from an H.264 SPS; 0, 0 when it cannot.
func spsSize(sps []byte) (width, height int) {
	b := bits{b: bytes.ReplaceAll(sps[1:], []byte{0, 0, 3}, []byte{0, 0})}
	profile := b.read(8)
	b.read(16)
	b.ue()
	chroma := 1
	if slices.Contains([]int{100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135}, profile) {
		if chroma = b.ue(); chroma == 3 {
			b.read(1)
		}
		b.ue()
		b.ue()
		b.read(1)
		if b.read(1) == 1 {
			return 0, 0 // scaling lists: not worth reading for a size
		}
	}
	b.ue()
	switch b.ue() {
	case 0:
		b.ue()
	case 1:
		b.read(1)
		b.ue()
		b.ue()
		for n := b.ue(); n > 0 && !b.end; n-- {
			b.ue()
		}
	}
	b.ue()
	b.read(1)
	width = (b.ue() + 1) * 16
	rows := b.ue() + 1
	frames := b.read(1)
	height = rows * 16 * (2 - frames)
	if frames == 0 {
		b.read(1)
	}
	b.read(1)
	if b.read(1) == 1 {
		x, y := 1, 2-frames
		if chroma == 1 || chroma == 2 {
			x = 2
		}
		if chroma == 1 {
			y *= 2
		}
		width -= (b.ue() + b.ue()) * x
		height -= (b.ue() + b.ue()) * y
	}
	if b.end || width <= 0 || height <= 0 || width > 16384 || height > 16384 {
		return 0, 0
	}
	return width, height
}

// bits reads an H.264 header.
type bits struct {
	b   []byte
	at  int
	end bool // read past the end
}

func (r *bits) read(n int) int {
	v := 0
	for ; n > 0; n-- {
		if r.at >= 8*len(r.b) {
			r.end = true
			return 0
		}
		v = v<<1 | int(r.b[r.at/8]>>(7-r.at%8)&1)
		r.at++
	}
	return v
}

func (r *bits) ue() int {
	n := 0
	for r.read(1) == 0 {
		if n++; r.end || n > 24 {
			r.end = true
			return 0
		}
	}
	return 1<<n - 1 + r.read(n)
}

// mended is an MSE stream put right on its way.
type mended struct {
	MSEStream
	m     mender
	ready [][]byte
}

// mend wraps s, unless that was done already.
func mend(s MSEStream) *mended {
	if m, ok := s.(*mended); ok {
		return m
	}
	return &mended{MSEStream: s}
}

func (s *mended) Next(ctx context.Context) ([]byte, error) {
	for len(s.ready) == 0 {
		msg, err := s.MSEStream.Next(ctx)
		if err != nil {
			return nil, err
		}
		for _, x := range boxes(msg) {
			s.ready = append(s.ready, s.m.box(x.b)...)
			msg = msg[len(x.b):]
		}
		if len(msg) > 0 { // not MP4 boxes
			s.ready = append(s.ready, msg)
		}
	}
	b := s.ready[0]
	s.ready = s.ready[1:]
	return b, nil
}

// peek reads the init segment, which is still the next to come afterwards,
// and says whether the stream had anything to put right.
func (s *mended) peek(ctx context.Context) (bool, error) {
	b, err := s.Next(ctx)
	if err != nil {
		return false, err
	}
	s.ready = append([][]byte{b}, s.ready...)
	return s.m.found.Load(), nil
}

// mendWriter puts right a stream that comes in pieces of any size.
type mendWriter struct {
	w    io.Writer
	m    mender
	buf  []byte
	pass bool // not what we know: everything as it is
}

func (w *mendWriter) Write(p []byte) (int, error) {
	if w.pass {
		return w.w.Write(p)
	}
	n := len(p)
	w.buf = append(w.buf, p...)
	for len(w.buf) >= 8 {
		size := int(binary.BigEndian.Uint32(w.buf))
		if size < 8 || size > maxMP4Box {
			w.pass = true
			return n, w.flush()
		}
		if len(w.buf) < size {
			break
		}
		var whole []byte
		if len(w.buf) == size {
			whole, w.buf = w.buf, nil
		} else {
			whole = bytes.Clone(w.buf[:size])
			w.buf = append(w.buf[:0], w.buf[size:]...)
		}
		if err := w.send(w.m.box(whole)); err != nil {
			return 0, err
		}
	}
	return n, nil
}

func (w *mendWriter) send(pieces [][]byte) error {
	for _, b := range pieces {
		if _, err := w.w.Write(b); err != nil {
			return err
		}
	}
	return nil
}

// flush writes what waited, when the stream has ended.
func (w *mendWriter) flush() error {
	err := w.send(w.m.flush())
	if err == nil && len(w.buf) > 0 {
		_, err = w.w.Write(w.buf)
	}
	w.buf = nil
	return err
}
