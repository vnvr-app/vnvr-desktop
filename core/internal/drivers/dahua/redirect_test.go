package dahua

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/diag"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func portOf(s *httptest.Server) int {
	_, p, _ := net.SplitHostPort(s.Listener.Addr().String())
	n, _ := strconv.Atoi(p)
	return n
}

// redirecting is the HTTP port of a device that sends everybody to HTTPS.
func redirecting(t *testing.T, to string, asked *int) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*asked++
		w.Header().Set("Location", to+r.URL.RequestURI())
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Behind a tunnel whose HTTPS does not answer, the device is added over RTSP.
func TestRedirectWithoutHTTPS(t *testing.T) {
	fakeRTSP(t, "admin", "s3cret")
	asked := 0
	srv := redirecting(t, "https://192.168.1.108", &asked)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	tr := &diag.Trace{}
	ctx := diag.With(context.Background(), tr)
	tg := drivers.Target{Host: "127.0.0.1", Port: portOf(srv), RTSPPort: rtspPort, HTTPSPort: ln.Addr().(*net.TCPAddr).Port, Creds: model.Credentials{Username: "admin", Password: "s3cret"}}

	info, err := Driver{}.Probe(ctx, tg)
	if err != nil || !info.NoAPI || info.ChannelCount != 1 {
		t.Fatalf("%+v, %v", info, err)
	}
	ch, err := Driver{}.Channels(ctx, tg)
	if err != nil || len(ch) != 1 || ch[0].Main.Codec != "h265" {
		t.Fatalf("%+v, %v", ch, err)
	}
	tries, _ := tr.Tries()
	if !slices.ContainsFunc(tries, func(y diag.Try) bool { return slices.Contains(y.Codes, "redirect to https") }) {
		t.Errorf("the report does not say where to: %+v", tries)
	}
	tg.Creds.Password = "wrong"
	if _, err := (Driver{}).Probe(ctx, tg); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("wrong password: %v", err)
	}
}

// With HTTPS every channel is found, on the network and through a tunnel, and
// events and pictures come too. The login goes to the host the user gave.
func TestRedirectToHTTPS(t *testing.T) {
	device := func(t *testing.T) *httptest.Server {
		s := httptest.NewTLSServer(&authtest.Handler{User: "admin", Pass: "s3cret", Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch q := r.URL.RawQuery; {
			case strings.Contains(r.URL.Path, "snapshot"):
				_, _ = w.Write([]byte{0xFF, 0xD8, 1})
			case strings.Contains(q, "getSystemInfo"):
				_, _ = w.Write([]byte("serialNumber=S1\r\ndeviceType=NVR\r\n"))
			case strings.Contains(q, "MaxRemoteInputChannels"):
				_, _ = w.Write([]byte("table.MaxRemoteInputChannels=8\r\n"))
			case strings.Contains(q, "ChannelTitle"):
				_, _ = w.Write([]byte("table.ChannelTitle[2].Name=Cổng\r\n"))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		})})
		t.Cleanup(s.Close)
		return s
	}
	creds := model.Credentials{Username: "admin", Password: "s3cret"}
	check := func(t *testing.T, tg drivers.Target, asked *int) {
		info, err := Driver{}.Probe(context.Background(), tg)
		if err != nil || info.NoAPI || info.Serial != "S1" || info.ChannelCount != 8 {
			t.Fatalf("%+v, %v", info, err)
		}
		ch, err := Driver{}.Channels(context.Background(), tg)
		if err != nil || len(ch) != 8 || ch[2].Name != "Cổng" {
			t.Fatalf("%+v, %v", ch, err)
		}
		if b, err := (Driver{}).Snapshot(context.Background(), tg, 1); err != nil || len(b) != 3 {
			t.Fatalf("picture: %v, %v", b, err)
		}
		if *asked != 1 {
			t.Errorf("asked over HTTP %d times, want once", *asked)
		}
		tg.Creds.Password = "wrong"
		if _, err := (Driver{}).Probe(context.Background(), tg); !errors.Is(err, drivers.ErrAuth) {
			t.Fatalf("wrong password: %v", err)
		}
	}
	t.Run("network", func(t *testing.T) {
		asked := 0
		srv := redirecting(t, "https://127.0.0.1:"+strconv.Itoa(portOf(device(t))), &asked)
		check(t, drivers.Target{Host: "127.0.0.1", Port: portOf(srv), Creds: creds, Timeout: 5 * time.Second}, &asked)
	})
	t.Run("tunnel", func(t *testing.T) {
		asked := 0
		srv := redirecting(t, "https://192.168.1.108", &asked)
		check(t, drivers.Target{Host: "127.0.0.1", Port: portOf(srv), HTTPSPort: portOf(device(t)), RTSPPort: 1, Creds: creds}, &asked)
	})
}
