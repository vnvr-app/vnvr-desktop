package rtsp_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// answering serves one fixed RTSP status line and headers to every request.
func answering(t *testing.T, status, headers string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				tp := textproto.NewReader(bufio.NewReader(c))
				for {
					if _, err := tp.ReadLine(); err != nil {
						return
					}
					h, err := tp.ReadMIMEHeader()
					if err != nil {
						return
					}
					fmt.Fprintf(c, "RTSP/1.0 %s\r\nCSeq: %s\r\n%s\r\n", status, h.Get("Cseq"), headers)
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// A URL with no path used to panic on an unexpected status.
func TestDescribeNoPathUnexpectedStatus(t *testing.T) {
	port := answering(t, "500 Internal Server Error", "")
	u := fmt.Sprintf("rtsp://127.0.0.1:%d", port)
	_, err := rtsp.Describe(context.Background(), drivers.Target{Host: "127.0.0.1"}, port, u)
	if !errors.Is(err, drivers.ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

func TestDescribeSHA256Only(t *testing.T) {
	port := answering(t, "401 Unauthorized", "WWW-Authenticate: Digest realm=\"cam\", nonce=\"n1\", algorithm=SHA-256\r\n")
	target := drivers.Target{Host: "127.0.0.1", Creds: model.Credentials{Username: "admin", Password: "right"}}
	_, err := rtsp.Describe(context.Background(), target, port, fmt.Sprintf("rtsp://127.0.0.1:%d/live", port))
	if !errors.Is(err, drivers.ErrRTSPDigest) || errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("got %v", err)
	}
	// The rtsp driver must not add a camera that cannot play.
	target.RTSPURL = fmt.Sprintf("rtsp://127.0.0.1:%d/live", port)
	if _, err := (rtsp.Driver{}).Probe(context.Background(), target); !errors.Is(err, drivers.ErrRTSPDigest) {
		t.Fatalf("probe: %v", err)
	}
}
