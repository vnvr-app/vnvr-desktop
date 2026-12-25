package dc

import (
	"bytes"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

type msgs struct{ list [][]byte }

func (m *msgs) Write(p []byte) (int, error) {
	m.list = append(m.list, append([]byte(nil), p...))
	return len(p), nil
}

func TestFragmentRoundTrip(t *testing.T) {
	for _, n := range []int{0, 1, proto.MediaChunk, proto.MediaChunk + 1, 3*proto.MediaChunk + 7} {
		frag := bytes.Repeat([]byte{7}, n)
		var w msgs
		if err := WriteFragment(&w, frag); err != nil {
			t.Fatal(err)
		}
		var a Assembler
		var got []byte
		for i, m := range w.list {
			if len(m) > proto.MediaChunk+1 {
				t.Fatalf("message %d too big", i)
			}
			f, _, err := a.Add(m)
			if err != nil {
				t.Fatal(err)
			}
			if f != nil {
				if i != len(w.list)-1 {
					t.Fatal("fragment ended early")
				}
				got = f
			}
		}
		if !bytes.Equal(got, frag) && !(n == 0 && got != nil && len(got) == 0) {
			t.Fatalf("n=%d: got %d bytes", n, len(got))
		}
	}
	var a Assembler
	if _, mime, _ := a.Add([]byte("mvideo/mp4")); mime != "video/mp4" {
		t.Fatal("mime")
	}
	if _, _, err := a.Add([]byte("xboom")); err == nil || err.Error() != "boom" {
		t.Fatal("error message")
	}
}
