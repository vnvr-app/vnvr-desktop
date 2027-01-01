package vnvrmobile

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/link"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// ---- a fake Hikvision camera: ISAPI over HTTP (the real driver talks to
// it) and an RTSP server streaming an H.264 test clip ----

const (
	camUser = "admin"
	camPass = "Test#Pass:1"
)

var tinyJPEG = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0, 0xFF, 0xD9}

func hikFile(t *testing.T, name string) authtest.Reply {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "testdata", "hikvision", name))
	if err != nil {
		t.Fatal(err)
	}
	return authtest.Reply{ContentType: "application/xml", Body: b}
}

type reqLog struct {
	mu   sync.Mutex
	reqs []string
	next http.Handler
}

func (l *reqLog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b))
	l.mu.Lock()
	l.reqs = append(l.reqs, r.Method+" "+r.URL.Path+" "+string(b))
	l.mu.Unlock()
	l.next.ServeHTTP(w, r)
}

func (l *reqLog) find(sub string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, r := range l.reqs {
		if strings.Contains(r, sub) {
			out = append(out, r)
		}
	}
	return out
}

// fakeHik serves a Hikvision IP camera's ISAPI; it returns host and port.
func fakeHik(t *testing.T) (string, int, *reqLog) {
	t.Helper()
	notsupport := hikFile(t, "notsupport.xml")
	notsupport.Status = 403
	files := authtest.Files{
		"/ISAPI/System/deviceInfo":               hikFile(t, "ipc_deviceInfo.xml"),
		"/ISAPI/ContentMgmt/InputProxy/channels": notsupport,
		"/ISAPI/System/Video/inputs/channels":    hikFile(t, "ipc_video_inputs.xml"),
		"/ISAPI/Streaming/channels":              hikFile(t, "ipc_streaming_channels.xml"),
		"/ISAPI/Streaming/channels/101/picture":  {ContentType: "image/jpeg", Body: tinyJPEG},
		"GET /ISAPI/System/time": {ContentType: "application/xml",
			Body: []byte(`<Time><timeMode>NTP</timeMode><localTime>2026-12-17T18:00:00+07:00</localTime></Time>`)},
		"POST /ISAPI/ContentMgmt/search": {ContentType: "application/xml", Body: []byte(`<CMSearchResult><responseStatusStrg>OK</responseStatusStrg><numOfMatches>1</numOfMatches><matchList>
<searchMatchItem><timeSpan><startTime>2026-12-17T08:00:00Z</startTime><endTime>2026-12-17T09:00:00Z</endTime></timeSpan><mediaSegmentDescriptor><metadataDescriptor>recordType.meta.std-cgi.com/timing</metadataDescriptor></mediaSegmentDescriptor></searchMatchItem>
</matchList></CMSearchResult>`)},
		"PUT /ISAPI/PTZCtrl/channels/1/continuous": {ContentType: "application/xml",
			Body: []byte(`<?xml version="1.0" encoding="UTF-8"?><ResponseStatus><statusCode>1</statusCode><statusString>OK</statusString></ResponseStatus>`)},
	}
	log := &reqLog{next: files} // requests that passed authentication
	srv := httptest.NewServer(&authtest.Handler{User: camUser, Pass: camPass, Next: log})
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	p, _ := strconv.Atoi(port)
	return host, p, log
}

// nalus splits an Annex B stream.
func nalus(b []byte) [][]byte {
	var out [][]byte
	for len(b) > 0 {
		i := bytes.Index(b, []byte{0, 0, 1})
		if i < 0 {
			break
		}
		b = b[i+3:]
		j := bytes.Index(b, []byte{0, 0, 1})
		n := b
		if j >= 0 {
			n = b[:j]
			b = b[j:]
		} else {
			b = nil
		}
		n = bytes.TrimRight(n, "\x00")
		if len(n) > 0 {
			out = append(out, n)
		}
	}
	return out
}

// fakeRTSP serves the H.264 test clip in a loop on every path, RTP over
// the RTSP connection (interleaved). It returns its port.
func fakeRTSP(t *testing.T) int {
	t.Helper()
	clip, err := os.ReadFile(filepath.Join("..", "internal", "stream", "testdata", "testsrc.h264"))
	if err != nil {
		t.Fatal(err)
	}
	ns := nalus(clip)
	var sps, pps []byte
	for _, n := range ns {
		switch n[0] & 0x1F {
		case 7:
			sps = n
		case 8:
			pps = n
		}
	}
	if sps == nil || pps == nil {
		t.Fatal("test clip has no SPS/PPS")
	}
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
			go serveRTSP(c, ns, sps, pps)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func serveRTSP(c net.Conn, ns [][]byte, sps, pps []byte) {
	defer c.Close()
	r := bufio.NewReader(c)
	var wmu sync.Mutex
	write := func(b []byte) error {
		wmu.Lock()
		defer wmu.Unlock()
		_, err := c.Write(b)
		return err
	}
	playing := false
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		method, uri := f[0], f[1]
		cseq := ""
		for {
			h, err := r.ReadString('\n')
			if err != nil {
				return
			}
			h = strings.TrimSpace(h)
			if h == "" {
				break
			}
			if k, v, ok := strings.Cut(h, ":"); ok && strings.EqualFold(k, "CSeq") {
				cseq = strings.TrimSpace(v)
			}
		}
		head := "RTSP/1.0 200 OK\r\nCSeq: " + cseq + "\r\n"
		switch method {
		case "DESCRIBE":
			sdp := "v=0\r\no=- 0 0 IN IP4 127.0.0.1\r\ns=test\r\nt=0 0\r\nm=video 0 RTP/AVP 96\r\n" +
				"a=rtpmap:96 H264/90000\r\na=fmtp:96 packetization-mode=1;sprop-parameter-sets=" +
				base64.StdEncoding.EncodeToString(sps) + "," + base64.StdEncoding.EncodeToString(pps) +
				"\r\na=control:trackID=0\r\n"
			u := strings.TrimSuffix(uri, "/") + "/"
			_ = write([]byte(head + "Content-Base: " + u + "\r\nContent-Type: application/sdp\r\nContent-Length: " +
				strconv.Itoa(len(sdp)) + "\r\n\r\n" + sdp))
		case "SETUP":
			_ = write([]byte(head + "Transport: RTP/AVP/TCP;unicast;interleaved=0-1\r\nSession: 12345678;timeout=60\r\n\r\n"))
		case "PLAY":
			_ = write([]byte(head + "Session: 12345678\r\n\r\n"))
			if !playing {
				playing = true
				go sendRTP(write, ns)
			}
		default:
			_ = write([]byte(head + "Session: 12345678\r\n\r\n"))
		}
	}
}

func sendRTP(write func([]byte) error, ns [][]byte) {
	pk := rtp.NewPacketizer(1200, 96, 0x1234, &codecs.H264Payloader{}, rtp.NewRandomSequencer(), 90000)
	var ts uint32
	for {
		for _, n := range ns {
			typ := n[0] & 0x1F
			for _, p := range pk.Packetize(n, 0) {
				p.Timestamp = ts
				p.Marker = typ == 1 || typ == 5
				b, _ := p.Marshal()
				frame := []byte{'$', 0, 0, 0}
				binary.BigEndian.PutUint16(frame[2:], uint16(len(b)))
				if write(append(frame, b...)) != nil {
					return
				}
			}
			if typ == 1 || typ == 5 {
				ts += 3000
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
}

// ---- recorders of what the core hands to native code ----

type gotMedia struct {
	kind    int32
	payload []byte
}

type sinkRec struct {
	mu     sync.Mutex
	media  map[string][]gotMedia
	closed map[string]chan string
}

func newSinkRec() *sinkRec {
	return &sinkRec{media: map[string][]gotMedia{}, closed: map[string]chan string{}}
}

func (s *sinkRec) OnMedia(id string, kind int32, p []byte) {
	s.mu.Lock()
	s.media[id] = append(s.media[id], gotMedia{kind, bytes.Clone(p)})
	s.mu.Unlock()
}
func (s *sinkRec) OnState(string, string)  {}
func (s *sinkRec) OnNotify(string, string) {}
func (s *sinkRec) OnTrackClosed(id, reason string) {
	s.closedCh(id) <- reason
}
func (s *sinkRec) closedCh(id string) chan string {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.closed[id]
	if c == nil {
		c = make(chan string, 1)
		s.closed[id] = c
	}
	return c
}
func (s *sinkRec) get(id string) []gotMedia {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]gotMedia(nil), s.media[id]...)
}

func (s *sinkRec) waitClosed(t *testing.T, id string) string {
	t.Helper()
	select {
	case r := <-s.closedCh(id):
		return r
	case <-time.After(20 * time.Second):
		t.Fatal("track not closed")
		return ""
	}
}

func newDirect(t *testing.T) (*Direct, *sinkRec) {
	d := NewDirect()
	s := newSinkRec()
	d.SetMediaSink(s)
	d.SetListener(s)
	t.Cleanup(d.Close)
	return d, s
}

func addJSON(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func boxType(b []byte) string {
	if len(b) < 8 {
		return ""
	}
	return string(b[4:8])
}

// ---- tests ----

func TestDirectHikvisionLive(t *testing.T) {
	host, port, log := fakeHik(t)
	rtspPort := fakeRTSP(t)
	d, s := newDirect(t)

	res, err := d.Add(addJSON(map[string]any{"id": "cam1", "link": "address", "vendor": "hikvision",
		"host": host, "port": port, "rtspPort": rtspPort, "user": camUser, "password": camPass}))
	if err != nil {
		t.Fatal(err)
	}
	var dev map[string]any
	if err := json.Unmarshal([]byte(res), &dev); err != nil {
		t.Fatal(err)
	}
	if dev["id"] != "cam1" || dev["info"].(map[string]any)["vendor"] != "hikvision" {
		t.Fatalf("device: %s", res)
	}
	if _, ok := dev["reachable"]; ok {
		t.Fatalf("reachable set on a reachable device: %s", res)
	}
	chans := dev["channels"].([]any)
	if len(chans) != 1 || chans[0].(map[string]any)["index"].(float64) != 1 {
		t.Fatalf("channels: %v", chans)
	}
	if caps := fmt.Sprint(dev["capabilities"]); !strings.Contains(caps, "playback") || !strings.Contains(caps, "ptz") {
		t.Fatalf("capabilities: %s", caps)
	}
	if strings.Contains(res, camPass) {
		t.Fatal("password in the device JSON")
	}
	var list struct{ Devices []model.Device }
	if err := json.Unmarshal([]byte(d.List()), &list); err != nil || len(list.Devices) != 1 {
		t.Fatalf("list: %s", d.List())
	}

	id, err := d.LiveOpen("cam1", 1, "sub")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for len(s.get(id)) < 4 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	got := s.get(id)
	if len(got) < 4 {
		t.Fatalf("media: %d messages", len(got))
	}
	if got[0].kind != KindMime || !strings.Contains(string(got[0].payload), "avc1.") {
		t.Fatalf("first: kind %c %q", got[0].kind, got[0].payload)
	}
	if got[1].kind != KindEnd || boxType(got[1].payload) != "ftyp" || !bytes.Contains(got[1].payload, []byte("moov")) {
		t.Fatalf("init segment: kind %c type %q", got[1].kind, boxType(got[1].payload))
	}
	for _, m := range got[2:] {
		if m.kind != KindEnd || boxType(m.payload) != "moof" || !bytes.Contains(m.payload, []byte("mdat")) {
			t.Fatalf("fragment: kind %c type %q", m.kind, boxType(m.payload))
		}
	}
	if err := d.CloseTrack(id); err != nil {
		t.Fatal(err)
	}
	if r := s.waitClosed(t, id); r != "" {
		t.Fatalf("closed by the app, reason %q", r)
	}
	if err := d.CloseTrack(id); !errors.Is(err, ErrTrackNotFound) {
		t.Fatalf("second close: %v", err)
	}

	// snapshot.get
	out, err := d.Call("snapshot.get", `{"deviceId":"cam1","channel":1}`)
	if err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Mime string
		Data []byte
	}
	if json.Unmarshal([]byte(out), &snap) != nil || snap.Mime != "image/jpeg" || !bytes.Equal(snap.Data, tinyJPEG) {
		t.Fatalf("snapshot: %s", out)
	}

	// recordings.search: device wall clock 08:00Z at +07:00 is 01:00 UTC.
	out, err = d.Call("recordings.search", `{"deviceId":"cam1","channel":1,"from":"2026-12-17T00:00:00Z","to":"2026-12-18T00:00:00Z"}`)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"recordings":[{"start":"2026-12-17T01:00:00Z","end":"2026-12-17T02:00:00Z","event":false}]}`; out != want {
		t.Fatalf("recordings:\n got %s\nwant %s", out, want)
	}

	// playback.open at 4x goes through the speed proxy and plays.
	pid, err := d.PlaybackOpen(`{"deviceId":"cam1","channel":1,"start":"2026-12-17T01:00:00Z","stream":"main","speed":4}`)
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(15 * time.Second)
	for len(s.get(pid)) < 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := s.get(pid); len(got) < 3 || got[0].kind != KindMime || boxType(got[1].payload) != "ftyp" || boxType(got[2].payload) != "moof" {
		t.Fatalf("playback media: %d messages", len(got))
	}
	_ = d.CloseTrack(pid)
	s.waitClosed(t, pid)

	// ptz.move, then the dead-man stops the head.
	if _, err := d.Call("ptz.move", `{"deviceId":"cam1","channel":1,"pan":0.5,"tilt":0,"zoom":0}`); err != nil {
		t.Fatal(err)
	}
	if r := log.find("<pan>50</pan>"); len(r) != 1 {
		t.Fatalf("move requests: %v", r)
	}
	time.Sleep(ptzDeadman + 300*time.Millisecond)
	if r := log.find("<pan>0</pan>"); len(r) != 1 {
		t.Fatalf("dead-man stop: %v", r)
	}

	// Removing the device ends it.
	d.Remove("cam1")
	if _, err := d.LiveOpen("cam1", 1, "main"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("after remove: %v", err)
	}
}

func TestDirectAutoVendorAndAuth(t *testing.T) {
	host, port, _ := fakeHik(t)
	d, _ := newDirect(t)
	// No vendor: Hikvision is tried first and recognises the camera.
	res, err := d.Add(addJSON(map[string]any{"host": fmt.Sprintf("http://%s:%d/", host, port), "user": camUser, "password": camPass}))
	if err != nil {
		t.Fatal(err)
	}
	var dev model.Device
	if json.Unmarshal([]byte(res), &dev) != nil || dev.ID == "" || dev.Info.Vendor != model.VendorHikvision || dev.Port != port {
		t.Fatalf("auto: %s", res)
	}
	_, err = d.Add(addJSON(map[string]any{"vendor": "hikvision", "host": host, "port": port, "user": camUser, "password": "wrong"}))
	if !errors.Is(err, ErrDeviceAuth) || ErrorCode(err.Error()) != "device_auth" {
		t.Fatalf("wrong password: %v (code %q)", err, ErrorCode(fmt.Sprint(err)))
	}
}

func TestDirectOfflineCached(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close() // nothing listens there
	d, s := newDirect(t)
	in := map[string]any{"id": "nvr", "vendor": "dahua", "host": "127.0.0.1", "port": port, "user": "u", "password": "p"}
	if _, err := d.Add(addJSON(in)); !errors.Is(err, ErrUnreachable) || ErrorCode(err.Error()) != "unreachable" {
		t.Fatalf("offline: %v", err)
	}
	in["cached"] = model.Device{ID: "nvr", Name: "Shop NVR", Info: model.DeviceInfo{Vendor: model.VendorDahua, ChannelCount: 2},
		Channels: []model.Channel{{Index: 1, Name: "Door"}, {Index: 2, Name: "Yard"}}}
	res, err := d.Add(addJSON(in))
	if err != nil {
		t.Fatal(err)
	}
	var dev struct {
		model.Device
		Reachable *bool `json:"reachable"`
	}
	if json.Unmarshal([]byte(res), &dev) != nil || dev.Reachable == nil || *dev.Reachable || dev.Name != "Shop NVR" ||
		len(dev.Channels) != 2 || !strings.Contains(fmt.Sprint(dev.Capabilities), "playback") {
		t.Fatalf("cached: %s", res)
	}
	// Its live view fails on the sink, not on open.
	id, err := d.LiveOpen("nvr", 2, "main")
	if err != nil {
		t.Fatal(err)
	}
	reason := s.waitClosed(t, id)
	got := s.get(id)
	if reason == "" || len(got) != 1 || got[0].kind != KindError || string(got[0].payload) != reason {
		t.Fatalf("offline live: reason %q media %v", reason, got)
	}
	if strings.Contains(reason, "u:p@") {
		t.Fatalf("credentials in the reason: %q", reason)
	}
}

// A known camera whose web interface hangs but whose video port answers is
// not offline, and its video does not wait for the web interface.
func TestDirectSlowCached(t *testing.T) {
	listen := func() int { // takes connections, answers nothing
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
		return ln.Addr().(*net.TCPAddr).Port
	}
	d, _ := newDirect(t)
	began := time.Now()
	res, err := d.Add(addJSON(map[string]any{"id": "cam", "vendor": "dahua", "host": "127.0.0.1", "port": listen(), "rtspPort": listen(), "user": "u", "password": "p",
		"cached": model.Device{ID: "cam", Name: "Gate", Info: model.DeviceInfo{Vendor: model.VendorDahua, ChannelCount: 1}, Channels: []model.Channel{{Index: 1, Name: "Gate", Online: true}}}}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res, `"reachable":false`) || !strings.Contains(res, `"Gate"`) {
		t.Fatalf("got %s", res)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestDirectValidation(t *testing.T) {
	d, _ := newDirect(t)
	for _, in := range []string{
		`{"link":"p2p","serial":"ab"}`,
		`{"link":"p2p","vendor":"hikvision","serial":"ABCDEF123456"}`,
		`{"link":"carrier-pigeon","host":"1.2.3.4"}`,
		`{"vendor":"acme","host":"1.2.3.4"}`,
		`{"host":""}`,
		`{"host":"1.2.3.4","port":70000}`,
		`{"id":"a/b","host":"1.2.3.4"}`,
		`not json`,
	} {
		if _, err := d.Add(in); !errors.Is(err, ErrInvalid) || ErrorCode(err.Error()) != "invalid" {
			t.Errorf("%s: %v", in, err)
		}
	}
	if _, err := d.LiveOpen("nope", 1, "main"); !errors.Is(err, ErrDeviceNotFound) || ErrorCode(err.Error()) != "device_not_found" {
		t.Errorf("unknown device: %v", err)
	}
	if _, err := d.LiveOpen("nope", 1, "hd"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad stream: %v", err)
	}
	if _, err := d.Call("events.snapshot", `{"id":1}`); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown method: %v", err)
	}
	if _, err := d.PlaybackOpen(`{"deviceId":"x","channel":1,"start":"2026-01-01T00:00:00Z","speed":3}`); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad speed: %v", err)
	}
	if _, err := d.Call("recordings.search", `{"deviceId":"x","channel":1,"from":"2026-01-02T00:00:00Z","to":"2026-01-01T00:00:00Z"}`); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad span: %v", err)
	}
	if got := d.List(); got != `{"devices":[]}` {
		t.Errorf("empty list: %s", got)
	}
}

func TestVendorAliases(t *testing.T) {
	for in, want := range map[string]model.Vendor{"KBVision": model.VendorDahua, "imou": model.VendorDahua,
		"HiLook": model.VendorHikvision, "xmeye": model.VendorONVIF, "": ""} {
		if v, err := vendorOf(in); err != nil || v != want {
			t.Errorf("%q: %q %v", in, v, err)
		}
	}
	dd, err := normalize(&directInput{Link: "p2p", Vendor: "kbvision", Serial: " 7m0a 2b3c4d5e "})
	if err != nil || dd.dev.CloudSerial != "7M0A2B3C4D5E" || dd.dev.Link != model.LinkDahuaP2P || dd.dev.Info.Vendor != model.VendorDahua {
		t.Fatalf("p2p: %+v %v", dd, err)
	}
	dd, err = normalize(&directInput{Host: "cam.example-ddns.net:8080", RTSPPort: 10554})
	if err != nil || dd.dev.Host != "cam.example-ddns.net" || dd.dev.Port != 8080 || dd.rtspPort != 10554 {
		t.Fatalf("host:port: %+v %v", dd, err)
	}
}

func TestSourceRewrites(t *testing.T) {
	tg := drivers.Target{Host: "cam.example.net", RTSPPort: 10554}
	if got := withRTSPPort("rtsp://u:p@cam.example.net:554/Streaming/Channels/101", tg); got != "rtsp://u:p@cam.example.net:10554/Streaming/Channels/101" {
		t.Errorf("rtsp port: %s", got)
	}
	if got := withRTSPPort("rtsp://u:p@cam.example.net:554/x", drivers.Target{Host: "cam.example.net"}); got != "rtsp://u:p@cam.example.net:554/x" {
		t.Errorf("no rtsp port: %s", got)
	}
	via := "onvif://u:p@cam.example.net:8899?subtype=0"
	if got := talk.SameHost("rtsp://u:p@192.168.1.64:554/profile1", via); got != "rtsp://u:p@cam.example.net:554/profile1" {
		t.Errorf("private host: %s", got)
	}
	if got := talk.SameHost("rtsp://u:p@203.0.113.9/profile1", via); got != "rtsp://u:p@203.0.113.9/profile1" {
		t.Errorf("public host: %s", got)
	}
}

func TestFragmentWriter(t *testing.T) {
	box := func(typ string, n int) []byte {
		b := make([]byte, 8+n)
		binary.BigEndian.PutUint32(b, uint32(8+n))
		copy(b[4:], typ)
		return b
	}
	var stream []byte
	for _, b := range [][]byte{box("ftyp", 4), box("moov", 30), box("moof", 10), box("mdat", 100), box("moof", 12), box("mdat", 7)} {
		stream = append(stream, b...)
	}
	for _, step := range []int{1, 3, 7, 50, len(stream)} {
		var got [][]byte
		w := &fragmentWriter{emit: func(b []byte) { got = append(got, bytes.Clone(b)) }}
		for i := 0; i < len(stream); i += step {
			if _, err := w.Write(stream[i:min(i+step, len(stream))]); err != nil {
				t.Fatal(err)
			}
		}
		if len(got) != 3 || len(got[0]) != 12+38 || boxType(got[1]) != "moof" || len(got[1]) != 18+108 || len(got[2]) != 20+15 {
			t.Fatalf("step %d: %d segments", step, len(got))
		}
	}
}

type fakeP2P struct {
	asked string
	err   error
}

func (f *fakeP2P) Check(string, model.Credentials) error   { f.asked = "new"; return f.err }
func (f *fakeP2P) Recheck(string, model.Credentials) error { f.asked = "known"; return f.err }

// A device the app already has is asked in the order it worked with, and a
// refusal that is not about the password is not blamed on it.
func TestCheckP2P(t *testing.T) {
	in := directInput{Link: "p2p", Serial: "ABCD1234EFGH5678"}
	for _, c := range []struct {
		cached *model.Device
		asked  string
	}{{nil, "new"}, {&model.Device{}, "new"}, {&model.Device{Info: model.DeviceInfo{Vendor: model.VendorDahua}}, "known"}} {
		in.Cached = c.cached
		dd, err := normalize(&in)
		if err != nil {
			t.Fatal(err)
		}
		f := &fakeP2P{}
		if err := checkP2P(f, dd); err != nil || f.asked != c.asked {
			t.Errorf("cached %+v: asked as %s, %v", c.cached, f.asked, err)
		}
	}
	for from, code := range map[error]string{drivers.ErrAuth: "device_auth", drivers.ErrLocked: "device_locked", link.ErrNotFound: "p2p_not_found",
		link.ErrRefused: "p2p_refused", link.ErrLogin: "p2p_login", link.ErrSignIn: "p2p_sign_in", link.ErrNoPath: "p2p_no_path"} {
		err := checkP2P(&fakeP2P{err: from}, &directDevice{})
		if err == nil || ErrorCode(err.Error()) != code {
			t.Errorf("%v: %v", from, err)
		}
	}
}

// What a device wants is saved for the next start of the app, and a file named
// before or after the first P2P device is used alike.
func TestRememberP2P(t *testing.T) {
	d := NewDirect()
	defer d.Close()
	path := filepath.Join(t.TempDir(), "p2p-ways.json")
	d.RememberP2P(path)
	if _, err := d.p2pManager(); err != nil {
		t.Fatal(err)
	}
	d.RememberP2P(path)
}

// A camera added by its rtsp:// link: the login in it is used, never kept in
// what the app gets back, and its video plays.
func TestDirectStreamAddress(t *testing.T) {
	d, s := newDirect(t)
	port := fakeRTSP(t)
	link := fmt.Sprintf("rtsp://admin:p%%40ss-word@127.0.0.1:%d/Streaming/Channels/101?a=b", port)
	out, err := d.Add(addJSON(map[string]any{"id": "r1", "link": "address", "vendor": "rtsp", "rtspUrl": link, "name": "Gate"}))
	if err != nil {
		t.Fatal(err)
	}
	var dev model.Device
	if err := json.Unmarshal([]byte(out), &dev); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "ss-word") || dev.RTSPURL != fmt.Sprintf("rtsp://127.0.0.1:%d/Streaming/Channels/101?a=b", port) ||
		dev.Host != "127.0.0.1" || dev.Port != port || len(dev.Channels) != 1 || dev.Channels[0].Name != "Gate" || len(dev.Capabilities) != 0 {
		t.Fatalf("device: %s", out)
	}
	if c := d.devices["r1"].creds; c.Username != "admin" || c.Password != "p@ss-word" {
		t.Errorf("login not taken from the link")
	}
	id, err := d.LiveOpen("r1", 1, "sub")
	if err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(10 * time.Second)
	for len(s.get(id)) < 3 && time.Now().Before(until) {
		time.Sleep(20 * time.Millisecond)
	}
	if len(s.get(id)) < 3 {
		t.Fatal("no video")
	}

	// A login given beside the link wins; bad links are refused without repeating them.
	dd, err := normalize(&directInput{Vendor: "rtsp", RTSPURL: link, User: "me", Password: "mine"})
	if err != nil || dd.creds.Username != "me" || dd.creds.Password != "mine" {
		t.Errorf("login beside the link: %v", err)
	}
	for _, in := range []directInput{{Vendor: "rtsp"}, {Vendor: "rtsp", RTSPURL: "http://a:secret@h/x"}, {Vendor: "onvif", Host: "h", RTSPURL: link}} {
		if _, err := normalize(&in); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "secret") {
			t.Errorf("%+v: %v", in, err)
		}
	}
}
