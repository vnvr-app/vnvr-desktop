package clipfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const fixture = "../recorder/testdata/frag.mp4" // 3 s, 10 pictures a second, a keyframe each second

var zero = time.Date(2026, 12, 31, 1, 0, 0, 0, time.UTC)

func read(t *testing.T, src []Source, from, to time.Time) (*File, []byte) {
	t.Helper()
	f, err := Open(src, from, to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	b, err := io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
	if err != nil || int64(len(b)) != f.Size() {
		t.Fatal(len(b), f.Size(), err)
	}
	return f, b
}

// samples reads a made file back: every picture's bytes, through its tables.
func samples(t *testing.T, b []byte) (out [][]byte) {
	t.Helper()
	var sizes, stsc, stco []byte
	var walk func(b []byte)
	walk = func(b []byte) {
		boxes(b, func(typ string, x []byte) {
			switch typ {
			case "moov", "trak", "mdia", "minf", "stbl":
				walk(x[8:])
			case "stsz":
				sizes = x[20:]
			case "stsc":
				stsc = x[16:]
			case "stco":
				stco = x[16:]
			}
		})
	}
	walk(b)
	n := 0
	for c := 0; c*4 < len(stco); c++ {
		per := uint32(0)
		for i := 0; i < len(stsc); i += 12 {
			if u32(stsc[i:]) <= uint32(c+1) {
				per = u32(stsc[i+4:])
			}
		}
		at := u32(stco[c*4:])
		for range per {
			size := binary.BigEndian.Uint32(sizes[n*4:])
			out = append(out, b[at:at+size])
			at += size
			n++
		}
	}
	return out
}

func TestWholeRecording(t *testing.T) {
	src := []Source{{fixture, zero}}
	f, b := read(t, src, time.Time{}, time.Time{})
	if f.Start != zero || f.End.Sub(zero) != 3*time.Second {
		t.Fatal(f.Start, f.End)
	}
	got := samples(t, b)
	if len(got) != 30 {
		t.Fatal(len(got), "pictures")
	}
	raw, _ := os.ReadFile(fixture)
	at := 0
	for i, s := range got {
		j := bytes.Index(raw[at:], s)
		if j < 0 {
			t.Fatal("picture", i, "differs")
		}
		at += j + len(s)
	}
	// The same bytes each time, in whatever pieces they are read.
	g, err := Open(src, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	for off := 0; off < len(b); off += 333 {
		p := make([]byte, min(333, len(b)-off))
		if _, err := g.ReadAt(p, int64(off)); err != nil || !bytes.Equal(p, b[off:off+len(p)]) {
			t.Fatal("at", off, err)
		}
	}
	if _, err := g.ReadAt(make([]byte, 1), f.Size()); err != io.EOF {
		t.Fatal(err)
	}
}

func TestPartsAndJoins(t *testing.T) {
	two := []Source{{fixture, zero}, {fixture, zero.Add(3500 * time.Millisecond)}}
	for _, x := range []struct {
		from, to   time.Duration
		start, end time.Duration
		pictures   int
	}{
		{1500 * time.Millisecond, 2200 * time.Millisecond, time.Second, 2200 * time.Millisecond, 12}, // back to the keyframe
		{2 * time.Second, 5 * time.Second, 2 * time.Second, 5 * time.Second, 25},                     // over two files
		{-time.Minute, time.Second, 0, time.Second, 10},                                              // recording began late
	} {
		f, b := read(t, two, zero.Add(x.from), zero.Add(x.to))
		if f.Start.Sub(zero) != x.start || f.End.Sub(zero).Round(100*time.Millisecond) != x.end || len(samples(t, b)) != x.pictures {
			t.Errorf("%v-%v: %v-%v, %d pictures", x.from, x.to, f.Start.Sub(zero), f.End.Sub(zero), len(samples(t, b)))
		}
	}
	if _, err := Open(two[:1], zero.Add(-time.Hour), zero.Add(-time.Minute)); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
	if _, err := Open(nil, zero, zero); !errors.Is(err, ErrEmpty) {
		t.Fatal(err)
	}
}

func TestCutOffAndDamagedFiles(t *testing.T) {
	raw, _ := os.ReadFile(fixture)
	p := filepath.Join(t.TempDir(), "x.mp4")
	opened := 0
	for n := 0; n <= len(raw); n += 97 {
		if err := os.WriteFile(p, raw[:n], 0o600); err != nil {
			t.Fatal(err)
		}
		if f, err := Open([]Source{{p, zero}}, time.Time{}, time.Time{}); err == nil {
			if _, err := io.Copy(io.Discard, io.NewSectionReader(f, 0, f.Size())); err != nil {
				t.Fatal(n, err)
			}
			f.Close()
			opened++
		}
	}
	if opened < 10 {
		t.Fatal("a recording cut off by a power failure did not open")
	}
	// Broken bytes may be refused but never crash.
	for i := 0; i < len(raw); i += 7 {
		bad := bytes.Clone(raw)
		bad[i] ^= 0xff
		if err := os.WriteFile(p, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if f, err := Open([]Source{{p, zero}}, time.Time{}, time.Time{}); err == nil {
			_, _ = io.Copy(io.Discard, io.LimitReader(io.NewSectionReader(f, 0, f.Size()), 1<<20))
			f.Close()
		}
	}
}
