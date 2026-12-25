package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image/jpeg"
	"net"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/aitest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// With Hello.Lab every analysed frame comes back with its tracks (boxes in
// 0..1) and the object carries crops of the car.
func TestLabFramesAndPictures(t *testing.T) {
	addr := serve(t)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "secret", Channel: "lab", FPS: 5, Clock: "media", Start: start, Format: "ppm", Lab: true})
	go func() {
		w := bufio.NewWriter(c)
		for i := 0; i < 15; i++ {
			x := float32(10 + i*15)
			_ = vision.WritePPM(w, aitest.Frame(320, 240, aitest.Object{Box: vision.Box{X1: x, Y1: 100, X2: x + 70, Y2: 140}, Level: 240}))
		}
		_ = w.Flush()
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(nil, proto.MaxLine)
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var frames []proto.Frame
	var obj proto.Message
	for sc.Scan() {
		var m proto.Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		switch m.Type {
		case proto.TypeFrame:
			frames = append(frames, *m.Frame)
		case proto.TypeObject:
			obj = m
		}
	}
	if len(frames) != 15 || frames[0].W != 320 || !frames[3].T.Equal(start.Add(600*time.Millisecond)) {
		t.Fatalf("%d frames, first %+v", len(frames), frames)
	}
	var seen bool
	for _, f := range frames {
		for _, tr := range f.Tracks {
			seen = true
			if tr.Class != "car" || tr.Box[0] < 0 || tr.Box[2] > 1 || tr.Box[1] < 0.3 || tr.Box[3] > 0.7 {
				t.Fatalf("track %+v", tr)
			}
		}
	}
	if !seen {
		t.Fatal("no track in any frame")
	}
	if obj.Type != proto.TypeObject || len(obj.JPEGs) == 0 || len(obj.JPEGs) > 3 {
		t.Fatalf("object %d pictures", len(obj.JPEGs))
	}
	img, err := jpeg.Decode(bytes.NewReader(obj.JPEGs[0]))
	if err != nil || img.Bounds().Dx() < 70 || img.Bounds().Dx() > 140 {
		t.Fatalf("crop %v %v", img.Bounds(), err)
	}
}

// Without Lab nothing changes: no frame lines.
func TestNoLabNoFrames(t *testing.T) {
	addr := serve(t)
	c, _ := net.Dial("tcp", addr)
	defer c.Close()
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "secret", FPS: 5, Clock: "media", Format: "ppm"})
	go func() {
		w := bufio.NewWriter(c)
		for i := 0; i < 5; i++ {
			_ = vision.WritePPM(w, aitest.Frame(320, 240, aitest.Object{Box: vision.Box{X1: 10, Y1: 100, X2: 80, Y2: 140}, Level: 240}))
		}
		_ = w.Flush()
		_ = c.(*net.TCPConn).CloseWrite()
	}()
	sc := bufio.NewScanner(c)
	sc.Buffer(nil, proto.MaxLine)
	for sc.Scan() {
		var m proto.Message
		_ = json.Unmarshal(sc.Bytes(), &m)
		if m.Type == proto.TypeFrame || len(m.JPEGs) > 0 {
			t.Fatalf("lab output without Lab: %+v", m.Type)
		}
	}
}

// A file path the sidecar cannot open is refused with an error line.
func TestLabPathMissing(t *testing.T) {
	a := serve(t)
	c, _ := net.Dial("tcp", a)
	defer c.Close()
	_ = json.NewEncoder(c).Encode(proto.Hello{V: 1, Token: "secret", FPS: 5, Clock: "media", Path: "/no/such/file.mp4", Lab: true})
	sc := bufio.NewScanner(c)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if !sc.Scan() {
		t.Fatal("no answer")
	}
	var m proto.Message
	_ = json.Unmarshal(sc.Bytes(), &m)
	if m.Type != proto.TypeError {
		t.Fatalf("got %+v", m)
	}
}

func TestCropMargins(t *testing.T) {
	img := vision.NewRGB(100, 50)
	c := crop(img, [4]float32{90, 40, 100, 50}) // at the corner: clipped
	if c == nil || c.W > 26 || c.H > 26 || c.W < 10 {
		t.Fatalf("crop %+v", c)
	}
	if crop(img, [4]float32{10, 10, 10, 20}) != nil {
		t.Fatal("empty box must give no crop")
	}
}
