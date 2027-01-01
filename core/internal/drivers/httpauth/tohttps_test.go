package httpauth

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

func portOf(t *testing.T, s *httptest.Server) int {
	u, err := url.Parse(s.URL)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(u.Port())
	return n
}

// A body is sent again whole, and when HTTPS is turned off later the device
// is asked over HTTP again.
func TestToHTTPSBodyAndBack(t *testing.T) {
	echo := func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, r.Method+" "+string(b))
	}
	sec := httptest.NewTLSServer(http.HandlerFunc(echo))
	redirects := true
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if redirects {
			http.Redirect(w, r, sec.URL+r.URL.RequestURI(), http.StatusFound)
			return
		}
		echo(w, r)
	}))
	defer plain.Close()
	tg := drivers.Target{Host: "127.0.0.1", Port: portOf(t, plain)}
	ask := func(method, when string) string {
		req, _ := http.NewRequest(method, BaseURL(tg, 80)+"/x", strings.NewReader("hello"))
		r, err := Do(Client(tg), req)
		if err != nil {
			t.Fatal(when, err)
		}
		return string(r.Body)
	}
	for range 2 {
		if got := ask(http.MethodPut, "over HTTPS"); got != "PUT hello" {
			t.Fatalf("over HTTPS: %q", got)
		}
	}
	redirects = false
	sec.Close()
	// A GET: Go does not repeat a PUT whose kept connection just went away,
	// over HTTP either.
	if got := ask(http.MethodGet, "back on HTTP"); got != "GET hello" {
		t.Fatalf("back on HTTP: %q", got)
	}
}

// The login is not taken to another device: not behind a public address, nor
// to a port a tunnel does not carry.
func TestToHTTPSStays(t *testing.T) {
	for _, c := range []struct {
		t    drivers.Target
		to   string
		want int
	}{
		{drivers.Target{Host: "192.168.1.9"}, "https://evil.example/", 443},
		{drivers.Target{Host: "192.168.1.9"}, "https://192.168.1.9:8443/", 8443},
		{drivers.Target{Host: "192.168.1.9"}, "http://192.168.1.9:81/", 0},
		{drivers.Target{Host: "203.0.113.5"}, "https://203.0.113.5/", 0},
		{drivers.Target{Host: "cam.example"}, "https://cam.example/", 0},
		{drivers.Target{Host: "127.0.0.1", RTSPPort: 5, HTTPSPort: 6}, "https://192.168.1.9/", 6},
		{drivers.Target{Host: "127.0.0.1", RTSPPort: 5, HTTPSPort: 6}, "https://192.168.1.9:8443/", 0},
		{drivers.Target{Host: "127.0.0.1", RTSPPort: 5}, "https://192.168.1.9/", 0},
	} {
		req, _ := http.NewRequest(http.MethodGet, "http://"+c.t.Host+"/", nil)
		resp := &http.Response{StatusCode: 302, Header: http.Header{"Location": {c.to}}, Request: req}
		if got := (toHTTPS{t: c.t}).redirect(resp); got != c.want {
			t.Errorf("%s from %s: %d, want %d", c.to, c.t.Host, got, c.want)
		}
	}
}
