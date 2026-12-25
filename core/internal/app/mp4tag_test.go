package app

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func box(typ string, body []byte) []byte {
	b := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(b, uint32(8+len(body)))
	copy(b[4:], typ)
	return append(b, body...)
}

func TestTagFixer(t *testing.T) {
	ftyp := box("ftyp", []byte("iso5\x00\x00\x02\x00"))
	moov := box("moov", box("trak", box("stsd", []byte("\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x10hev1rest"))))
	frag := box("mdat", []byte("hev1 must stay in media data"))
	in := append(append(append([]byte{}, ftyp...), moov...), frag...)

	var out bytes.Buffer
	f := &tagFixer{w: &out}
	// Feed in small pieces, as from a network stream.
	for i := 0; i < len(in); i += 5 {
		j := min(i+5, len(in))
		if n, err := f.Write(in[i:j]); err != nil || n != j-i {
			t.Fatal(n, err)
		}
	}
	if err := f.Flush(); err != nil {
		t.Fatal(err)
	}
	got := out.Bytes()
	if len(got) != len(in) || !bytes.Contains(got, []byte("hvc1rest")) || bytes.Contains(got[:len(ftyp)+len(moov)], []byte("hev1")) {
		t.Fatalf("header not fixed: %q", got)
	}
	if !bytes.HasSuffix(got, frag) {
		t.Fatal("media data changed")
	}
}

func TestTagFixerFlushWithoutMoov(t *testing.T) {
	var out bytes.Buffer
	f := &tagFixer{w: &out}
	f.Write([]byte("\x00\x00\x00\x10ftyp"))
	f.Flush()
	if out.Len() != 8 {
		t.Fatal(out.Len())
	}
}
