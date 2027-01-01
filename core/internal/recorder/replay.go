package recorder

// Replaying the files recorded on this computer as one stream, for viewers
// that cannot open the files themselves: a phone or another computer that
// reaches this one through the Hub. The files are fragmented MP4 already, so
// nothing is converted: fragments are read from the disk (or the NAS) and sent
// at the speed they were recorded.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	// replayGap is the most missing time played over without a stop; after a
	// longer gap the stream ends, so the viewer's clock stays right.
	replayGap = 2 * time.Second
	// replayAhead is how much is sent before its time, to start at once.
	replayAhead = 700 * time.Millisecond
	// seekBack is how far before the asked time keyframes are looked for.
	seekBack = 12 * time.Second
	// seekStep: the binary search stops when this few bytes are left.
	seekStep = 2 << 20
	// growWait is how long the end of a file still being written may take to grow.
	growWait = 20 * time.Second
	growPoll = 250 * time.Millisecond
)

var (
	// ErrNoRecording: nothing was recorded on this computer at that time.
	ErrNoRecording = errors.New("no recording on this computer at this time")
	// ErrReplayCodec: the viewer cannot play what was recorded.
	ErrReplayCodec = errors.New("the viewer cannot play this recording's codec")
	errReplayEnd   = errors.New("the recording ends here")
	errNoNext      = errors.New("no file follows yet")
	errNotMP4      = errors.New("not a VNVR recording")
)

// Replay is one viewer's stream. It is not safe for concurrent use.
type Replay struct {
	m       *Manager
	device  string
	channel int
	speed   int
	mime    string
	init    []byte // as sent; nil once sent
	raw     []byte // the first file's init, to compare the next file's

	file *replayFile
	rec  store.Recording
	next []byte // the fragment found by the seek

	video  uint32
	scales map[uint32]uint32 // ticks per second of recorded time
	shift  map[uint32]uint64 // added to each track's times in this file
	end    time.Duration     // where the video sent so far ends, in recorded time
	step   time.Duration     // between the last two video fragments
	begun  time.Time
	first  time.Duration
	paced  bool
}

// Replay opens the recording of a channel at start. codecs is what the viewer
// can play ("" for anything); speed is 1, 2, 4 or 8, and above 1 there is no
// sound.
func (m *Manager) Replay(ctx context.Context, deviceID string, channel int, start time.Time, speed int, codecs string) (*Replay, error) {
	if speed < 1 {
		speed = 1
	}
	rec, err := m.recordingAt(ctx, deviceID, channel, start)
	if err != nil {
		return nil, err
	}
	r := &Replay{m: m, device: deviceID, channel: channel, speed: speed}
	if err := r.openFile(ctx, rec); err != nil {
		return nil, err
	}
	f := r.file
	r.raw, r.video, r.scales = f.init, f.video, f.scales
	r.shift = map[uint32]uint64{}
	if r.mime, err = replayMime(f.init, codecs, speed > 1); err != nil {
		r.Close()
		return nil, err
	}
	if r.init, err = replayInit(f.init, f.video, speed); err != nil {
		r.Close()
		return nil, err
	}
	at := max(start.Sub(rec.Start), 0)
	if err := limited(ioWait, func() (err error) { r.next, err = f.seek(at, rec.End.Sub(rec.Start)); return err }); err != nil {
		r.Close()
		if errors.Is(err, io.EOF) {
			err = ErrNoRecording
		}
		return nil, err
	}
	return r, nil
}

// recordingAt is the file being played at a moment, or the next one that
// starts within replayGap.
func (m *Manager) recordingAt(ctx context.Context, deviceID string, channel int, at time.Time) (store.Recording, error) {
	recs, err := m.o.Store.ListRecordings(ctx, store.RecordingQuery{DeviceID: deviceID, Channel: channel, From: at, To: at.Add(replayGap), OldestFirst: true, Limit: 1})
	if err != nil {
		return store.Recording{}, err
	}
	if len(recs) == 0 {
		return store.Recording{}, ErrNoRecording
	}
	return recs[0], nil
}

func (r *Replay) openFile(ctx context.Context, rec store.Recording) error {
	if !r.m.Reachable(ctx, rec.Path) {
		return ErrOffline
	}
	got := make(chan *replayFile, 1)
	err := limited(ioWait, func() error {
		f, err := openReplayFile(rec.Path)
		if err == nil {
			got <- f
		}
		return err
	})
	if err != nil {
		if errors.Is(err, ErrOffline) {
			// It may still open: close it then.
			go func() {
				select {
				case f := <-got:
					f.f.Close()
				case <-time.After(5 * time.Minute):
				}
			}()
		}
		if errors.Is(err, os.ErrNotExist) {
			return ErrNoRecording
		}
		return err
	}
	r.file, r.rec = <-got, rec
	return nil
}

// Mime is the MSE mime type.
func (r *Replay) Mime() string { return r.mime }

// Close closes the file.
func (r *Replay) Close() {
	if r.file != nil {
		f := r.file.f
		r.file = nil
		go f.Close() // a folder that does not answer must not hold the caller
	}
}

// Next returns the init segment first and then each fragment when it is due.
func (r *Replay) Next(ctx context.Context) ([]byte, error) {
	if r.init != nil {
		b := r.init
		r.init = nil
		return b, nil
	}
	for {
		frag, err := r.read(ctx)
		if err != nil {
			return nil, err
		}
		track, ticks, ok := fragTime(frag)
		scale := r.scales[track]
		if !ok || scale == 0 || (r.speed > 1 && track != r.video) {
			continue
		}
		ticks += r.shift[track]
		setFragTime(frag, ticks)
		at := ticksTime(ticks, scale)
		if track == r.video {
			if !r.paced {
				r.paced, r.begun, r.first = true, time.Now(), at
			} else if at > r.end {
				r.step = min(at-r.end, time.Second)
			}
			r.end = max(r.end, at)
		} else if !r.paced {
			continue // sound from before the first picture
		}
		due := r.begun.Add((at-r.first)/time.Duration(r.speed) - replayAhead)
		if d := time.Until(due); d > 0 {
			t := time.NewTimer(d)
			select {
			case <-ctx.Done():
				t.Stop()
				return nil, ctx.Err()
			case <-t.C:
			}
		}
		return frag, nil
	}
}

// read returns the next fragment, from the next file when this one ends.
func (r *Replay) read(ctx context.Context) ([]byte, error) {
	if b := r.next; b != nil {
		r.next = nil
		return b, nil
	}
	var stuck time.Time
	closed := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if r.file == nil {
			return nil, errReplayEnd
		}
		var frag []byte
		f := r.file
		err := limited(ioWait, func() error {
			b, err := f.fragment()
			if err == nil {
				frag = b
			}
			return err
		})
		if err == nil {
			return frag, nil
		}
		if errors.Is(err, ErrOffline) {
			r.file = nil // the call that hangs still reads from it
			go f.f.Close()
			return nil, err
		}
		if !errors.Is(err, io.EOF) {
			return nil, err
		}
		r.m.mu.Lock()
		growing := r.m.open[r.rec.ID]
		r.m.mu.Unlock()
		if growing {
			if stuck.IsZero() {
				stuck = time.Now()
			}
			if time.Since(stuck) > growWait {
				return nil, errReplayEnd
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(growPoll):
			}
			continue
		}
		if !closed { // its last fragments may have come after the read
			closed = true
			continue
		}
		closed = false
		if err := r.nextFile(ctx); err != nil {
			return nil, err
		}
	}
}

// nextFile goes on with the file that follows without a gap. Another picture
// size or codec needs a new player, so the stream ends there too.
func (r *Replay) nextFile(ctx context.Context) error {
	for tries := 0; ; tries++ {
		err := r.follow(ctx)
		// The recorder has just closed the file: the next one is on its way.
		if !errors.Is(err, errNoNext) {
			return err
		}
		if tries >= 12 || r.m.o.Now().Sub(r.rec.End) > replayGap+growPoll*12 {
			return errReplayEnd
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(growPoll):
		}
	}
}

func (r *Replay) follow(ctx context.Context) error {
	cur, err := r.m.o.Store.GetRecording(ctx, r.rec.ID)
	if err != nil { // deleted meanwhile
		cur = r.rec
	}
	r.rec.End = cur.End
	recs, err := r.m.o.Store.ListRecordings(ctx, store.RecordingQuery{DeviceID: r.device, Channel: r.channel,
		From: cur.Start, To: cur.End.Add(replayGap), OldestFirst: true, Limit: 20})
	if err != nil {
		return err
	}
	for _, x := range recs {
		if x.ID == cur.ID || !x.Start.After(cur.Start) || x.Start.Before(cur.End.Add(-replayGap)) {
			continue
		}
		r.Close()
		if err := r.openFile(ctx, x); err != nil {
			return err
		}
		if !bytes.Equal(r.file.init, r.raw) {
			return errReplayEnd
		}
		// Every file starts at zero.
		from := r.end + r.step
		for id, scale := range r.scales {
			r.shift[id] = timeTicks(from, scale)
		}
		return nil
	}
	return errNoNext
}

func ticksTime(t uint64, scale uint32) time.Duration {
	s := uint64(scale)
	return time.Duration(t/s)*time.Second + time.Duration(t%s*uint64(time.Second)/s)
}

func timeTicks(d time.Duration, scale uint32) uint64 {
	s := uint64(scale)
	return uint64(d/time.Second)*s + uint64(d%time.Second)*s/uint64(time.Second)
}

// ---- one file ----

type replayFile struct {
	f      *os.File
	init   []byte
	video  uint32
	scales map[uint32]uint32
	off    int64 // where the next fragment starts
}

func openReplayFile(path string) (*replayFile, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	r := &replayFile{f: f}
	for {
		typ, box, err := r.box(r.off, "ftyp", "moov")
		if err != nil {
			f.Close()
			if errors.Is(err, io.EOF) {
				err = errNotMP4
			}
			return nil, err
		}
		if box == nil {
			f.Close()
			return nil, errNotMP4
		}
		r.init = append(r.init, box...)
		r.off += int64(len(box))
		if typ == "moov" {
			r.video, r.scales = videoTrack(box), trackScales(box)
			break
		}
	}
	if r.video == 0 || r.scales[r.video] == 0 {
		f.Close()
		return nil, errNotMP4
	}
	return r, nil
}

// box reads the whole box at off when it is of one of the types; else only
// its type. A box not written completely yet is io.EOF.
func (r *replayFile) box(off int64, types ...string) (string, []byte, error) {
	var h [8]byte
	if _, err := r.f.ReadAt(h[:], off); err != nil {
		return "", nil, eof(err)
	}
	size := int64(binary.BigEndian.Uint32(h[:]))
	typ := string(h[4:])
	if size < 8 || size > maxBox {
		return typ, nil, errNotMP4
	}
	for _, t := range types {
		if t == typ {
			b := make([]byte, size)
			_, err := r.f.ReadAt(b, off)
			return typ, b, eof(err)
		}
	}
	return typ, nil, nil
}

func eof(err error) error {
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return io.EOF
	}
	return err
}

// fragment reads the moof and mdat at off and moves past them.
func (r *replayFile) fragment() ([]byte, error) {
	_, moof, err := r.box(r.off, "moof")
	if err != nil {
		return nil, err
	}
	if moof == nil {
		return nil, errNotMP4
	}
	_, mdat, err := r.box(r.off+int64(len(moof)), "mdat")
	if err != nil {
		return nil, err
	}
	if mdat == nil {
		return nil, errNotMP4
	}
	r.off += int64(len(moof) + len(mdat))
	return append(moof, mdat...), nil
}

// seek moves to the last video keyframe at or before at and returns its
// fragment; without one, the first after it. A file of ten minutes is hundreds
// of megabytes, maybe on a NAS: a binary search finds the place, and only the
// seconds before it are read.
func (r *replayFile) seek(at, length time.Duration) ([]byte, error) {
	fi, err := r.f.Stat()
	if err != nil {
		return nil, err
	}
	lo, hi := r.off, fi.Size()
	for want := at - seekBack; want > 0 && length > seekBack && hi-lo > seekStep; {
		mid := lo + (hi-lo)/2
		off, t, ok := r.moofAfter(mid, hi)
		if !ok || t > want {
			hi = mid
			continue
		}
		lo = off
	}
	r.off = lo
	var key []byte
	after := int64(0)
	for {
		frag, err := r.fragment()
		if err != nil {
			if key != nil && errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		track, ticks, ok := fragTime(frag)
		if !ok || track != r.video || !FragmentKeyframe(frag, r.video) {
			if ok && track == r.video && key != nil && ticksTime(ticks, r.scales[track]) > at {
				break
			}
			continue
		}
		if key != nil && ticksTime(ticks, r.scales[track]) > at {
			break
		}
		key, after = frag, r.off
	}
	r.off = after
	return key, nil
}

// moofAfter finds the first fragment that starts in [from, to), and its time.
func (r *replayFile) moofAfter(from, to int64) (int64, time.Duration, bool) {
	buf := make([]byte, 256<<10)
	const keep = 128 // the part of a moof that is looked at, at least its tfdt
	for off := from; off < to; {
		n, err := r.f.ReadAt(buf, off)
		b := buf[:n]
		for i := 0; ; {
			k := bytes.Index(b[i:], []byte("moof"))
			if k < 0 {
				break
			}
			i += k + 4
			s := i - 8
			// A moof starts with its mfhd: 16 bytes.
			if s < 0 || s+keep > len(b) || binary.BigEndian.Uint32(b[s+8:]) != 16 || string(b[s+12:s+16]) != "mfhd" {
				continue
			}
			at := off + int64(s)
			if at >= to {
				return 0, 0, false
			}
			_, moof, err := r.box(at, "moof")
			if err != nil || moof == nil {
				continue
			}
			if track, ticks, ok := fragTime(moof); ok && r.scales[track] != 0 {
				return at, ticksTime(ticks, r.scales[track]), true
			}
		}
		if err != nil || n <= keep {
			return 0, 0, false
		}
		off += int64(n - keep)
	}
	return 0, 0, false
}

// ---- boxes ----

// fragTime is the track and decode time (tfdt) of a fragment's first traf.
func fragTime(frag []byte) (track uint32, ticks uint64, ok bool) {
	eachTfdt(frag, func(id uint32, b []byte, v1 bool) bool {
		track, ok = id, true
		if v1 {
			ticks = binary.BigEndian.Uint64(b)
		} else {
			ticks = uint64(binary.BigEndian.Uint32(b))
		}
		return false
	})
	return track, ticks, ok
}

// setFragTime changes it in place.
func setFragTime(frag []byte, ticks uint64) {
	eachTfdt(frag, func(_ uint32, b []byte, v1 bool) bool {
		if v1 {
			binary.BigEndian.PutUint64(b, ticks)
		} else {
			binary.BigEndian.PutUint32(b, uint32(ticks))
		}
		return false
	})
}

func eachTfdt(frag []byte, fn func(track uint32, b []byte, v1 bool) bool) {
	children(frag, 0, len(frag), func(typ string, s, n int) bool {
		if typ != "moof" {
			return true
		}
		more := true
		children(frag, s+8, s+n, func(t2 string, s2, n2 int) bool {
			if t2 != "traf" {
				return true
			}
			var id uint32
			children(frag, s2+8, s2+n2, func(t3 string, s3, n3 int) bool {
				switch {
				case t3 == "tfhd" && n3 >= 16:
					id = binary.BigEndian.Uint32(frag[s3+12:])
				case t3 == "tfdt" && n3 >= 16:
					v1 := frag[s3+8] == 1 && n3 >= 20
					more = fn(id, frag[s3+12:s3+n3], v1)
				}
				return more
			})
			return more
		})
		return false
	})
}

// mdhdScale is where a trak keeps its timescale (0: nowhere).
func mdhdScale(moov []byte, s, n int) (at int) {
	children(moov, s+8, s+n, func(t string, s2, n2 int) bool {
		if t != "mdia" {
			return true
		}
		children(moov, s2+8, s2+n2, func(t string, s3, n3 int) bool {
			if t != "mdhd" {
				return true
			}
			if moov[s3+8] == 1 && n3 >= 32 {
				at = s3 + 28
			} else if n3 >= 24 {
				at = s3 + 20
			}
			return false
		})
		return false
	})
	return at
}

func trakID(moov []byte, s, n int) (id uint32) {
	children(moov, s+8, s+n, func(t string, s2, n2 int) bool {
		if t != "tkhd" {
			return true
		}
		if moov[s2+8] == 1 && n2 >= 32 {
			id = binary.BigEndian.Uint32(moov[s2+28:])
		} else if n2 >= 24 {
			id = binary.BigEndian.Uint32(moov[s2+20:])
		}
		return false
	})
	return id
}

func trackScales(moov []byte) map[uint32]uint32 {
	out := map[uint32]uint32{}
	children(moov, 8, len(moov), func(t string, s, n int) bool {
		if t == "trak" {
			if at := mdhdScale(moov, s, n); at != 0 {
				out[trakID(moov, s, n)] = binary.BigEndian.Uint32(moov[at:])
			}
		}
		return true
	})
	return out
}

// replayInit is init for a speed: with more ticks a second, the same times
// pass faster. Sound is left out then.
func replayInit(init []byte, video uint32, speed int) ([]byte, error) {
	if speed == 1 {
		return append([]byte(nil), init...), nil
	}
	var out []byte
	var err error
	children(init, 0, len(init), func(t string, s, n int) bool {
		if t != "moov" {
			out = append(out, init[s:s+n]...)
			return true
		}
		moov := init[s : s+n]
		nm := append([]byte(nil), moov[:8]...)
		children(moov, 8, len(moov), func(t string, s, n int) bool {
			box := append([]byte(nil), moov[s:s+n]...)
			switch t {
			case "trak":
				if trakID(box, 0, n) != video {
					return true
				}
				at := mdhdScale(box, 0, n)
				scale := uint64(binary.BigEndian.Uint32(box[at:])) * uint64(speed)
				if at == 0 || scale > 1<<31 {
					err = errNotMP4
					return false
				}
				binary.BigEndian.PutUint32(box[at:], uint32(scale))
			case "mvex":
				keep := append([]byte(nil), box[:8]...)
				children(box, 8, n, func(t string, s, n int) bool {
					if t != "trex" || n < 16 || binary.BigEndian.Uint32(box[s+12:]) == video {
						keep = append(keep, box[s:s+n]...)
					}
					return true
				})
				binary.BigEndian.PutUint32(keep, uint32(len(keep)))
				box = keep
			}
			nm = append(nm, box...)
			return true
		})
		binary.BigEndian.PutUint32(nm, uint32(len(nm)))
		out = append(out, nm...)
		return true
	})
	return out, err
}

// replayMime names the codecs of an init segment, checked against the list a
// viewer sent.
func replayMime(init []byte, codecs string, mute bool) (string, error) {
	var list []string
	switch i := bytes.Index(init, []byte("avcC")); {
	case i >= 0 && i+8 <= len(init):
		list = append(list, fmt.Sprintf("avc1.%02X%02X%02X", init[i+5], init[i+6], init[i+7]))
	case bytes.Contains(init, []byte("hvcC")):
		if codecs != "" && !strings.Contains(codecs, "hvc1") && !strings.Contains(codecs, "hev1") {
			return "", ErrReplayCodec
		}
		list = append(list, "hvc1.1.6.L153.B0") // what go2rtc says of every H.265
	default:
		return "", ErrReplayCodec
	}
	if !mute {
		for _, a := range [][2]string{{"mp4a", "mp4a.40.2"}, {"Opus", "opus"}, {"fLaC", "flac"}} {
			if bytes.Contains(init, []byte(a[0])) {
				list = append(list, a[1])
				break
			}
		}
	}
	return `video/mp4; codecs="` + strings.Join(list, ",") + `"`, nil
}
