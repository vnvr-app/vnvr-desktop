package ai

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/zone"
)

// Analysing recordings: unlike live channels,
// a stretch of recording is sent once, stamped with its own time, and the
// sidecar stops at its end.

// ScanSpec is one stretch of recording to analyse.
type ScanSpec struct {
	Label      string // for logs
	Start, End time.Time
	// Speed is how many times faster than real time the video plays (and
	// how much its timestamps were divided, rtspscale): 1 for files.
	Speed int
	// FPS is frames analysed per second of recording (2).
	FPS    int
	Filter *zone.Filter
	// Path, when set, is a local file the sidecar decodes itself, every
	// frame kept (AI video lab); feed is then not called and may be nil.
	Path string
	// Lab asks for every frame's tracks and the objects' pictures
	// (proto.Hello.Lab).
	Lab bool
	// Plates reads vehicles' licence plates.
	Plates bool
}

// ErrNotDone: the sidecar closed the stretch without saying how far it got.
var ErrNotDone = errors.New("ai: the analysis stopped before the end")

// sidecarWait bounds the wait for the sidecar to start.
const sidecarWait = 90 * time.Second

// Analyse runs the sidecar on the video feed writes (fragmented MP4, or
// the manager's test Format), sending every message to emit, and returns
// the recording time reached. The sidecar runs while any Analyse does.
func (m *Manager) Analyse(ctx context.Context, spec ScanSpec, feed func(ctx context.Context, w io.Writer) error, emit func(proto.Message)) (time.Time, error) {
	m.mu.Lock()
	m.scans++
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		m.scans--
		m.mu.Unlock()
	}()
	wctx, cancel := context.WithTimeout(ctx, sidecarWait)
	addr, err := m.sidecarAddr(wctx)
	cancel()
	if err != nil {
		if st := m.Status(); st.Error != "" {
			return time.Time{}, errors.New(st.Error)
		}
		return time.Time{}, fmt.Errorf("ai: the analyser did not start: %w", err)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return time.Time{}, err
	}
	defer conn.Close()
	speed := max(spec.Speed, 1)
	fps := spec.FPS
	if fps <= 0 {
		fps = 2
	}
	hello := proto.Hello{V: proto.Version, Token: m.token, Channel: spec.Label, FPS: fps * speed, Speed: speed,
		Clock: "media", Start: spec.Start, End: spec.End, Format: m.o.Format, Filter: spec.Filter, Path: spec.Path, Lab: spec.Lab, Plates: spec.Plates}
	if err := json.NewEncoder(conn).Encode(hello); err != nil {
		return time.Time{}, err
	}
	fctx, fcancel := context.WithCancel(ctx)
	defer fcancel()
	feedErr := make(chan error, 1)
	go func() {
		var err error
		if feed != nil && spec.Path == "" {
			err = feed(fctx, conn)
		}
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.CloseWrite() // end of video: the sidecar ends what is open
		}
		feedErr <- err
	}()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetReadDeadline(time.Now()) })
	defer stop()

	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 64<<10), proto.MaxLine)
	var reached time.Time
	done := false
	var serr error
	for sc.Scan() {
		var msg proto.Message
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			serr = fmt.Errorf("bad message: %w", err)
			break
		}
		switch msg.Type {
		case proto.TypeError:
			serr = errors.New(msg.Message)
		case proto.TypeDone:
			reached, done = msg.End, true
		case proto.TypeReady:
			m.mu.Lock()
			m.status.Provider, m.status.Model = msg.Provider, msg.Model
			m.mu.Unlock()
			if spec.Plates && msg.PlateModel == "" {
				serr = errors.New("the plate reading files are not installed")
			}
		default:
			emit(msg)
		}
		if done || serr != nil {
			break
		}
	}
	fcancel()
	ferr := <-feedErr
	if ctx.Err() != nil {
		return reached, ctx.Err()
	}
	if serr != nil {
		return reached, serr
	}
	if !done {
		if ferr != nil && !errors.Is(ferr, context.Canceled) {
			return reached, fmt.Errorf("video: %w", ferr)
		}
		return reached, ErrNotDone
	}
	return reached, nil
}
