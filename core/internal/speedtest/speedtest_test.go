package speedtest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

// A local stand-in for the Cloudflare endpoints.
func fakeServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/cdn-cgi/trace", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ip=203.0.113.7\ncolo=SGN\nloc=VN\n")
	})
	mux.HandleFunc("/__down", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
		w.Header().Set("Server-Timing", "cfSpeedEdge;dur=1")
		buf := make([]byte, 32<<10)
		for n > 0 {
			k := min(n, len(buf))
			if _, err := w.Write(buf[:k]); err != nil {
				return
			}
			n -= k
		}
	})
	mux.HandleFunc("/__up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func TestRun(t *testing.T) {
	s := fakeServer(t)
	var phases []string
	tr := &Tester{Base: s.URL, Phase: 2 * time.Second}
	r, err := tr.Run(context.Background(), func(p Progress) {
		if len(phases) == 0 || phases[len(phases)-1] != p.Phase {
			phases = append(phases, p.Phase)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.DownMbps <= 0 || r.UpMbps <= 0 || r.PingMs <= 0 || r.Bytes <= 0 {
		t.Fatalf("result %+v", r)
	}
	if r.Server == nil || r.Server.PublicIP != "203.0.113.7" || r.Server.City != "Ho Chi Minh City" {
		t.Fatalf("server %+v", r.Server)
	}
	if len(phases) != 3 || phases[0] != "ping" || phases[2] != "upload" {
		t.Fatalf("phases %v", phases)
	}
}

func TestOfflineAndCancel(t *testing.T) {
	tr := &Tester{Base: "http://127.0.0.1:1"}
	if _, err := tr.Run(context.Background(), nil); err != ErrOffline {
		t.Fatalf("offline: %v", err)
	}
	s := fakeServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	tr = &Tester{Base: s.URL, Phase: 5 * time.Second}
	go func() { time.Sleep(300 * time.Millisecond); cancel() }()
	if _, err := tr.Run(ctx, nil); err != ErrCancelled {
		t.Fatalf("cancel: %v", err)
	}
}

func TestMath(t *testing.T) {
	if Median([]float64{3, 1, 2}) != 2 || Median([]float64{1, 2, 3, 4}) != 2.5 {
		t.Fatal("median")
	}
	if Jitter([]float64{10, 20, 10}) != 10 {
		t.Fatal("jitter")
	}
	if ServerMs("cfSpeedEdge;dur=3, cfSpeedWorker;dur=16.5") != 16.5 {
		t.Fatal("server ms")
	}
	if Mbps(1_250_000, time.Second) != 10 {
		t.Fatal("mbps")
	}
	m := NewMeter(time.Unix(0, 0), time.Second)
	m.Add(1_000_000, time.Unix(0, 0).Add(500*time.Millisecond))
	m.Add(1_250_000, time.Unix(0, 0).Add(1500*time.Millisecond))
	if got := m.Steady(time.Unix(2, 0)); got != 10 {
		t.Fatalf("steady %v", got)
	}
}
