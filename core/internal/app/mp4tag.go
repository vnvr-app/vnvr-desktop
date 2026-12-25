package app

import (
	"bytes"
	"encoding/binary"
	"io"
)

// tagFixer rewrites the video sample entry of an MP4's moov box from hev1 to
// hvc1 (and avc3 to avc1) as the file is written. go2rtc tags HEVC as hev1,
// which QuickTime and AVFoundation refuse to play; with the parameter sets
// also in the hvcC box, hvc1 is valid and plays everywhere.
type tagFixer struct {
	w    io.Writer
	buf  []byte
	done bool
}

const maxHeader = 4 << 20

func (f *tagFixer) Write(p []byte) (int, error) {
	if f.done {
		return f.w.Write(p)
	}
	f.buf = append(f.buf, p...)
	end, ok := moovEnd(f.buf)
	if !ok && len(f.buf) < maxHeader {
		return len(p), nil
	}
	if ok {
		moov := f.buf[:end]
		for _, r := range [][2]string{{"hev1", "hvc1"}, {"avc3", "avc1"}} {
			if i := bytes.Index(moov, []byte(r[0])); i >= 0 {
				copy(moov[i:], r[1])
			}
		}
	}
	f.done = true
	b := f.buf
	f.buf = nil
	if _, err := f.w.Write(b); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush writes what is still buffered (a stream that ended before its moov).
func (f *tagFixer) Flush() error {
	if f.done || len(f.buf) == 0 {
		return nil
	}
	f.done = true
	_, err := f.w.Write(f.buf)
	f.buf = nil
	return err
}

// moovEnd walks top-level boxes and returns the end offset of a complete moov.
func moovEnd(b []byte) (int, bool) {
	off := 0
	for off+8 <= len(b) {
		size := int(binary.BigEndian.Uint32(b[off:]))
		typ := string(b[off+4 : off+8])
		if size < 8 || off+size > len(b) {
			return 0, false
		}
		off += size
		if typ == "moov" {
			return off, true
		}
	}
	return 0, false
}
