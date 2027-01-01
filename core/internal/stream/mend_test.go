package stream

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"slices"
	"testing"
)

func unhex(s string) []byte { b, _ := hex.DecodeString(s); return b }

var (
	madeUp  = unhex("6742000af841a2") // go2rtc's, for a camera that sent none
	realSPS = unhex("67640032ac2c6a8090028e9b80808081")
	realPPS = unhex("68ee31b21b")
)

func u32(v uint32) []byte { return binary.BigEndian.AppendUint32(nil, v) }

func units(us ...[]byte) []byte {
	var out []byte
	for _, u := range us {
		out = append(append(out, u32(uint32(len(u)))...), u...)
	}
	return out
}

func testInit(sps, pps []byte) []byte {
	conf := slices.Concat([]byte{1, sps[1], sps[2], sps[3], 0xff, 0xe1, 0, byte(len(sps))}, sps, []byte{1, 0, byte(len(pps))}, pps)
	avc1 := wrap("avc1", make([]byte, 78), wrap("avcC", conf), wrap("pasp", make([]byte, 8)))
	stbl := wrap("stbl", wrap("stsd", make([]byte, 8), avc1), wrap("stts", make([]byte, 8)))
	tkhd := make([]byte, 84)
	tkhd[15] = 1
	video := wrap("trak", wrap("tkhd", tkhd), wrap("mdia", wrap("hdlr", make([]byte, 24)), wrap("minf", wrap("vmhd", make([]byte, 12)), stbl)))
	return append(wrap("ftyp", []byte("iso5")), wrap("moov", wrap("mvhd", make([]byte, 100)), video, wrap("mvex", make([]byte, 8)))...)
}

func testFrag(track uint32, data []byte) []byte {
	tfhd := wrap("tfhd", u32(0x020038), u32(track), u32(6000), u32(uint32(len(data))), u32(0))
	return append(wrap("moof", wrap("mfhd", make([]byte, 8)), wrap("traf", tfhd)), wrap("mdat", data)...)
}

func mendAll(t *testing.T, chunk int, stream []byte) ([]byte, bool) {
	t.Helper()
	var out bytes.Buffer
	w := &mendWriter{w: &out}
	for c := range slices.Chunk(stream, chunk) {
		if n, err := w.Write(c); err != nil || n != len(c) {
			t.Fatal(n, err)
		}
	}
	if err := w.flush(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes(), w.m.found.Load()
}

func TestMend(t *testing.T) {
	s1, s2, s3 := []byte("\x65slice one"), []byte("\x65slice two"), []byte("\x65slice three")
	glue4, glue3 := []byte{0, 0, 0, 1}, []byte{0, 0, 1}
	sound := testFrag(2, []byte("sound \x00\x00\x01\x65 is not video"))
	in := slices.Concat(testInit(madeUp, realPPS), sound,
		testFrag(1, units(realSPS, realPPS, slices.Concat(s1, glue4, s2, glue3, s3))),
		sound, testFrag(1, units(slices.Concat(s1, glue4, s2))))
	want := slices.Concat(sound, testFrag(1, units(realSPS, realPPS, s1, s2, s3)), sound, testFrag(1, units(s1, s2)))
	for _, chunk := range []int{1, 7, 100, len(in)} {
		out, found := mendAll(t, chunk, in)
		if !found || !bytes.HasSuffix(out, want) {
			t.Fatalf("chunk %d: found %v\n%q\nwant the end\n%q", chunk, found, out, want)
		}
		head := out[:len(out)-len(want)]
		moov, ok := child(head, "moov")
		if !ok || h264Track(moov) != 1 || bytes.Contains(head, madeUp) || !bytes.Contains(head, realSPS) {
			t.Fatalf("init %q", head)
		}
		for _, x := range boxes(moov.body()) {
			if x.typ != "trak" {
				continue
			}
			avc1 := inTrak(x)[4].body()
			if w, h := binary.BigEndian.Uint16(avc1[24:]), binary.BigEndian.Uint16(avc1[26:]); w != 2304 || h != 1296 {
				t.Fatalf("size %dx%d", w, h)
			}
		}
	}
}

func TestMendLeavesGoodAlone(t *testing.T) {
	slice := []byte("\x65a slice")
	for name, in := range map[string][]byte{
		"good":       slices.Concat(testInit(realSPS, realPPS), testFrag(1, units(realSPS, realPPS, slice)), testFrag(1, units(slice))),
		"no params":  slices.Concat(testInit(madeUp, realPPS), testFrag(1, units(slice))),
		"cut short":  slices.Concat(testInit(realSPS, realPPS), testFrag(1, units(slice))[:40]),
		"init only":  testInit(realSPS, realPPS),
		"not mp4":    []byte("this is no video at all, just some text"),
		"bad unit":   slices.Concat(testInit(realSPS, realPPS), testFrag(1, []byte("\x00\x00\xff\xff\x00\x00\x01\x65"))),
		"other kind": slices.Concat(wrap("moov", wrap("trak", wrap("mdia", make([]byte, 8)))), testFrag(1, units([]byte("x\x00\x00\x01\x65y")))),
	} {
		if out, found := mendAll(t, 9, in); found || !bytes.Equal(out, in) {
			t.Errorf("%s: found %v, %q became %q", name, found, in, out)
		}
	}
}

// A camera that declares a good SPS and then sends an unreadable one with every
// picture: the good one stays, and nothing takes its place.
func TestMendKeepsGoodParameters(t *testing.T) {
	broken := append([]byte{0x67, 0x03}, realSPS[2:]...)
	key, next := []byte("\x65a picture"), []byte("\x41the next")
	in := slices.Concat(testInit(realSPS, realPPS), testFrag(1, units(broken, realPPS, key)), testFrag(1, units(next)), testFrag(1, units(broken, realPPS, key)))
	want := slices.Concat(testInit(realSPS, realPPS), testFrag(1, units(key)), testFrag(1, units(next)), testFrag(1, units(key)))
	if out, found := mendAll(t, 9, in); !found || !bytes.Equal(out, want) {
		t.Fatalf("found %v\n%q\nwant\n%q", found, out, want)
	}
	// Without a good one nothing is made up, and the ffmpeg repair gets its turn.
	in = slices.Concat(testInit(madeUp, realPPS), testFrag(1, units(broken, realPPS, key)))
	if out, found := mendAll(t, 9, in); found || !bytes.Equal(out, in) {
		t.Fatalf("no good parameters: found %v, %q", found, out)
	}
}

func TestMendQueueIsBounded(t *testing.T) {
	in := testInit(madeUp, realPPS)
	for range 3 * mendQueue {
		in = append(in, testFrag(2, []byte("sound"))...)
	}
	var out bytes.Buffer
	w := &mendWriter{w: &out}
	_, _ = w.Write(in)
	if out.Len() < len(in)/2 {
		t.Fatal("sound waits for pictures that never come")
	}
}

func TestRepairPack(t *testing.T) {
	ctx := context.Background()
	tc := &Transcoder{ffmpeg: "none", encoder: []string{"x"}, slots: make(chan struct{}, 1)}
	bad := slices.Concat(testFrag(1, units(realSPS, realPPS, []byte("\x65one\x00\x00\x00\x01\x65two"))))
	s, err := tc.Open(ctx, RepairPack, func(context.Context, string) (MSEStream, error) {
		return &fileSource{mime: `video/mp4; codecs="avc1.640029"`, msgs: [][]byte{testInit(madeUp, realPPS), bad}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	init, err := s.Next(ctx)
	if err != nil || !bytes.Contains(init, realSPS) || bytes.Contains(init, []byte("moof")) {
		t.Fatalf("init %q, %v", init, err)
	}
	if frag, err := s.Next(ctx); err != nil || !bytes.HasPrefix(frag[4:], []byte("moof")) || bytes.Contains(frag, startCode[:3]) && bytes.Contains(frag, []byte("\x00\x00\x01\x65")) {
		t.Fatalf("fragment %q, %v", frag, err)
	}
	if _, err := s.Next(ctx); err != io.EOF {
		t.Fatal(err)
	}
}

// VNVR_TEST_MEND=in.mp4,out.mp4 puts right a real recording of a stream.
func TestMendFile(t *testing.T) {
	in, out, ok := bytes.Cut([]byte(os.Getenv("VNVR_TEST_MEND")), []byte(","))
	if !ok {
		t.Skip("set VNVR_TEST_MEND")
	}
	raw, err := os.ReadFile(string(in))
	if err != nil {
		t.Fatal(err)
	}
	b, found := mendAll(t, 32<<10, raw)
	t.Logf("found %v, %d bytes became %d", found, len(raw), len(b))
	if err := os.WriteFile(string(out), b, 0o600); err != nil {
		t.Fatal(err)
	}
}
