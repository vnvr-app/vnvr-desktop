package httpauth_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

const pass = `p@ss:w/rd "q"` // characters that need quoting and escaping

func echo() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Write([]byte("ok:" + string(body)))
	})
}

func client(srv *httptest.Server, password string) *http.Client {
	return httpauth.Client(drivers.Target{Creds: model.Credentials{Username: "admin", Password: password}})
}

func TestDigestAlgorithms(t *testing.T) {
	for _, alg := range []string{"MD5", "SHA-256", "MD5-sess", "SHA-256-sess"} {
		t.Run(alg, func(t *testing.T) {
			h := &authtest.Handler{User: "admin", Pass: pass, Algorithm: alg, Next: echo()}
			srv := httptest.NewServer(h)
			defer srv.Close()
			c := client(srv, pass)

			// POST with a body: the body must be replayed after the challenge.
			for i := range 3 {
				resp, err := c.Post(srv.URL+"/a?x=1", "text/plain", strings.NewReader("hi"))
				if err != nil {
					t.Fatal(err)
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 200 || string(b) != "ok:hi" {
					t.Fatalf("request %d: %d %q", i, resp.StatusCode, b)
				}
			}
			ch, fail, ok := h.Stats()
			// One challenge, then the nonce is reused with nc 1, 2, 3.
			if ch != 1 || fail != 0 || ok != 3 {
				t.Fatalf("challenges=%d failures=%d accepted=%d", ch, fail, ok)
			}
		})
	}
}

func TestPrefersSHA256(t *testing.T) {
	var gotAlg string
	h := &authtest.Handler{User: "admin", Pass: pass, Both: true, Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "algorithm=SHA-256") {
			gotAlg = "SHA-256"
		}
	})}
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := client(srv, pass).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || gotAlg != "SHA-256" {
		t.Fatalf("status %d alg %q", resp.StatusCode, gotAlg)
	}
}

func TestBasic(t *testing.T) {
	h := &authtest.Handler{User: "admin", Pass: pass, Basic: true, Next: echo()}
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := client(srv, pass).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestWrongPasswordTriesOnce(t *testing.T) {
	h := &authtest.Handler{User: "admin", Pass: pass, Next: echo()}
	srv := httptest.NewServer(h)
	defer srv.Close()
	c := client(srv, "wrong")
	for range 2 {
		resp, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status %d", resp.StatusCode)
		}
	}
	// Every request reaches the device with wrong credentials exactly once.
	if _, fail, _ := h.Stats(); fail != 2 {
		t.Fatalf("failures=%d, want 2", fail)
	}
}

func TestStaleNonceRefreshed(t *testing.T) {
	h := &authtest.Handler{User: "admin", Pass: pass, Next: echo(), MaxNC: 2}
	srv := httptest.NewServer(h)
	defer srv.Close()
	c := client(srv, pass)
	for i := range 5 {
		resp, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("request %d status %d", i, resp.StatusCode)
		}
	}
	if ch, fail, ok := h.Stats(); fail != 0 || ok != 5 || ch < 2 {
		t.Fatalf("challenges=%d failures=%d accepted=%d", ch, fail, ok)
	}
}

func TestConcurrent(t *testing.T) {
	h := &authtest.Handler{User: "admin", Pass: pass, Algorithm: "SHA-256", Next: echo()}
	srv := httptest.NewServer(h)
	defer srv.Close()
	c := client(srv, pass)
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for range 50 {
		wg.Go(func() {
			resp, err := c.Get(srv.URL + "/x")
			if err != nil {
				errs <- err
				return
			}
			resp.Body.Close()
			if resp.StatusCode != 200 {
				errs <- errors.New(resp.Status)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestUnreachable(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	c := httpauth.Client(drivers.Target{})
	_, err = httpauth.Get(context.Background(), c, "http://"+addr+"/")
	if !errors.Is(err, drivers.ErrUnreachable) {
		t.Fatalf("got %v", err)
	}

	// Timeout.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()
	c = httpauth.Client(drivers.Target{Client: &http.Client{Timeout: 50 * time.Millisecond}})
	_, err = httpauth.Get(context.Background(), c, srv.URL)
	if !errors.Is(err, drivers.ErrUnreachable) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = httpauth.Get(ctx, c, srv.URL)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestBaseURL(t *testing.T) {
	cases := []struct {
		t    drivers.Target
		want string
	}{
		{drivers.Target{Host: "192.168.1.10"}, "http://192.168.1.10:80"},
		{drivers.Target{Host: "192.168.1.10", HTTPS: true}, "https://192.168.1.10:443"},
		{drivers.Target{Host: "fe80::1", Port: 8080}, "http://[fe80::1]:8080"},
	}
	for _, c := range cases {
		if got := httpauth.BaseURL(c.t, 80); got != c.want {
			t.Errorf("%+v: %s, want %s", c.t, got, c.want)
		}
	}
}

// A target on a slow path (vendor P2P relay) gets its own request bound.
func TestClientTargetTimeout(t *testing.T) {
	if c := httpauth.Client(drivers.Target{}); c.Timeout != httpauth.DefaultTimeout {
		t.Fatalf("default timeout %v", c.Timeout)
	}
	if c := httpauth.Client(drivers.Target{Timeout: 30 * time.Second}); c.Timeout != 30*time.Second {
		t.Fatalf("target timeout %v", c.Timeout)
	}
}
