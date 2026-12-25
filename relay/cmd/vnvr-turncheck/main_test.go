package main

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/devturn"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return p
}

// Against the development TURN server (Pion): every port check passes, a
// listening "closed" port is reported, the healthz check works.
func TestRunAgainstDevTURN(t *testing.T) {
	port := freePort(t)
	ts, err := devturn.Start("127.0.0.1:"+itoa(port), net.IPv4(127, 0, 0, 1), "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()

	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) }))
	defer health.Close()

	open, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()
	openPort := open.Addr().(*net.TCPAddr).Port
	closedPort := freePort(t)

	res := Run(Config{TURNHost: "127.0.0.1", Secret: "s3cret", Port: port, Timeout: 3 * time.Second,
		HealthURL: health.URL, Closed: []int{closedPort, openPort}})
	got := map[string]Result{}
	for _, r := range res {
		got[r.Name] = r
		t.Logf("%v %s %s", r.OK, r.Name, r.Info)
	}
	want := map[string]bool{
		"STUN qua UDP 127.0.0.1:" + itoa(port):                 true,
		"TURN qua UDP 127.0.0.1:" + itoa(port):                 true,
		"dải cổng relay mở từ internet":                        true,
		"TURN qua TCP 127.0.0.1:" + itoa(port):                 true,
		"Relay " + health.URL:                                  true,
		"đóng từ bên ngoài: tcp 127.0.0.1:" + itoa(closedPort): true,
		"đóng từ bên ngoài: tcp 127.0.0.1:" + itoa(openPort):   false,
	}
	for name, ok := range want {
		r, found := got[name]
		if !found {
			t.Errorf("missing check %q", name)
			continue
		}
		if r.OK != ok {
			t.Errorf("%s: ok=%v want %v (%s)", name, r.OK, ok, r.Info)
		}
	}
}

func TestWrongSecretFails(t *testing.T) {
	port := freePort(t)
	ts, err := devturn.Start("127.0.0.1:"+itoa(port), net.IPv4(127, 0, 0, 1), "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	defer ts.Close()
	res := Run(Config{TURNHost: "127.0.0.1", Secret: "wrong", Port: port, Timeout: 2 * time.Second})
	if res[0].OK || !strings.HasPrefix(res[0].Name, "TURN qua UDP") {
		t.Fatalf("first result %+v, want a failed UDP allocation", res[0])
	}
}

func TestCredsShape(t *testing.T) {
	u, p := creds("k", "s")
	if !strings.HasSuffix(u, ":"+CheckHub+".s") || p == "" {
		t.Fatalf("creds %q %q", u, p)
	}
}

func itoa(n int) string { return strconv.Itoa(n) }
