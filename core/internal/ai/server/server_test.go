package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

func serve(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	eng := &pipeline.Engine{NewDetector: func() pipeline.Detector { return aitest.Detector{} }, StatsEvery: -1}
	s := &Server{Token: "secret", Engine: eng, Provider: "cpu", Model: "fake"}
	done := make(chan struct{})
	go func() { defer close(done); _ = s.Serve(ctx, ln) }()
	t.Cleanup(func() { cancel(); <-done })
	return ln.Addr().String()
}

func TestRejectsBadToken(t *testing.T) {
	addr := serve(t)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "wrong", FPS: 5, Format: "ppm"})
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := c.Read(make([]byte, 1))
	if n != 0 || err == nil {
		t.Fatal("server answered a wrong token")
	}
}

func TestChannelRoundTrip(t *testing.T) {
	addr := serve(t)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "secret", Channel: "t", FPS: 5, Clock: "media", Start: start, Format: "ppm"})
	go func() {
		w := bufio.NewWriter(c)
		for i := 0; i < 15; i++ { // 3 s of a car driving by
			x := float32(10 + i*15)
			_ = vision.WritePPM(w, aitest.Frame(320, 240, aitest.Object{Box: vision.Box{X1: x, Y1: 100, X2: x + 70, Y2: 140}, Level: 240}))
		}
		_ = w.Flush()
		_ = c.(*net.TCPConn).CloseWrite() // end of stream: open appearances end
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(nil, proto.MaxLine)
	var msgs []proto.Message
	for sc.Scan() {
		var m proto.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, m)
	}
	if len(msgs) < 3 || msgs[0].Type != proto.TypeReady || msgs[0].Model != "fake" {
		t.Fatalf("messages %+v", msgs)
	}
	s, done := msgs[1], msgs[len(msgs)-1]
	var e, obj proto.Message
	for _, m := range msgs {
		switch m.Type {
		case proto.TypeEnd:
			e = m
		case proto.TypeObject:
			obj = m
		}
	}
	// The car moved across the frame: one object, no lines, so it passed.
	if obj.Kind != "vehicle" || obj.Class != "car" || obj.Dir != proto.DirPass || !obj.Start.Equal(start) {
		t.Fatalf("object %+v", obj)
	}
	if done.Type != proto.TypeDone || done.Frames != 15 || !done.End.Equal(start.Add(14*200*time.Millisecond)) {
		t.Fatalf("done %+v", done)
	}
	if s.Type != proto.TypeStart || s.Kind != "vehicle" || s.Class != "car" || !s.Start.Equal(start) || len(s.JPEG) == 0 {
		t.Fatalf("start %+v", s)
	}
	if e.Type != proto.TypeEnd || e.Key != s.Key || !e.End.Equal(start.Add(14*200*time.Millisecond)) {
		t.Fatalf("end %+v", e)
	}
}

// A scan at speed 4 with an end: frames are 4x apart in recording time and
// the channel stops at End even though the video goes on.
func TestScanSpeedAndEnd(t *testing.T) {
	addr := serve(t)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	// FPS 8 at speed 4: 2 frames per second of recording, 500 ms apart.
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "secret", Channel: "t", FPS: 8, Speed: 4, Clock: "media", Start: start, End: start.Add(5 * time.Second), Format: "ppm"})
	go func() {
		w := bufio.NewWriter(c)
		for i := 0; i < 40; i++ {
			x := float32(10 + i*6)
			_ = vision.WritePPM(w, aitest.Frame(320, 240, aitest.Object{Box: vision.Box{X1: x, Y1: 100, X2: x + 70, Y2: 140}, Level: 240}))
		}
		_ = w.Flush()
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(nil, proto.MaxLine)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var last proto.Message
	var starts int
	for sc.Scan() {
		var m proto.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m.Type == proto.TypeStart {
			starts++
		}
		last = m
		if m.Type == proto.TypeDone {
			break
		}
	}
	if last.Type != proto.TypeDone || last.Frames != 10 || !last.End.Equal(start.Add(4500*time.Millisecond)) || starts != 1 {
		t.Fatalf("done %+v, %d starts", last, starts)
	}
}

// Hello.Tracks sends what is in view every analysed frame, boxes normalised.
func TestTracksWhenAsked(t *testing.T) {
	c, err := net.Dial("tcp", serve(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "secret", Channel: "t", FPS: 5, Clock: "media", Start: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC), Format: "ppm", Tracks: true})
	go func() {
		w := bufio.NewWriter(c)
		for i := 0; i < 10; i++ {
			x := float32(10 + i*15)
			_ = vision.WritePPM(w, aitest.Frame(320, 240, aitest.Object{Box: vision.Box{X1: x, Y1: 100, X2: x + 70, Y2: 140}, Level: 240}))
		}
		_ = w.Flush()
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(nil, proto.MaxLine)
	frames, boxed := 0, 0
	for sc.Scan() {
		var m proto.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m.Type != proto.TypeTracks {
			continue
		}
		frames++
		for _, b := range m.Boxes {
			boxed++
			if b.Class != "car" || b.Box[0] < 0 || b.Box[2] > 1 || b.Box[2] <= b.Box[0] || b.Box[3] > 1 {
				t.Fatalf("box %+v", b)
			}
		}
	}
	if frames != 10 || boxed == 0 {
		t.Fatalf("%d tracks lines with %d boxes", frames, boxed)
	}
}

// The video goes on past End, so the server closes with input it never read.
// That must not reset the connection: a reader that is a little behind still
// gets the last messages.
func TestDoneReachesSlowReader(t *testing.T) {
	c, err := net.Dial("tcp", serve(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "secret", Channel: "t", FPS: 8, Speed: 4, Clock: "media", Start: start, End: start.Add(5 * time.Second), Format: "ppm"})
	go func() {
		w := bufio.NewWriter(c)
		for i := 0; i < 200; i++ {
			x := float32(10 + i%40*6)
			if vision.WritePPM(w, aitest.Frame(320, 240, aitest.Object{Box: vision.Box{X1: x, Y1: 100, X2: x + 70, Y2: 140}, Level: 240})) != nil {
				return
			}
		}
		_ = w.Flush()
	}()
	time.Sleep(500 * time.Millisecond)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	sc := bufio.NewScanner(c)
	sc.Buffer(nil, proto.MaxLine)
	var last proto.Message
	for sc.Scan() {
		if err := json.Unmarshal(sc.Bytes(), &last); err != nil {
			t.Fatal(err)
		}
		if last.Type == proto.TypeDone {
			return
		}
	}
	t.Fatalf("no done message: last %q, %v", last.Type, sc.Err())
}
