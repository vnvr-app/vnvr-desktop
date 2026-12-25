package stream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestVideoBytes(t *testing.T) {
	for _, c := range []struct {
		raw  string
		n    int64
		used bool
	}{
		{`{"producers":[{"receivers":[{"codec":{"codec_type":"video"},"bytes":10},{"codec":{"codec_type":"audio"},"bytes":99}]}],"consumers":[{}]}`, 10, true},
		{`{"producers":[{"receivers":[{"codec":{"codec_type":"video"},"bytes":10}]}],"consumers":[]}`, 0, false},
		{`{"producers":[{"url":"rtsp://x"}],"consumers":[{}]}`, 0, false},
		{`null`, 0, false},
	} {
		if n, used := videoBytes(json.RawMessage(c.raw)); n != c.n || used != c.used {
			t.Errorf("%s = %d %v", c.raw, n, used)
		}
	}
}

func TestStallState(t *testing.T) {
	t0 := time.Now()
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	var st stallState
	for i := range 30 { // flowing
		if st.next(int64(i+1)*1000, at(i), 8*time.Second) {
			t.Fatal("flowing video is not a stall")
		}
	}
	tries := []int{}
	for i := 30; i < 150; i++ {
		if st.next(30000*boolInt(len(tries) == 0), at(i), 8*time.Second) {
			tries = append(tries, i)
		}
	}
	// 8 s after the last byte (29 s), then 16, 32 and 64 s apart.
	if len(tries) < 3 || tries[0] != 37 || tries[1] != 53 || tries[2] != 85 {
		t.Errorf("tries at %v", tries)
	}
	wait := st.wait
	st.next(5, at(200), 8*time.Second)
	st.next(9, at(201), 8*time.Second)
	if st.wait != wait {
		t.Error("a second of video must not forget the earlier tries")
	}
	for i := 202; i <= 240; i++ {
		st.next(int64(i), at(i), 8*time.Second)
	}
	if st.next(240, at(247), 8*time.Second) || !st.next(240, at(248), 8*time.Second) {
		t.Error("once video flowed for a while, the next stall must be noticed quickly")
	}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// A camera whose first connection goes silent (still open) after a second;
// later ones work, like the recorder after its camera dropped off.
func TestStalledStreamIsReplaced(t *testing.T) {
	bin := realBinary(t)
	b, err := os.ReadFile(filepath.Join("testdata", "testsrc.h264"))
	if err != nil {
		t.Fatal(err)
	}
	var conns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first := conns.Add(1) == 1
		w.Header().Set("Content-Type", "application/octet-stream")
		for i := 0; ; i++ {
			if first && i >= 3 {
				<-r.Context().Done()
				return
			}
			if _, err := w.Write(b); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(300 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()
	s := NewSidecar(Options{Binary: bin, Dir: t.TempDir()})
	replaced := make(chan string, 4)
	s.WatchStalls(func(n string) bool { return n == "cam" }, func(n string) { replaced <- n })
	s.stall.after, s.stall.poll = 1500*time.Millisecond, 200*time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if err := s.Ensure(ctx, "cam", srv.URL+"/x.h264"); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := s.Record(ctx, "cam", &out); !errors.Is(err, ErrStalled) {
		t.Fatalf("the reader of a dead stream got %v, want ErrStalled", err)
	}
	select {
	case n := <-replaced:
		if n != "cam" {
			t.Errorf("replaced %q", n)
		}
	case <-time.After(5 * time.Second):
		t.Error("nobody was told")
	}
	// Reading again gets the new connection, and it keeps going.
	rctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	out.Reset()
	if n, err := s.Record(rctx, "cam", &out); err != nil || n < 20_000 {
		t.Errorf("after replacing: %d bytes, %v", n, err)
	}
	if c := conns.Load(); c < 2 {
		t.Errorf("%d connections to the camera", c)
	}
}
