package dahua

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

const testSDP = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H265/90000\r\nm=audio 0 RTP/AVP 8\r\na=rtpmap:8 PCMA/8000\r\n"

// fakeRTSP answers DESCRIBE with a Digest challenge and checks the response.
func fakeRTSP(t *testing.T, user, pass string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	old := rtspPort
	rtspPort = ln.Addr().(*net.TCPAddr).Port
	t.Cleanup(func() { rtspPort = old })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				tp := textproto.NewReader(bufio.NewReader(c))
				for {
					line, err := tp.ReadLine()
					if err != nil {
						return
					}
					uri := strings.Fields(line)[1]
					h, _ := tp.ReadMIMEHeader()
					cseq := h.Get("Cseq")
					auth := h.Get("Authorization")
					md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
					want := md(md(user+":realm1:"+pass) + ":n1:" + md("DESCRIBE:"+uri))
					if auth == "" || !strings.Contains(auth, `response="`+want+`"`) {
						fmt.Fprintf(c, "RTSP/1.0 401 Unauthorized\r\nCSeq: %s\r\nWWW-Authenticate: Digest realm=\"realm1\", nonce=\"n1\"\r\n\r\n", cseq)
						continue
					}
					fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", cseq, len(testSDP), testSDP)
				}
			}(c)
		}
	}()
}

func TestRTSPDescribeDigest(t *testing.T) {
	fakeRTSP(t, "admin", "s3cret")
	tg := drivers.Target{Host: "127.0.0.1", Creds: model.Credentials{Username: "admin", Password: "s3cret"}}
	c, err := rtspDescribe(context.Background(), tg, 1, "0")
	if err != nil || c != "h265" {
		t.Fatalf("got %q, %v; want h265", c, err)
	}
	tg.Creds.Password = "wrong"
	if _, err := rtspDescribe(context.Background(), tg, 1, "0"); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("wrong password: got %v, want ErrAuth", err)
	}
}

func TestSDPCodec(t *testing.T) {
	if c := sdpCodec(testSDP); c != "h265" {
		t.Fatalf("got %q", c)
	}
	if c := sdpCodec("m=video 0 RTP/AVP 96\na=rtpmap:96 H264/90000\n"); c != "h264" {
		t.Fatalf("got %q", c)
	}
}
