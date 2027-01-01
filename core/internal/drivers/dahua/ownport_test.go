package dahua

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// ownPortDevice answers JSON calls on Dahua's own port, 7 hours ahead of UTC.
type ownPortDevice struct {
	port   int
	refuse bool // the login
	web    int  // the HTTP port it tells
	empty  bool // nothing recorded
	nvr    bool // it has tables of 4 channels, the last without a camera
	logins atomic.Int32
	find   atomic.Value // condition of the last findFile
	ptz    bool         // it can move, but not diagonally
	drop   atomic.Bool  // close the connection at the next PTZ command
	moves  chan string
}

func (d *ownPortDevice) start(t *testing.T) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	d.port = ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go d.serve(c)
		}
	}()
}

func (d *ownPortDevice) serve(c net.Conn) {
	defer c.Close()
	send := func(cmd byte, session, total uint32, body []byte) {
		h := make([]byte, 32)
		h[0] = cmd
		binary.LittleEndian.PutUint32(h[4:], uint32(len(body)))
		binary.LittleEndian.PutUint32(h[16:], total)
		if session != 0 {
			binary.LittleEndian.PutUint32(h[16:], session)
		}
		_, _ = c.Write(append(h, body...))
	}
	pages := 0
	for {
		h := make([]byte, 32)
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		body := make([]byte, binary.LittleEndian.Uint32(h[4:]))
		if _, err := io.ReadFull(c, body); err != nil {
			return
		}
		if h[0] == 0xA0 {
			if len(body) == 0 {
				send(0xB0, 0, 0, []byte("Realm:Login to T\r\nRandom:123\r\n\r\n"))
				continue
			}
			d.logins.Add(1)
			if d.refuse {
				send(0xB0, 0, 0, nil)
				return
			}
			send(0xB0, 77, 0, nil)
			continue
		}
		var req struct {
			ID, Session, Object int64
			Method              string
			Params              struct {
				Condition map[string]any
				Name      string
				Code      string
				Channel   int
				Arg2      int
			}
		}
		if json.Unmarshal(body, &req) != nil || req.Session != 77 || binary.LittleEndian.Uint32(h[24:]) != 77 {
			return
		}
		res := map[string]any{"id": req.ID, "session": 77, "result": true}
		switch req.Method {
		case "global.getCurrentTime":
			res["params"] = map[string]any{"time": time.Now().UTC().Add(7 * time.Hour).Format(wallLayout)}
		case "configManager.getConfig":
			res["params"] = map[string]any{"table": map[string]any{"Enable": true, "Port": d.web}}
			if d.nvr {
				res["params"] = map[string]any{"table": nvrTable(req.Params.Name)}
			}
		case "magicBox.getProductDefinition":
			res["params"] = map[string]any{"definition": 4}
		case "magicBox.getDeviceType":
			res["params"] = map[string]any{"type": "NVR4104"}
		case "LogicDeviceManager.factory.instance":
			res["result"] = 99
		case "LogicDeviceManager.getCameraState":
			res["params"] = map[string]any{"states": []any{map[string]any{"channel": 1, "connectionState": "Unconnect"}}}
		case "ptz.factory.instance":
			res["result"] = 7 + req.Params.Channel
		case "ptz.getCurrentProtocolCaps":
			if !d.ptz || req.Object != int64(7+req.Params.Channel) {
				res["result"] = false
				break
			}
			res["params"] = map[string]any{"caps": map[string]any{"Pan": true, "Tile": true, "UnSupportDirections": []string{"LEFTUP", "RIGHTUP"}}}
		case "ptz.start", "ptz.stop":
			if d.drop.CompareAndSwap(true, false) {
				return
			}
			d.moves <- fmt.Sprintf("%s %d %s %d", req.Method, req.Object, req.Params.Code, req.Params.Arg2)
		case "mediaFileFind.factory.create":
			res["result"] = 4242
		case "mediaFileFind.findFile":
			d.find.Store(req.Params.Condition)
			if d.empty {
				res["result"], res["error"] = false, map[string]any{"code": noFiles}
			}
		case "mediaFileFind.findNextFile":
			infos := []map[string]any{}
			if pages++; pages == 1 && req.Object == 4242 {
				infos = []map[string]any{
					{"StartTime": "2026-12-17 08:00:00", "EndTime": "2026-12-17 09:00:00", "Flags": []string{"Timing"}},
					{"StartTime": "2026-12-17 10:00:00", "EndTime": "2026-12-17 10:05:00", "Flags": []string{"Event"}},
				}
			}
			res["params"] = map[string]any{"found": len(infos), "infos": infos}
		}
		b, _ := json.Marshal(res)
		// In two frames, with a notice before them.
		notice := []byte(`{"id":0,"method":"client.notifyEventStream"}`)
		send(0xF6, 0, uint32(len(notice)), notice)
		send(0xF6, 0, uint32(len(b)), b[:20])
		send(0xF6, 0, uint32(len(b)), b[20:])
	}
}

// withoutCGI is a target whose HTTP answers 404 to everything.
func withoutCGI(t *testing.T, d *ownPortDevice) (drivers.Target, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(404)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	p, _ := strconv.Atoi(u.Port())
	return drivers.Target{Host: "127.0.0.1", Port: p, DahuaPort: d.port, Creds: model.Credentials{Username: "admin", Password: "s3cret"}}, &hits
}

var (
	dayFrom = time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	dayTo   = dayFrom.Add(24 * time.Hour)
)

func TestRecordingsWithoutCGI(t *testing.T) {
	d := &ownPortDevice{}
	d.start(t)
	tg, hits := withoutCGI(t, d)
	for range 2 {
		got, err := Driver{}.Recordings(context.Background(), tg, 3, dayFrom, dayTo)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || !got[0].Start.Equal(dayFrom.Add(8*time.Hour)) || got[0].Event || !got[1].Event {
			t.Fatalf("got %+v", got)
		}
	}
	cond := d.find.Load().(map[string]any)
	if cond["Channel"] != 2.0 || cond["StartTime"] != "2026-12-17 00:00:00" {
		t.Fatalf("asked %v", cond)
	}
	if n := hits.Load(); n != 1 {
		t.Fatalf("CGI asked %d times, want once", n)
	}

	fakeRTSP(t, "admin", "s3cret")
	src, err := Driver{}.PlaybackSource(context.Background(), tg, 1, dayFrom.Add(8*time.Hour), model.StreamMain)
	if err != nil || !strings.Contains(src, "starttime=2026_12_17_08_00_00&") {
		t.Fatalf("source %q, %v", src, err)
	}
}

func TestNothingRecordedWithoutCGI(t *testing.T) {
	d := &ownPortDevice{empty: true}
	d.start(t)
	tg, _ := withoutCGI(t, d)
	got, err := Driver{}.Recordings(context.Background(), tg, 1, dayFrom, dayTo)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// A login refused on the device's own port is tried once: more could lock it.
func TestOwnPortLoginRefusedOnce(t *testing.T) {
	d := &ownPortDevice{refuse: true}
	d.start(t)
	tg, _ := withoutCGI(t, d)
	var wg sync.WaitGroup
	for ch := range 16 { // a whole recorder at once
		wg.Go(func() {
			if _, err := (Driver{}).Recordings(context.Background(), tg, ch+1, dayFrom, dayTo); !errors.Is(err, drivers.ErrUnsupported) {
				t.Errorf("got %v", err)
			}
		})
	}
	wg.Wait()
	if n := d.logins.Load(); n != 1 {
		t.Fatalf("%d logins, want 1", n)
	}
}

// While CGI works the device's own port is asked only for what CGI cannot do.
func TestOwnPortOnlyWhenNeeded(t *testing.T) {
	for _, search := range []bool{true, false} {
		d := &ownPortDevice{}
		d.start(t)
		var clock atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch action := r.URL.Query().Get("action"); {
			case action == "getCurrentTime":
				clock.Add(1)
				_, _ = io.WriteString(w, "result="+time.Now().UTC().Add(7*time.Hour).Format(wallLayout))
			case !search:
				w.WriteHeader(404)
			case action == "factory.create":
				_, _ = io.WriteString(w, "result=1")
			case action == "findNextFile":
				_, _ = io.WriteString(w, "found=0")
			default:
				_, _ = io.WriteString(w, "OK")
			}
		}))
		t.Cleanup(srv.Close)
		u, _ := url.Parse(srv.URL)
		p, _ := strconv.Atoi(u.Port())
		tg := drivers.Target{Host: "127.0.0.1", Port: p, DahuaPort: d.port, Creds: model.Credentials{Username: "admin", Password: "s3cret"}}
		for range 2 {
			got, err := Driver{}.Recordings(context.Background(), tg, 1, dayFrom, dayTo)
			if err != nil || (len(got) == 0) != search {
				t.Fatalf("search %v: %+v, %v", search, got, err)
			}
		}
		if clock.Load() != 2 || search != (d.logins.Load() == 0) {
			t.Fatalf("search %v: CGI clock asked %d times, %d logins", search, clock.Load(), d.logins.Load())
		}
	}
}

func TestFromStreamURL(t *testing.T) {
	for raw, want := range map[string][2]int{
		"rtsp://10.0.0.5:8554/cam/realmonitor?channel=12&subtype=1": {8554, 12},
		"rtsp://10.0.0.5/cam/realmonitor":                           {554, 1},
		"rtsp://10.0.0.5/cam/realmonitor?channel=0":                 {},
		"rtsp://10.0.0.5/live/ch1":                                  {},
		"rtsp://shop.example.com/cam/realmonitor?channel=2":         {554, 2},
		"rtsp://shop.example.com:8554/cam/realmonitor?channel=2":    {}, // forwarded: maybe another device
		"rtsp://203.0.113.5:8554/cam/realmonitor?channel=2":         {},
	} {
		tg, ch, ok := FromStreamURL(drivers.Target{Host: "typed.lan", Port: 554, RTSPURL: raw})
		if ok != (want[1] != 0) || ok && (tg.RTSPPort != want[0] || ch != want[1] || tg.Port != 80 || !strings.Contains(raw, "//"+tg.Host)) {
			t.Errorf("%s: %v %d %+v", raw, ok, ch, tg)
		}
	}
}

func nvrTable(name string) any {
	video := func(c string) any {
		return []any{map[string]any{"Video": map[string]any{"Compression": c, "Width": 1920, "Height": 1080}}}
	}
	ch := func(c string) any { return map[string]any{"MainFormat": video(c), "ExtraFormat": video(c)} }
	switch name {
	case "ChannelTitle":
		return []any{map[string]any{"Name": "Cổng"}, map[string]any{"Name": "Kho"}}
	case "Encode":
		return []any{ch("H.265"), ch("H.264"), ch("H.264"), map[string]any{}}
	}
	return nil
}

// Through a tunnel whose HTTP is sent on to an HTTPS that is not there, the
// channels come over the device's own port.
func TestChannelsOverOwnPort(t *testing.T) {
	fakeRTSP(t, "admin", "s3cret")
	d := &ownPortDevice{nvr: true}
	d.start(t)
	asked := 0
	srv := redirecting(t, "https://192.168.1.108", &asked)
	tg := drivers.Target{Host: "127.0.0.1", Port: portOf(srv), RTSPPort: rtspPort, DahuaPort: d.port, Creds: model.Credentials{Username: "admin", Password: "s3cret"}}
	info, err := Driver{}.Probe(context.Background(), tg)
	if err != nil || !info.NoAPI || info.Model != "NVR4104" {
		t.Fatalf("%+v, %v", info, err)
	}
	ch, err := Driver{}.Channels(context.Background(), tg)
	if err != nil || len(ch) != 4 {
		t.Fatalf("%+v, %v", ch, err)
	}
	if ch[0].Name != "Cổng" || ch[0].Main.Codec != "h265" || ch[0].Main.Width != 1920 || !ch[0].Online {
		t.Errorf("first: %+v", ch[0])
	}
	if ch[1].Online || !ch[2].Online || ch[3].Online {
		t.Errorf("online: %v %v %v", ch[1].Online, ch[2].Online, ch[3].Online)
	}
	// Without tables it is the one channel RTSP tells about.
	d2 := &ownPortDevice{}
	d2.start(t)
	tg.DahuaPort = d2.port
	if ch, err := (Driver{}).Channels(context.Background(), tg); err != nil || len(ch) != 1 {
		t.Fatalf("%+v, %v", ch, err)
	}
}
