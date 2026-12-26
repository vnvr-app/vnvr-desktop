package talk

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/aac"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// dahuaDevice speaks enough of the protocol to log in and take sound.
type dahuaDevice struct {
	addr   string
	audio  chan []byte
	texts  chan string
	logins atomic.Int32
}

func newDahuaDevice(t *testing.T, creds model.Credentials, startFault string) *dahuaDevice {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	d := &dahuaDevice{addr: ln.Addr().String(), audio: make(chan []byte, 64), texts: make(chan string, 64)}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go d.serve(c, creds, startFault)
		}
	}()
	return d
}

func (d *dahuaDevice) serve(c net.Conn, creds model.Credentials, startFault string) {
	defer c.Close()
	for {
		h, body, err := readDahua(c)
		if err != nil {
			return
		}
		switch h[0] {
		case dhLogin:
			if len(body) == 0 {
				_, _ = c.Write(dhFrameOf(dhLoginAck, []byte("Realm:Login to T\r\nRandom:123\r\n\r\n")))
				continue
			}
			d.logins.Add(1)
			ack := dhFrameOf(dhLoginAck, nil)
			if string(body) == creds.Username+"&&"+dahuaDigest(creds, "Login to T", "123") {
				binary.LittleEndian.PutUint32(ack[16:], 77)
			} else {
				ack[8] = 1
			}
			_, _ = c.Write(ack)
		case dhKeepAlive:
			_, _ = c.Write(dhFrameOf(0xB1, nil))
		case dhText:
			d.texts <- string(body)
			kv := parseDahua(body)
			answer := ""
			switch {
			case kv["Method"] == "AddObject":
				answer = "Method:AddObjectResponse\r\nFaultCode:OK\r\nConnectionID:9"
			case strings.HasSuffix(kv["ParameterName"], "AckSubChannel"):
				if kv["SessionID"] == "77" && kv["ConnectionID"] == "9" {
					answer = "ParameterName:" + kv["ParameterName"] + "\r\nFaultCode:OK"
				}
			case strings.HasSuffix(kv["ParameterName"], "Talk.General") && startFault != "":
				fault := startFault
				if f, ok := strings.CutPrefix(startFault, "only "); ok { // takes one format
					fault = "Error"
					if kv["EncodeFormat"]+"/"+kv["Frequency"] == f {
						fault = "OK"
					}
				}
				answer = "ParameterName:" + kv["ParameterName"] + "\r\nFaultCode:" + fault
			}
			// A busy device answers late, when the talk may be over already.
			if kv["State"] == "0" {
				time.Sleep(100 * time.Millisecond)
			}
			if answer != "" {
				_, _ = c.Write(dhFrameOf(dhText, []byte(answer+"\r\n\r\n")))
			}
		case dhAudio:
			d.audio <- body
		}
	}
}

func TestDahuaTalk(t *testing.T) {
	creds := model.Credentials{Username: "admin", Password: "secret"}
	for _, fault := range []string{"OK", ""} { // some devices do not answer the start
		t.Run(fmt.Sprintf("start=%q", fault), func(t *testing.T) {
			dev := newDahuaDevice(t, creds, fault)
			url, _ := camera(t, false)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			s, err := Open(ctx, Source{URL: url, Dahua: &Dahua{Addr: dev.addr, Creds: creds}})
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Write(make([]byte, 3200)); err != nil {
				t.Fatal(err)
			}
			for range 5 {
				select {
				case b := <-dev.audio:
					if len(b) != 8+dhFrame || string(b[:6]) != "\x00\x00\x01\xF0\x0E\x02" || binary.LittleEndian.Uint16(b[6:]) != dhFrame || b[8] != 0xD5 {
						t.Fatalf("frame %x", b[:9])
					}
				case <-time.After(5 * time.Second):
					t.Fatal("no sound reached the device")
				}
			}
			s.Close()
			if s.Sent() != 1600 {
				t.Fatalf("sent %d", s.Sent())
			}
			var all string
			for deadline := time.After(5 * time.Second); !strings.Contains(all, "DeleteObject"); {
				select {
				case x := <-dev.texts:
					all += x
				case <-deadline:
					t.Fatalf("the talk was not ended: %s", all)
				}
			}
			if !strings.Contains(all, "Channel:0\r\n") || !strings.Contains(all, "State:0") {
				t.Fatal(all)
			}
		})
	}
}

func TestDahuaTalkRefused(t *testing.T) {
	creds := model.Credentials{Username: "admin", Password: "secret"}
	dev := newDahuaDevice(t, creds, "Busy")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, c := range []model.Credentials{creds, {Username: "admin", Password: "wrong"}} {
		url, _ := camera(t, false)
		before := dev.logins.Load()
		_, err := Open(ctx, Source{URL: url, Dahua: &Dahua{Addr: dev.addr, Creds: c}})
		if !errors.Is(err, ErrUnsupported) || strings.Contains(err.Error(), c.Password) {
			t.Fatalf("got %v", err)
		}
		if n := dev.logins.Load() - before; n != 1 {
			t.Fatalf("%d logins, want 1", n)
		}
	}
}

func TestDahuaTalkRecorder(t *testing.T) {
	creds := model.Credentials{Username: "admin", Password: "secret"}
	dev := newDahuaDevice(t, creds, "OK")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Its RTSP is not asked at all when its own protocol works.
	s, err := Open(ctx, Source{URL: "rtsp://127.0.0.1:1/none", Dahua: &Dahua{Addr: dev.addr, Creds: creds, Channel: 4, Recorder: true}})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	var all string
	for deadline := time.After(5 * time.Second); !strings.Contains(all, "DeleteObject"); {
		select {
		case x := <-dev.texts:
			all += x
		case <-deadline:
			t.Fatal(all)
		}
	}
	if strings.Count(all, "Channel:4\r\n") != 2 || strings.Count(all, "TalkMode:1") != 2 {
		t.Fatal(all)
	}

	// It is offered other formats, and sent the one it takes.
	mu := newDahuaDevice(t, creds, "only 4/8000")
	s, err = Open(ctx, Source{URL: "rtsp://127.0.0.1:1/none", Dahua: &Dahua{Addr: mu.addr, Creds: creds, Channel: 1, Recorder: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(make([]byte, 1600)); err != nil {
		t.Fatal(err)
	}
	select {
	case b := <-mu.audio:
		if b[4] != 0x0A || b[8] != 0xFF {
			t.Fatalf("frame %x", b[:9])
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no sound")
	}
	s.Close()

	// AAC and 16 kHz, for a camera that takes nothing else.
	for kind, head := range map[string]string{"8/16000": "\x1A\x04", "2/16000": "\x0E\x04", "8/8000": "\x1A\x02"} {
		dev := newDahuaDevice(t, creds, "only "+kind)
		s, err := Open(ctx, Source{URL: "rtsp://127.0.0.1:1/none", Dahua: &Dahua{Addr: dev.addr, Creds: creds, Channel: 1, Recorder: true}})
		if err != nil {
			t.Fatal(kind, err)
		}
		if err := s.Write(make([]byte, 6400)); err != nil {
			t.Fatal(err)
		}
		select {
		case b := <-dev.audio:
			size := int(binary.LittleEndian.Uint16(b[6:]))
			if string(b[4:6]) != head || size != len(b)-8 {
				t.Fatalf("%s: frame %x", kind, b[:9])
			}
			if kind[0] == '8' && (!aac.IsADTS(b[8:]) || int(aac.ReadADTSSize(b[8:])) != size) || kind[0] == '2' && size != 640 {
				t.Fatalf("%s: sound %x (%d)", kind, b[8:16], size)
			}
		case <-time.After(5 * time.Second):
			t.Fatal(kind, "no sound")
		}
		s.Close()
	}

	// Refused: the RTSP speaker is used. A refused login goes no further.
	busy := newDahuaDevice(t, creds, "Busy")
	url, _ := camera(t, true)
	s, err = Open(ctx, Source{URL: url, Dahua: &Dahua{Addr: busy.addr, Creds: creds, Channel: 1, Recorder: true}})
	if err != nil || !strings.HasPrefix(s.Path, "rtsp") {
		t.Fatalf("%+v %v", s, err)
	}
	if s.Silent {
		t.Fatal("a busy recorder may pass the sound on later")
	}
	s.Close()
	// One that cannot reach the camera's speaker and takes AAC says nothing.
	for speaker, silent := range map[string]bool{aacSpeaker: true, "m=audio 0 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\na=control:trackID=5\r\na=sendonly\r\n": false} {
		no := newDahuaDevice(t, creds, "Error")
		aac, _ := cameraWith(t, speaker)
		s, err = Open(ctx, Source{URL: aac, Dahua: &Dahua{Addr: no.addr, Creds: creds, Channel: 1, Recorder: true}})
		if err != nil || s.Silent != silent {
			t.Fatalf("%+v %v", s, err)
		}
		s.Close()
	}
	if _, err = Open(ctx, Source{URL: url, Dahua: &Dahua{Addr: busy.addr, Creds: model.Credentials{Username: "admin", Password: "wrong"}, Recorder: true}}); !errors.Is(err, errLogin) {
		t.Fatalf("got %v", err)
	}
}

// Dahua's protocol is asked only where its port is, for a listed channel.
func TestDahuaTalkWhere(t *testing.T) {
	const live = "rtsp://u:p@h/cam/realmonitor?channel=1&subtype=0"
	for _, c := range []struct {
		vendor            model.Vendor
		channels, channel int
		t                 drivers.Target
		want              string // "" = not asked
	}{
		{model.VendorDahua, 1, 1, drivers.Target{Host: "192.168.1.5"}, "192.168.1.5:37777 0 false"},
		{model.VendorDahua, 8, 5, drivers.Target{Host: "192.168.1.5"}, "192.168.1.5:37777 4 true"},
		{model.VendorDahua, 8, 9, drivers.Target{Host: "192.168.1.5"}, ""},
		{model.VendorDahua, 8, 0, drivers.Target{Host: "192.168.1.5"}, ""},
		{model.VendorDahua, 8, 5, drivers.Target{Host: "127.0.0.1"}, ""},
		{model.VendorDahua, 8, 5, drivers.Target{Host: "127.0.0.1", DahuaPort: 5001}, "127.0.0.1:5001 4 true"},
		{model.VendorHikvision, 1, 1, drivers.Target{Host: "192.168.1.5"}, ""},
	} {
		got := ""
		if d := SourceFor(c.vendor, c.channels, c.channel, c.t, live, live).Dahua; d != nil {
			got = fmt.Sprint(d.Addr, " ", d.Channel, " ", d.Recorder)
		}
		if got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

// A slow stream does not use up the time of Dahua's own protocol, and an
// opening that takes too long says where it was.
func TestDahuaTalkAfterSlowRTSP(t *testing.T) {
	creds := model.Credentials{Username: "admin", Password: "secret"}
	dev := newDahuaDevice(t, creds, "OK")
	url, _ := camera(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	s, err := Open(ctx, Source{URL: url, Dahua: &Dahua{Addr: dev.addr, Creds: creds}})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	ln, err := net.Listen("tcp", "127.0.0.1:0") // answers nothing
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := Open(ctx, Source{URL: "rtsp://" + ln.Addr().String() + "/cam"}); !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "at rtsp") {
		t.Fatalf("got %v", err)
	}
}
