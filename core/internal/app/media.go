package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/stream"
)

// maxClip stops a forgotten recording.
const maxClip = 2 * time.Hour

type clip struct {
	id      string
	path    string
	session uint64
	stream  string
	cancel  context.CancelFunc
	done    chan struct{}
	bytes   int64
	sha     string
	err     error
	once    sync.Once
}

// mediaDir returns the folder for clips ("Movies"/"Videos") or pictures.
// [CẦN KIỂM CHỨNG] when the core runs as a Windows service under another
// account: then the folder should come from the signed-in user.
func (a *App) mediaDir(pictures bool) (string, error) {
	if a.d.MediaDir != "" {
		return a.d.MediaDir, os.MkdirAll(a.d.MediaDir, 0o755)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	sub := "Videos"
	switch {
	case pictures:
		sub = "Pictures"
	case runtime.GOOS == "darwin":
		sub = "Movies"
	}
	dir := filepath.Join(home, sub, "VNVR")
	return dir, os.MkdirAll(dir, 0o755)
}

// fileBase is "<device>-<channel>-<YYYYMMDD-HHMMSS>" with only safe characters.
func (a *App) fileBase(ctx context.Context, deviceID string, channel int) string {
	name := deviceID
	if d, err := a.d.Store.GetDevice(ctx, deviceID); err == nil {
		name = d.Name
		for _, c := range d.Channels {
			if c.Index == channel && c.Name != "" {
				name += "-" + c.Name
			}
		}
	}
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	safe := strings.Trim(b.String(), "-")
	if safe == "" {
		safe = "camera"
	}
	return fmt.Sprintf("%s-%s", safe, time.Now().Format("20060102-150405"))
}

// uniquePath adds -2, -3... when the file exists.
func uniquePath(dir, base, ext string) string {
	p := filepath.Join(dir, base+ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, i, ext))
	}
}

func (a *App) clipStart(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.ClipStartParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	rec, ok := a.d.Streams.(stream.Recorder)
	if !ok {
		return nil, errUnsupported
	}
	a.streamMu.Lock()
	tr := a.tracks[p.TrackID]
	if tr == nil || tr.session.ID != s.ID {
		a.streamMu.Unlock()
		return nil, errTrackNotFound
	}
	// Hold the stream while recording, even if the viewer closes the track.
	ref := a.streams[tr.stream]
	if ref == nil {
		a.streamMu.Unlock()
		return nil, errTrackNotFound
	}
	ref.refs++
	name, device, channel := tr.stream, tr.device, tr.channel
	a.streamMu.Unlock()
	release := func() {
		a.streamMu.Lock()
		defer a.streamMu.Unlock()
		if r := a.streams[name]; r == ref {
			ref.refs--
			if ref.refs <= 0 {
				ref.refs = 0
				a.scheduleIdleLocked(name, ref)
			}
		}
	}

	dir, err := a.mediaDir(false)
	if err != nil {
		release()
		return nil, fmt.Errorf("clip folder: %w", err)
	}
	path := uniquePath(dir, a.fileBase(ctx, device, channel), ".mp4")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		release()
		return nil, fmt.Errorf("create clip: %w", err)
	}
	var rnd [8]byte
	_, _ = rand.Read(rnd[:])
	cctx, cancel := context.WithTimeout(context.Background(), maxClip)
	c := &clip{id: hex.EncodeToString(rnd[:]), path: path, session: s.ID, stream: name, cancel: cancel, done: make(chan struct{})}
	a.clipMu.Lock()
	a.clips[c.id] = c
	a.clipMu.Unlock()
	s.OnClose(func() { a.finishClip(c) })

	go func() {
		defer close(c.done)
		defer release()
		h := sha256.New()
		fx := &tagFixer{w: io.MultiWriter(f, h)}
		n, err := rec.Record(cctx, name, fx)
		if ferr := fx.Flush(); err == nil {
			err = ferr
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		c.bytes, c.err = n, err
		if n == 0 {
			_ = os.Remove(path)
		} else {
			c.sha = hex.EncodeToString(h.Sum(nil))
		}
		a.log.Info("clip saved", "clip", c.id, "bytes", n)
	}()
	return rpc.ClipStartResult{ClipID: c.id, Path: path}, nil
}

// finishClip stops a recording and waits for the file to be closed.
func (a *App) finishClip(c *clip) {
	c.once.Do(func() {
		c.cancel()
		<-c.done
		a.clipMu.Lock()
		delete(a.clips, c.id)
		a.clipMu.Unlock()
	})
	<-c.done
}

func (a *App) clipStop(ctx context.Context, s *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.ClipStopParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	a.clipMu.Lock()
	c := a.clips[p.ClipID]
	a.clipMu.Unlock()
	if c == nil || c.session != s.ID {
		return nil, rpc.NewError(rpc.CodeNotFound, "Not found")
	}
	a.finishClip(c)
	if c.bytes == 0 {
		if c.err != nil {
			a.log.Warn("clip failed", "clip", c.id, "err", rpc.Redact(c.err.Error()))
		}
		return nil, rpc.NewError(rpc.CodeUnsupported, "Nothing was recorded.")
	}
	return rpc.ClipStopResult{Path: c.path, Bytes: c.bytes, SHA256: c.sha}, nil
}

func (a *App) imageSave(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.ImageSaveParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	ext := ""
	switch {
	case bytes.HasPrefix(p.Data, []byte{0xFF, 0xD8, 0xFF}):
		ext = ".jpg"
	case bytes.HasPrefix(p.Data, []byte("\x89PNG\r\n\x1a\n")):
		ext = ".png"
	}
	if ext == "" || len(p.Data) > 10<<20 {
		return nil, invalid("Invalid parameters")
	}
	dir, err := a.mediaDir(true)
	if err != nil {
		return nil, fmt.Errorf("picture folder: %w", err)
	}
	path := uniquePath(dir, a.fileBase(ctx, p.DeviceID, p.Channel), ext)
	if err := os.WriteFile(path, p.Data, 0o644); err != nil {
		return nil, fmt.Errorf("save picture: %w", err)
	}
	sum := sha256.Sum256(p.Data)
	sha := hex.EncodeToString(sum[:])
	return rpc.ImageSaveResult{Path: path, SHA256: sha}, nil
}
