package rtsp_test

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
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/rtsp"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

const sdp = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\n"

// camera serves DESCRIBE for /Streaming/Channels/101 behind Digest login
// (user:pass) and returns its rtsp:// base address.
func camera(t *testing.T, user, pass string) string {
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
					if strings.Contains(uri, "@") {
						fmt.Fprintf(c, "RTSP/1.0 400 Bad Request\r\nCSeq: %s\r\n\r\n", cseq)
						continue
					}
					if !strings.HasSuffix(uri, "/Streaming/Channels/101") {
						fmt.Fprintf(c, "RTSP/1.0 404 Not Found\r\nCSeq: %s\r\n\r\n", cseq)
						continue
					}
					md := func(s string) string { x := md5.Sum([]byte(s)); return hex.EncodeToString(x[:]) }
					want := md(md(user+":cam:"+pass) + ":n1:" + md("DESCRIBE:"+uri))
					if !strings.Contains(h.Get("Authorization"), `response="`+want+`"`) {
						fmt.Fprintf(c, "RTSP/1.0 401 Unauthorized\r\nCSeq: %s\r\nWWW-Authenticate: Digest realm=\"cam\", nonce=\"n1\"\r\n\r\n", cseq)
						continue
					}
					fmt.Fprintf(c, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", cseq, len(sdp), sdp)
				}
			}(c)
		}
	}()
	return "rtsp://" + ln.Addr().String()
}

func TestProbeChecksLogin(t *testing.T) {
	base := camera(t, "admin", "s3cret")
	d := rtsp.Driver{}
	ctx := context.Background()
	path := base + "/Streaming/Channels/101"
	ok := model.Credentials{Username: "admin", Password: "s3cret"}

	cases := []struct {
		name string
		t    drivers.Target
		want error
	}{
		{"no login", drivers.Target{RTSPURL: path}, drivers.ErrAuth},
		{"wrong password", drivers.Target{RTSPURL: path, Creds: model.Credentials{Username: "admin", Password: "x"}}, drivers.ErrAuth},
		{"target login", drivers.Target{RTSPURL: path, Creds: ok}, nil},
		{"login in URL", drivers.Target{RTSPURL: strings.Replace(path, "rtsp://", "rtsp://admin:s3cret@", 1)}, nil},
		{"target login wins over URL", drivers.Target{RTSPURL: strings.Replace(path, "rtsp://", "rtsp://admin:bad@", 1), Creds: ok}, nil},
		{"wrong path", drivers.Target{RTSPURL: base + "/nope", Creds: ok}, drivers.ErrNoChannel},
		{"nobody listening", drivers.Target{RTSPURL: "rtsp://127.0.0.1:1/x", Creds: ok}, drivers.ErrUnreachable},
	}
	for _, c := range cases {
		_, err := d.Probe(ctx, c.t)
		if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}

	chs, err := d.Channels(ctx, drivers.Target{RTSPURL: path, Creds: ok})
	if err != nil || len(chs) != 1 || !chs[0].Online || chs[0].Main.Codec != "h264" || chs[0].Sub.Codec != "h264" {
		t.Fatalf("channels: %v %+v", err, chs)
	}
	if _, err := d.Channels(ctx, drivers.Target{RTSPURL: path}); !errors.Is(err, drivers.ErrAuth) {
		t.Fatalf("channels without login: %v", err)
	}
	chs, err = d.Channels(ctx, drivers.Target{RTSPURL: "rtsp://127.0.0.1:1/x"})
	if err != nil || len(chs) != 1 || chs[0].Online {
		t.Fatalf("unreachable channels: %v %+v", err, chs)
	}
}
