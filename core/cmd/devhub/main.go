// Command devhub is a VNVR Hub for testing the mobile app on a LAN without cameras:
// an in-process relay (reachable on the LAN), the real pairing server and peer
// manager, and test-pattern cameras encoded by ffmpeg as fMP4. Pairings are
// accepted automatically (the SAS is printed). Not for production.
//
//	go run ./cmd/devhub -lan 192.168.1.182
package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/vnvr-app/vnvr-desktop/core/internal/app"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/hubtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairing"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/peer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

type tracks struct {
	mu sync.Mutex
	m  map[string]app.TrackInfo
	n  int
}

func (f *tracks) Track(id string) (app.TrackInfo, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.m[id]
	return t, ok
}
func (f *tracks) TracksOf(s uint64) []app.TrackInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []app.TrackInfo
	for _, t := range f.m {
		if t.Session == s {
			out = append(out, t)
		}
	}
	return out
}
func (f *tracks) CloseTrack(id string, _ uint64) { f.mu.Lock(); delete(f.m, id); f.mu.Unlock() }
func (f *tracks) add(t app.TrackInfo) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	t.ID = fmt.Sprintf("t%d", f.n)
	f.m[t.ID] = t
	return t.ID
}

// ---- media: ffmpeg test pattern → fMP4 (init, then moof+mdat per fragment) ----

type media struct{}

// running holds the encoders, for the /cut control.
var running sync.Map

type ffStream struct {
	cmd  *exec.Cmd
	r    *bufio.Reader
	init []byte
	sent bool
}

// Stream names are "<channel>/<main|sub>/<live|pb>".
func (media) MSE(ctx context.Context, name, _ string) (stream.MSEStream, error) {
	parts := strings.Split(name, "/")
	ch, kind, mode := parts[0], parts[1], parts[2]
	size := "640x360"
	if kind == "main" {
		size = "1280x720"
	}
	src := fmt.Sprintf("testsrc2=size=%s:rate=25", size)
	if mode == "pb" {
		src = fmt.Sprintf("smptebars=size=%s:rate=25", size)
	}
	hue := map[string]string{"1": "0", "2": "90", "3": "180", "4": "270"}[ch]
	tone := map[string]string{"1": "440", "2": "550", "3": "660", "4": "880"}[ch]
	args := []string{"-loglevel", "error", "-re", "-f", "lavfi", "-i", src,
		"-f", "lavfi", "-i", "sine=frequency=" + tone + ":beep_factor=2:sample_rate=8000,volume=0.1", "-vf", "hue=h=" + hue}
	// Sound as cameras send it: G.711 arrives as 8 kHz FLAC (odd channels), or AAC (even).
	if ch == "2" || ch == "4" {
		args = append(args, "-c:a", "aac", "-ar", "16000", "-b:a", "32k")
	} else {
		args = append(args, "-c:a", "flac", "-sample_fmt", "s16", "-frame_size", "1024", "-strict", "-2")
	}
	args = append(args,
		"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-profile:v", "high", "-pix_fmt", "yuv420p",
		"-g", "50", "-bf", "0", "-f", "mp4", "-movflags", "frag_keyframe+empty_moov+default_base_moof", "-frag_duration", "40000", "pipe:1")
	cmd := exec.Command("ffmpeg", args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	running.Store(cmd, true)
	s := &ffStream{cmd: cmd, r: bufio.NewReaderSize(out, 1<<20)}
	// Init segment: ftyp + moov.
	for {
		b, typ, err := s.box()
		if err != nil {
			s.Close()
			return nil, err
		}
		s.init = append(s.init, b...)
		if typ == "moov" {
			break
		}
	}
	return s, nil
}

func (s *ffStream) box() ([]byte, string, error) {
	h := make([]byte, 8)
	if _, err := io.ReadFull(s.r, h); err != nil {
		return nil, "", err
	}
	n := binary.BigEndian.Uint32(h)
	b := make([]byte, n)
	copy(b, h)
	if _, err := io.ReadFull(s.r, b[8:]); err != nil {
		return nil, "", err
	}
	return b, string(h[4:8]), nil
}

func (s *ffStream) Mime() string { return `video/mp4; codecs="avc1.64001f"` }
func (s *ffStream) Next(ctx context.Context) ([]byte, error) {
	if !s.sent {
		s.sent = true
		return s.init, nil
	}
	var frag []byte
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		b, typ, err := s.box()
		if err != nil {
			return nil, err
		}
		frag = append(frag, b...)
		if typ == "mdat" {
			return frag, nil
		}
	}
}
func (s *ffStream) Close() { running.Delete(s.cmd); _ = s.cmd.Process.Kill(); _ = s.cmd.Wait() }

// ---- LAN proxy for the loopback test relay ----

func proxy(listen, to string) {
	l, err := net.Listen("tcp", listen)
	if err != nil {
		log.Fatal(err)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			d, err := net.Dial("tcp", to)
			if err != nil {
				c.Close()
				return
			}
			go func() { _, _ = io.Copy(d, c); d.Close() }()
			_, _ = io.Copy(c, d)
			c.Close()
		}()
	}
}

func main() {
	lan := flag.String("lan", "", "LAN IPv4 of this machine (required)")
	relayPort := flag.Int("relay-port", 8777, "LAN port for the relay")
	dir := flag.String("dir", os.TempDir(), "where to keep hub.db and key")
	viaNode := flag.String("node-proxy", "", "path to lanproxy.mjs: listen on loopback and let node (allowed by the macOS firewall) take LAN connections")
	roleName := flag.String("role", "owner", "role of the phones that pair: owner, operator or viewer")
	control := flag.String("control", "", "loopback address of the test controls, e.g. 127.0.0.1:8779 (control.go)")
	noPictures := flag.Bool("no-pictures", false, "the single cameras give no still picture, as RTSP links")
	flag.Parse()
	if *lan == "" {
		log.Fatal("-lan is required")
	}
	role := proto.Role(*roleName)
	if !role.Valid() {
		log.Fatal("-role is owner, operator or viewer")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	relay := hubtest.NewRelay()
	defer relay.Close()
	relayLAN := fmt.Sprintf("ws://%s:%d", *lan, *relayPort)
	var kids []*exec.Cmd
	defer func() {
		for _, k := range kids {
			_ = k.Process.Kill()
		}
	}()
	nodeProxy := func(port int, to string) {
		h, p, _ := net.SplitHostPort(to)
		k := exec.Command("node", *viaNode, *lan, fmt.Sprint(port), h, p)
		k.Stdout, k.Stderr = os.Stderr, os.Stderr
		if err := k.Start(); err != nil {
			log.Fatal(err)
		}
		kids = append(kids, k)
	}
	if *viaNode != "" {
		nodeProxy(*relayPort, strings.TrimPrefix(relay.URL, "ws://"))
	} else {
		go proxy(fmt.Sprintf("%s:%d", *lan, *relayPort), strings.TrimPrefix(relay.URL, "ws://"))
	}

	st, err := store.OpenSQLite(ctx, filepath.Join(*dir, "devhub.db"))
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()
	keyPath := filepath.Join(*dir, "devhub.key")
	var key ed25519.PrivateKey
	if b, err := os.ReadFile(keyPath); err == nil && len(b) == ed25519.PrivateKeySize {
		key = b
	} else {
		_, key, _ = ed25519.GenerateKey(rand.Reader)
		_ = os.WriteFile(keyPath, key, 0o600)
	}

	tr := &tracks{m: map[string]app.TrackInfo{}}
	srv := rpc.NewServer(rpc.ServerOptions{Token: "x"})
	defer srv.Close()
	chans := []model.Channel{}
	for i := 1; i <= 4; i++ {
		chans = append(chans, model.Channel{Index: i, Name: []string{"", "Cổng", "Sân", "Kho", "Bếp"}[i], Online: true, HasPTZ: i == 1,
			Main: model.StreamInfo{Codec: "h264", Width: 1280, Height: 720}, Sub: model.StreamInfo{Codec: "h264", Width: 640, Height: 360}})
	}
	dev := model.Device{ID: "nvr1", Name: "NVR Nhà", Host: "192.0.2.10", Port: 80, Info: model.DeviceInfo{Vendor: "dahua", Model: "DHI-NVR4104", ChannelCount: 4},
		Channels: chans, Capabilities: []string{"playback", "ptz", "talk"}}
	lib := newLibrary(dev)
	srv.Handle("devices.list", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		return lib.list(), nil
	})
	open := func(x *rpc.Session, dev string, ch int, kind string, pb bool) (any, error) {
		if lib.deaf() {
			return nil, rpc.NewError(rpc.CodeUnreachable, "The device did not answer")
		}
		if kind == "" {
			kind = "sub"
		}
		mode := "live"
		if pb {
			mode = "pb"
		}
		id := tr.add(app.TrackInfo{Stream: fmt.Sprintf("%d/%s/%s", ch, kind, mode), DeviceID: dev, Channel: ch, Session: x.ID, Playback: pb})
		log.Printf("open %s %s ch%d %s %s", id, dev, ch, kind, mode)
		return rpc.LiveOpenResult{Ticket: stream.Ticket{TrackID: id}, Codec: "h264"}, nil
	}
	srv.Handle("live.open", func(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveOpenParams
		_ = json.Unmarshal(raw, &p)
		return open(x, p.DeviceID, p.Channel, string(p.Stream), false)
	})
	srv.Handle("playback.open", func(_ context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.PlaybackOpenParams
		_ = json.Unmarshal(raw, &p)
		log.Printf("playback from %s", p.Start.Local().Format(time.TimeOnly))
		return open(x, p.DeviceID, p.Channel, string(p.Stream), true)
	})
	srv.Handle("live.close", func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.LiveCloseParams
		_ = json.Unmarshal(raw, &p)
		log.Printf("close %s", p.TrackID)
		tr.CloseTrack(p.TrackID, 0)
		return struct{}{}, nil
	})
	srv.Handle("recordings.search", func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p struct{ From, To time.Time }
		_ = json.Unmarshal(raw, &p)
		var out []model.Recording
		for h := 0; h < 24; h += 3 {
			s := p.From.Add(time.Duration(h) * time.Hour)
			out = append(out, model.Recording{Start: s, End: s.Add(150 * time.Minute), Event: h%6 == 3})
		}
		return rpc.RecordingsSearchResult{Recordings: out}, nil
	})
	srv.Handle("snapshot.get", func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.SnapshotParams
		if json.Unmarshal(raw, &p) == nil && strings.HasPrefix(p.DeviceID, "cam") && *noPictures {
			return nil, rpc.NewError(rpc.CodeUnsupported, "Not supported by this device") // as for an RTSP link
		}
		out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=1", "-frames:v", "1", "-f", "mjpeg", "pipe:1").Output()
		if err != nil {
			return nil, err
		}
		log.Printf("snapshot %s (%d bytes)", raw, len(out))
		return rpc.SnapshotResult{Mime: "image/jpeg", Data: out}, nil
	})
	for _, m := range []string{"ptz.move", "ptz.stop", "ptz.preset.goto"} {
		m := m
		srv.Handle(m, func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
			log.Printf("%s %s", m, raw)
			return struct{}{}, nil
		})
	}

	// Talk: counts the sound that arrives, and how loud it is.
	var spoken, peak int
	srv.Handle("talk.open", func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		log.Printf("talk.open %s", raw)
		spoken, peak = 0, 0
		return rpc.TalkOpenResult{TalkID: "talk1", SampleRate: 8000}, nil
	})
	srv.Handle("talk.data", func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.TalkDataParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		for i := 0; i+1 < len(p.Data); i += 2 {
			v := int(int16(uint16(p.Data[i]) | uint16(p.Data[i+1])<<8))
			peak = max(peak, v, -v)
		}
		spoken += len(p.Data) / 2
		return struct{}{}, nil
	})
	srv.Handle("talk.close", func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		log.Printf("talk.close after %.1f s of sound, peak %d", float64(spoken)/8000, peak)
		return struct{}{}, nil
	})

	fakeEvents(ctx, srv, st, dev.ID)
	hubName := func() string { return "Hub thử" }
	// Dev only: a pairing code lasts 30 min instead of 5, so a QR on screen stays usable.
	pair := pairing.New(pairing.Options{Key: key, Clients: st, HubName: hubName, TTL: 30 * time.Minute, Wait: 5 * time.Minute, Relay: func() string { return relayLAN },
		Addrs: func() ([]net.IP, error) {
			if *viaNode != "" {
				return []net.IP{net.IPv4(127, 0, 0, 1)}, nil
			}
			return []net.IP{net.ParseIP(*lan)}, nil
		}})
	defer pair.Cancel()
	mgr := peer.New(peer.Options{RPC: srv, Tracks: tr, Media: media{}, Store: st, HubName: hubName})
	mgr.Start(key, relay.URL, "")
	if *control != "" {
		go serveControl(*control, lib, srv, mgr, st, func() { mgr.Start(key, relay.URL, "") })
	}
	defer mgr.Stop(proto.ReasonDisabled)

	startPair := func() {
		ps, err := pair.Start(role, nil)
		if err != nil {
			log.Fatal(err)
		}
		link := ps.Link
		if *viaNode != "" {
			// The pairing server listens on loopback; node takes the same port on the LAN.
			u, _ := url.Parse(link)
			q := u.Query()
			_, port, _ := net.SplitHostPort(q.Get("lan"))
			var n int
			fmt.Sscan(port, &n)
			nodeProxy(n, "127.0.0.1:"+port)
			q.Set("lan", net.JoinHostPort(*lan, port))
			u.RawQuery = q.Encode()
			link = u.String()
		}
		code, _ := qr.Encode(link, qr.M)
		png := filepath.Join(*dir, "devhub-qr.png")
		code.Scale = 12
		_ = os.WriteFile(png, code.PNG(), 0o644)
		log.Printf("pairing link (expires %s):\n%s\nQR: %s", ps.ExpiresAt.Local().Format(time.TimeOnly), link, png)
	}
	startPair()
	go func() {
		t := time.NewTicker(300 * time.Millisecond)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			s := pair.State()
			if s != nil && s.Request != nil {
				log.Printf("pair request from %q (%s), SAS %s: accepting", s.Request.Name, s.Request.Platform, s.Request.SAS)
				_ = pair.Confirm(true)
			}
			if s == nil || s.Done != nil || time.Until(s.ExpiresAt) < 0 {
				time.Sleep(2 * time.Second)
				startPair()
			}
		}
	}()
	log.Printf("devhub up: relay %s", relayLAN)
	<-ctx.Done()
}
