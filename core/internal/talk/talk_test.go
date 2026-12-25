package talk

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// camera is a minimal RTSP device; audio receives the RTP payloads it is sent.
func camera(t *testing.T, backchannel bool) (url string, audio chan []byte) {
	t.Helper()
	if !backchannel {
		return cameraWith(t, "")
	}
	return cameraWith(t, "m=audio 0 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\na=control:trackID=5\r\na=sendonly\r\n")
}

const aacSpeaker = "m=audio 0 RTP/AVP 97\r\na=rtpmap:97 MPEG4-GENERIC/16000\r\na=fmtp:97 streamtype=5;profile-level-id=1;mode=AAC-hbr;sizelength=13;indexlength=3;indexdeltalength=3;config=1408\r\na=control:trackID=5\r\na=sendonly\r\n"

func cameraWith(t *testing.T, speaker string) (url string, audio chan []byte) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	audio = make(chan []byte, 64)
	sdp := "v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=cam\r\nt=0 0\r\n" +
		"m=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:trackID=0\r\na=recvonly\r\n" + speaker
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		r := bufio.NewReader(c)
		for {
			first, err := r.Peek(1)
			if err != nil {
				return
			}
			if first[0] == '$' { // interleaved RTP
				h := make([]byte, 4)
				if _, err := io.ReadFull(r, h); err != nil {
					return
				}
				b := make([]byte, binary.BigEndian.Uint16(h[2:]))
				if _, err := io.ReadFull(r, b); err != nil {
					return
				}
				if h[1]%2 == 0 && len(b) > 12 {
					audio <- b[12:]
				}
				continue
			}
			var method, cseq string
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				line = strings.TrimSpace(line)
				if line == "" {
					break
				}
				if method == "" {
					method, _, _ = strings.Cut(line, " ")
				}
				if v, ok := strings.CutPrefix(line, "CSeq: "); ok {
					cseq = v
				}
			}
			head := "RTSP/1.0 200 OK\r\nCSeq: " + cseq + "\r\n"
			switch method {
			case "DESCRIBE":
				fmt.Fprintf(c, "%sContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", head, len(sdp), sdp)
			case "SETUP":
				fmt.Fprintf(c, "%sSession: 1\r\nTransport: RTP/AVP/TCP;unicast;interleaved=0-1\r\n\r\n", head)
			default:
				fmt.Fprintf(c, "%sSession: 1\r\n\r\n", head)
			}
		}
	}()
	return "rtsp://" + ln.Addr().String() + "/cam", audio
}

func TestTalkSendsG711(t *testing.T) {
	url, audio := camera(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, Source{URL: url + "#backchannel=0"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// 100 ms of silence, in pieces that do not line up with packets.
	pcm := make([]byte, 1600)
	for len(pcm) > 0 {
		n := min(len(pcm), 250)
		if err := s.Write(pcm[:n]); err != nil {
			t.Fatal(err)
		}
		pcm = pcm[n:]
	}
	got := 0
	for got < 800 {
		select {
		case b := <-audio:
			for _, v := range b {
				if v != 0xFF { // µ-law silence
					t.Fatalf("payload byte %#x", v)
				}
			}
			got += len(b)
		case <-time.After(5 * time.Second):
			t.Fatalf("received %d of 800 samples", got)
		}
	}
	s.Close()
	if err := s.Write(make([]byte, 320)); !errors.Is(err, ErrClosed) {
		t.Fatalf("write after close: %v", err)
	}
}

// A Dahua device is asked as an ONVIF client first, then plainly.
func TestSourceForDahua(t *testing.T) {
	const live = "rtsp://u:p@127.0.0.1:5554/cam/realmonitor?channel=5&subtype=0"
	src := SourceFor(model.VendorDahua, 8, 1, drivers.Target{}, live, live[:len(live)-1]+"1")
	if src.URL != live+"&unicast=true&proto=Onvif" || src.Plain != live || src.Sub != live[:len(live)-1]+"1&unicast=true&proto=Onvif" || src.ISAPI != "" {
		t.Fatalf("got %+v", src)
	}
	if src := SourceFor(model.VendorONVIF, 1, 1, drivers.Target{}, "rtsp://h/stream1", "rtsp://h/stream2"); src.URL != "rtsp://h/stream1" || src.Plain != "" || src.Sub != "" {
		t.Fatalf("got %+v", src)
	}
}

// AAC only when the device takes nothing simpler.
func TestCodecChoice(t *testing.T) {
	media := func(cs ...*core.Codec) []*core.Media {
		return []*core.Media{{Kind: core.KindAudio, Direction: core.DirectionSendonly, Codecs: cs}}
	}
	aac := &core.Codec{Name: core.CodecAAC, ClockRate: 16000}
	a16 := &core.Codec{Name: core.CodecPCMA, ClockRate: 16000}
	u8 := &core.Codec{Name: core.CodecPCMU, ClockRate: 8000}
	for _, c := range []struct {
		medias []*core.Media
		want   *core.Codec
	}{{media(aac, a16, u8), u8}, {media(aac, a16), a16}, {append(media(aac), media(a16)...), a16}, {media(aac), aac}} {
		if _, got, _ := g711(c.medias); got != c.want {
			t.Errorf("got %v, want %v", got, c.want)
		}
	}
}

func TestTalkFallsBackToPlain(t *testing.T) {
	without, _ := camera(t, false)
	with, _ := camera(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, Source{URL: without, Plain: with})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

// A speaker that takes only AAC on the main stream is asked on the second one.
func TestTalkPrefersG711OfSecondStream(t *testing.T) {
	for _, c := range []struct{ second, want string }{
		{"m=audio 0 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\na=control:trackID=5\r\na=sendonly\r\n", "rtsp PCMU/8000"},
		{aacSpeaker, "rtsp MPEG4-GENERIC/16000"},
		{"", "rtsp MPEG4-GENERIC/16000"},
	} {
		main, mainAudio := cameraWith(t, aacSpeaker)
		second, secondAudio := cameraWith(t, c.second)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s, err := Open(ctx, Source{URL: main, Sub: second})
		if err != nil {
			t.Fatal(err)
		}
		if s.Path != c.want {
			t.Fatalf("path %q, want %q", s.Path, c.want)
		}
		audio := mainAudio
		if strings.Contains(c.want, "PCMU") {
			audio = secondAudio
		}
		if err := s.Write(make([]byte, 8000)); err != nil {
			t.Fatal(err)
		}
		select {
		case <-audio:
		case <-time.After(5 * time.Second):
			t.Fatal("no sound reached the device")
		}
		s.Close()
		if s.Sent() == 0 {
			t.Fatal("nothing counted")
		}
	}
}

func TestTalkUnsupported(t *testing.T) {
	url, _ := camera(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := Open(ctx, Source{URL: url}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("got %v", err)
	}
}

// Sound given in one piece leaves evenly, not in a burst.
func TestTalkIsPaced(t *testing.T) {
	url, audio := camera(t, true)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, Source{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Write(make([]byte, 3200)); err != nil { // 200 ms
		t.Fatal(err)
	}
	var first time.Time
	for i := range 10 {
		select {
		case <-audio:
			if i == 0 {
				first = time.Now()
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("received %d of 10 packets", i)
		}
	}
	if d := time.Since(first); d < 120*time.Millisecond {
		t.Fatalf("10 packets of 20 ms left within %v", d)
	}
}
