// Package server is the network side of vnvr-ai: it accepts channel
// connections from vnvr-core (proto package) and runs one pipeline per
// connection.
package server

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/pipeline"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/vision"
)

// Server serves channel connections.
type Server struct {
	Token    string
	Engine   *pipeline.Engine
	FFmpeg   string // ffmpeg path; empty accepts only "ppm" input
	HWAccel  string // ffmpeg -hwaccel value, "" for software
	Provider string // reported in ready
	Model    string
	// Current, when set, gives both as they are now (the CPU may have taken
	// over from the GPU).
	Current func() (provider, model string)
	// PlateModel names the plate models (ready line) when Engine.Plates is set.
	PlateModel string
	// FaceModel names the face models when Engine.Faces is set, and Embed
	// answers Hello.Embed with them.
	FaceModel string
	Embed     func(picture []byte) (proto.Embedding, error)
	// Source gives a model a channel asks for (Hello.Models).
	Source func(proto.ModelUse) pipeline.Source
	Logger *slog.Logger

	wg sync.WaitGroup
}

// helloTimeout bounds the wait for the first line.
const helloTimeout = 10 * time.Second

// maxHello bounds the hello: enrolled people's vectors (a few KB a person)
// or a picture to enrol, in base64.
const maxHello = 16 << 20

// Serve accepts connections until ln is closed or ctx is done, then waits
// for running channels to finish.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	if s.Logger == nil {
		s.Logger = slog.New(slog.DiscardHandler)
	}
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	defer s.wg.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.handle(ctx, c)
		}()
	}
}

func (s *Server) handle(ctx context.Context, c net.Conn) {
	defer c.Close()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	interrupted := make(chan struct{})
	go func() {
		<-ctx.Done()
		_ = c.SetReadDeadline(time.Now())
		close(interrupted)
	}()

	br := bufio.NewReaderSize(c, 64<<10)
	_ = c.SetReadDeadline(time.Now().Add(helloTimeout))
	line, err := readLine(br, maxHello)
	if err != nil {
		return
	}
	var h proto.Hello
	if err := json.Unmarshal(line, &h); err != nil || h.V != proto.Version ||
		subtle.ConstantTimeCompare([]byte(h.Token), []byte(s.Token)) != 1 || s.Token == "" {
		// Say nothing useful to a stranger.
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	speed := min(max(h.Speed, 1), 16)
	// A scan at speed s decodes s times more frames per stream second.
	fps := min(max(h.FPS, 1), 15*speed)
	log := s.Logger.With("channel", h.Channel)

	var wmu sync.Mutex
	enc := json.NewEncoder(c)
	emit := func(m proto.Message) {
		wmu.Lock()
		defer wmu.Unlock()
		_ = c.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := enc.Encode(m); err != nil {
			cancel() // core went away
		}
	}

	if len(h.Embed) > 0 {
		if s.Embed == nil {
			emit(proto.Message{Type: proto.TypeError, Message: "no face models"})
		} else if r, err := s.Embed(h.Embed); err != nil {
			emit(proto.Message{Type: proto.TypeError, Message: err.Error()})
		} else {
			emit(proto.Message{Type: proto.TypeEmbedding, Embedding: &r})
		}
		return
	}

	var (
		frames  <-chan *vision.RGB
		dropped func() int
		decErr  func() error
	)
	switch {
	case h.Path != "":
		// A local file the core picked (AI video lab): decoded here, every
		// frame kept, so the frame times match the video exactly.
		if s.FFmpeg == "" {
			emit(proto.Message{Type: proto.TypeError, Message: "no video decoder"})
			return
		}
		if fi, err := os.Stat(h.Path); !filepath.IsAbs(h.Path) || err != nil || !fi.Mode().IsRegular() {
			emit(proto.Message{Type: proto.TypeError, Message: "video file not found"})
			return
		}
		f, err := pipeline.DecodeFile(ctx, s.FFmpeg, h.Path, fps, s.HWAccel)
		if err != nil {
			emit(proto.Message{Type: proto.TypeError, Message: err.Error()})
			return
		}
		frames, decErr = f.C, f.Err
	case h.Format == "" || h.Format == "mp4":
		if s.FFmpeg == "" {
			emit(proto.Message{Type: proto.TypeError, Message: "no video decoder"})
			return
		}
		maxSide := pipeline.MaxSide
		if h.Large || h.Plates && s.Engine.Plates != nil || (len(h.People) > 0 || h.DiscoverPeople) && s.Engine.Faces != nil {
			maxSide = pipeline.PlateMaxSide
		}
		f, err := pipeline.DecodeSize(ctx, s.FFmpeg, br, fps, s.HWAccel, maxSide)
		if err != nil {
			emit(proto.Message{Type: proto.TypeError, Message: err.Error()})
			return
		}
		frames, dropped, decErr = f.C, f.Dropped, f.Err
	case h.Format == "ppm":
		ch := make(chan *vision.RGB)
		var rerr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer close(ch)
			r := vision.NewPPMReader(br)
			for {
				img, err := r.Next(nil)
				if err != nil {
					if !errors.Is(err, io.EOF) {
						rerr = err
					}
					return
				}
				select {
				case ch <- img:
				case <-ctx.Done():
					return
				}
			}
		}()
		frames = ch
		decErr = func() error { <-done; return rerr }
	default:
		emit(proto.Message{Type: proto.TypeError, Message: "unknown format"})
		return
	}

	base := *s.Engine
	base.DiscoverPeople = h.DiscoverPeople
	var own bool // the built-in model is among the channel's
	if len(h.Models) == 0 || s.Source == nil {
		own = true
	} else {
		src := make([]pipeline.Source, len(h.Models))
		for i, u := range h.Models {
			src[i] = s.Source(u)
			own = own || len(u.Spec) == 0
		}
		base.NewDetector = func() pipeline.Detector {
			m := pipeline.NewMulti(src, h.Filter, s.Engine.Focus)
			m.Sync, m.Scoped = h.Clock == "media", h.Scoped
			return m
		}
	}
	if base.NewDetector == nil {
		emit(proto.Message{Type: proto.TypeError, Message: "the built-in model is not on this computer yet"})
		return
	}
	current := func() (string, string) {
		if !own { // Message.Models has them
			return "", ""
		}
		if s.Current != nil {
			return s.Current()
		}
		return s.Provider, s.Model
	}
	// Every stats line says what runs the detector now.
	send := emit
	emit = func(m proto.Message) {
		if m.Type == proto.TypeStats {
			m.Provider, m.Model = current()
		}
		send(m)
	}
	ready := proto.Message{Type: proto.TypeReady}
	ready.Provider, ready.Model = current()
	if h.Plates && s.Engine.Plates != nil {
		ready.PlateModel = s.PlateModel
	}
	if len(h.People) > 0 && s.Engine.Faces != nil {
		ready.FaceModel = s.FaceModel
	}
	emit(ready)
	clock := pipeline.WallClock()
	media := h.Clock == "media"
	var analysed int
	var reached time.Time
	var atEnd atomic.Bool
	if media {
		start := h.Start
		if start.IsZero() {
			start = time.Now()
		}
		step := time.Duration(speed) * time.Second / time.Duration(fps)
		mc := pipeline.StepClock(start, step)
		// The engine reads the clock once per frame it analyses.
		clock = func() time.Time {
			t := mc()
			analysed++
			reached = t
			return t
		}
		if !h.End.IsZero() {
			frames = untilEnd(ctx, frames, start, step, h.End, &atEnd)
		}
	}
	log.Info("channel started", "fps", fps, "format", h.Format, "lab", h.Lab)
	eng := &base
	run := emit
	if h.Lab {
		// A copy of the engine for this connection only: its Debug hook
		// sends the frames, and stats come every second for the progress.
		e := base
		lab := newLabRecorder(emit)
		e.Debug = lab.frame
		e.StatsEvery = time.Second
		eng = &e
		run = lab.wrap(emit)
	} else if h.Tracks {
		e := base
		e.Debug = func(f pipeline.DebugFrame) { emit(tracksMessage(f)) }
		eng = &e
	}
	if h.Scenes {
		own := *eng
		own.Scenes, eng = true, &own
	}
	err = eng.RunPeople(ctx, h.Filter, h.Rules, h.Plates, h.People, frames, clock, dropped, run)
	if err == nil && atEnd.Load() {
		// Done with this recording: stop the decoder, whatever it was
		// still reading.
		cancel()
	} else if err == nil && decErr != nil {
		err = decErr()
	}
	if media && err == nil {
		emit(proto.Message{Type: proto.TypeDone, End: reached, Frames: analysed})
	}
	if err != nil && (ctx.Err() == nil || atEnd.Load()) {
		emit(proto.Message{Type: proto.TypeError, Message: err.Error()})
		log.Warn("channel stopped", "err", err)
	} else {
		log.Info("channel ended")
	}
	// Half-close so the core reads every message before EOF.
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.CloseWrite()
		// The interrupt above also sets a read deadline: let it run first,
		// or it could cut the wait short.
		cancel()
		<-interrupted
		linger(c)
	}
}

// lingerTimeout bounds the wait for the other side to close.
const lingerTimeout = 2 * time.Second

// linger reads away what the core is still sending until it closes. Closing
// with input unread resets the connection, and Windows then throws away the
// messages the core has not read yet.
func linger(c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(lingerTimeout))
	_, _ = io.Copy(io.Discard, c)
}

// untilEnd passes frames on until the recording time of the next one
// (start + n*step) reaches end, then closes the output; the decoder is
// stopped by the caller once the engine has flushed (atEnd is set).
func untilEnd(ctx context.Context, in <-chan *vision.RGB, start time.Time, step time.Duration, end time.Time, atEnd *atomic.Bool) <-chan *vision.RGB {
	out := make(chan *vision.RGB)
	go func() {
		defer close(out)
		n := 0
		for img := range in {
			if !start.Add(time.Duration(n) * step).Before(end) {
				atEnd.Store(true)
				// Drain so the decoder is not blocked until it is stopped.
				go func() {
					for range in {
					}
				}()
				return
			}
			n++
			select {
			case out <- img:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// readLine reads one \n-terminated line of at most limit bytes.
func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	for {
		frag, err := r.ReadSlice('\n')
		out = append(out, frag...)
		if len(out) > limit {
			return nil, errors.New("line too long")
		}
		if err == nil {
			return out, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

// tracksMessage is what one analysed frame has in view, boxes normalised.
func tracksMessage(f pipeline.DebugFrame) proto.Message {
	m := proto.Message{Type: proto.TypeTracks, Start: f.T, Boxes: []proto.TrackBox{}}
	if f.Image != nil {
		m.At = f.Image.Shot
	}
	if f.W <= 0 || f.H <= 0 {
		return m
	}
	w, h := float32(f.W), float32(f.H)
	for _, t := range f.Tracks {
		if t.Lost {
			continue
		}
		b := t.Det
		if b == ([4]float32{}) {
			b = t.Box
		}
		m.Boxes = append(m.Boxes, proto.TrackBox{ID: t.ID, Class: t.Class, Plate: t.Plate,
			Box: [4]float32{round4(b[0] / w), round4(b[1] / h), round4(b[2] / w), round4(b[3] / h)}})
	}
	return m
}
