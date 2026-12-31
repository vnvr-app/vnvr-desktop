package dahua

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// channelRTSP answers DESCRIBE without a login for the channels has accepts, and 404 for others.
func channelRTSP(t *testing.T, has func(n int) bool) {
	t.Helper()
	statusRTSP(t, func(n int) int {
		if has(n) {
			return 200
		}
		return 404
	})
}

// statusRTSP answers DESCRIBE for channel n with status(n); 0 is no answer at all.
func statusRTSP(t *testing.T, status func(n int) int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	old := rtspPort
	rtspPort = ln.Addr().(*net.TCPAddr).Port
	t.Cleanup(func() { ln.Close(); rtspPort = old })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				tp := textproto.NewReader(bufio.NewReader(c))
				line, err := tp.ReadLine()
				if err != nil {
					return
				}
				h, _ := tp.ReadMIMEHeader()
				u, _ := url.Parse(strings.Fields(line)[1])
				n, _ := strconv.Atoi(u.Query().Get("channel"))
				switch st := status(n); st {
				case 200:
				case 0:
					_, _ = tp.ReadLine() // until the other side gives up
					return
				default:
					fmt.Fprintf(c, "RTSP/1.0 %d No\r\nCSeq: %s\r\n\r\n", st, h.Get("Cseq"))
					return
				}
				fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nContent-Length: %d\r\n\r\n%s", h.Get("Cseq"), len(testSDP), testSDP)
			}()
		}
	}()
}

func closedPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestChannelsWithoutCGI(t *testing.T) {
	for _, tc := range []struct {
		name    string
		has     func(int) bool
		want    int
		offline []int
	}{
		{"camera", func(n int) bool { return n == 1 }, 1, nil},
		{"camera that ignores the number", func(int) bool { return true }, 1, nil},
		{"recorder", func(n int) bool { return n <= 16 }, 16, nil},
		{"recorder with empty inputs", func(n int) bool { return n <= 10 && n != 3 && n != 4 }, 10, []int{3, 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channelRTSP(t, tc.has)
			tg := drivers.Target{Host: "127.0.0.1", Port: closedPort(t)}
			info, err := Driver{}.Probe(context.Background(), tg)
			if err != nil || !info.NoAPI {
				t.Fatalf("probe %+v, %v", info, err)
			}
			got, err := Driver{}.Channels(context.Background(), tg)
			if err != nil || len(got) != tc.want {
				t.Fatalf("%d channels, %v; want %d", len(got), err, tc.want)
			}
			for i, c := range got {
				if c.Index != i+1 || c.Online == slices.Contains(tc.offline, c.Index) || c.Online && c.Main.Codec != "h265" {
					t.Fatalf("channel %+v", c)
				}
			}
		})
	}
}

// What real recorders answer: nothing for an offline camera, 403 for a number
// they do not have.
func TestChannelsOverRTSPAsRecordersAnswer(t *testing.T) {
	old := rtspSilence
	rtspSilence = 300 * time.Millisecond
	t.Cleanup(func() { rtspSilence = old })
	for _, tc := range []struct {
		name         string
		status       func(int) int
		want, online int
	}{
		// DHI-NVR2108HS-4KS2, seen 2026-12-31.
		{"8 channels, 7 and 8 offline", func(n int) int {
			switch {
			case n <= 6:
				return 200
			case n <= 8:
				return 0
			case n == 9:
				return 404
			}
			return 403
		}, 8, 6},
		{"offline up to the end of a window", func(n int) int {
			switch {
			case n <= 7:
				return 200
			case n <= 9:
				return 0
			}
			return 403
		}, 9, 7},
		{"goes away after channel 3", func(n int) int {
			switch {
			case n <= 3:
				return 200
			case n == maxChannel:
				return 403
			}
			return 0
		}, 3, 3},
		{"refuses the login later", func(n int) int {
			switch {
			case n <= 2:
				return 200
			case n == maxChannel:
				return 404
			}
			return 401
		}, 2, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			statusRTSP(t, tc.status)
			got, err := rtspChannels(context.Background(), drivers.Target{Host: "127.0.0.1"})
			online := 0
			for i, c := range got {
				if c.Index != i+1 {
					t.Fatalf("channel %d at %d", c.Index, i)
				}
				if c.Online {
					online++
				}
			}
			if err != nil || len(got) != tc.want || online != tc.online {
				t.Fatalf("%d channels, %d online, %v; want %d, %d", len(got), online, err, tc.want, tc.online)
			}
		})
	}
}

func TestWebPageIsNotCGI(t *testing.T) {
	channelRTSP(t, func(n int) bool { return n <= 4 })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<!doctype html><html></html>") }))
	defer srv.Close()
	tg := drivers.Target{Host: "127.0.0.1", Port: srv.Listener.Addr().(*net.TCPAddr).Port}
	got, err := Driver{}.Channels(context.Background(), tg)
	if err != nil || len(got) != 4 {
		t.Fatalf("%d channels, %v", len(got), err)
	}
}

// cgiAt starts a server that asks for a login with realm and returns its port.
func cgiAt(t *testing.T, realm string, sent *bool) int {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			*sent = true
		}
		w.Header().Set("WWW-Authenticate", `Digest realm="`+realm+`", nonce="1", qop="auth"`)
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().(*net.TCPAddr).Port
}

func TestFindPort(t *testing.T) {
	var sent bool
	dev := cgiAt(t, "Login to ABC123", &sent)
	other := cgiAt(t, "router", &sent)
	told := 0
	asked := 0
	oldAsk, oldUsual := askDahua, usualPorts
	t.Cleanup(func() { askDahua, usualPorts = oldAsk, oldUsual })
	askDahua = func(context.Context, string) (model.Found, bool) {
		asked++
		return model.Found{Port: told}, told > 0
	}
	noOwn := closedPort(t)
	find := func(tg drivers.Target) int {
		if tg.Host == "" {
			tg.Host = "127.0.0.1"
		}
		if tg.DahuaPort == 0 {
			tg.DahuaPort = noOwn
		}
		return Driver{}.FindPort(context.Background(), tg)
	}

	usualPorts = nil
	told = dev
	if p := find(drivers.Target{Port: 80}); p != dev {
		t.Fatalf("told by discovery: %d, want %d", p, dev)
	}
	if p := find(drivers.Target{Port: dev}); p != 0 {
		t.Fatalf("the typed port again: %d", p)
	}
	told = other
	if p := find(drivers.Target{Port: 80}); p != 0 {
		t.Fatalf("a port that is not the device's: %d", p)
	}
	told = 0
	usualPorts = []int{other, dev}
	if p := find(drivers.Target{Port: 80}); p != dev {
		t.Fatalf("among the usual ports: %d, want %d", p, dev)
	}
	usualPorts = nil
	own := &ownPortDevice{web: dev}
	own.start(t)
	if p := find(drivers.Target{Port: 80, DahuaPort: own.port, Creds: model.Credentials{Username: "admin", Password: "x"}}); p != dev {
		t.Fatalf("told on its own port: %d, want %d", p, dev)
	}

	asked = 0
	usualPorts = []int{dev}
	for _, tg := range []drivers.Target{{Host: "203.0.113.5"}, {Host: "nvr.example.com"}, {RTSPPort: 5554}} {
		if p := find(tg); p != 0 || asked != 0 {
			t.Fatalf("%+v: port %d, asked %d", tg, p, asked)
		}
	}
	if sent {
		t.Fatal("a login was sent while looking")
	}
}
