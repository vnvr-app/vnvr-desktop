package evstream

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

func TestLines(t *testing.T) {
	long := bytes.Repeat([]byte{0xFF}, MaxLine+10)
	in := "a\r\nb\n" + string(long) + "\nc\r\n\nd"
	var got []string
	if err := Lines(strings.NewReader(in), func(l []byte) error { got = append(got, string(l)); return nil }); err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "a|b|c||d" {
		t.Fatalf("%q", got)
	}
	stop := errors.New("stop")
	if err := Lines(strings.NewReader("x\ny\n"), func([]byte) error { return stop }); err != stop {
		t.Fatal(err)
	}
}

func target(t *testing.T, h http.Handler) (drivers.Target, string) {
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	return drivers.Target{Host: host, Port: p}, srv.URL
}

func TestOpenIdle(t *testing.T) {
	tg, base := target(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("hello\n"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	resp, body, err := Open(context.Background(), tg, base+"/x", 100*time.Millisecond)
	if err != nil || resp.Status != 200 || body == nil {
		t.Fatal(resp, err)
	}
	defer body.Close()
	start := time.Now()
	b, err := io.ReadAll(body)
	if string(b) != "hello\n" || !errors.Is(err, ErrIdle) || !errors.Is(err, drivers.ErrUnreachable) {
		t.Fatalf("%q %v", b, err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("idle timeout too slow")
	}
}

func TestOpenStatus(t *testing.T) {
	tg, base := target(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Error\nBad Request!", http.StatusBadRequest)
	}))
	resp, body, err := Open(context.Background(), tg, base+"/x", time.Second)
	if err != nil || body != nil || resp.Status != 400 || !strings.Contains(string(resp.Body), "Bad Request") {
		t.Fatal(resp, body, err)
	}
}

func TestOpenCancel(t *testing.T) {
	tg, base := target(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	_, body, err := Open(ctx, tg, base+"/x", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	time.AfterFunc(50*time.Millisecond, cancel)
	_, err = io.ReadAll(body)
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
