package stream

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Options configures a Sidecar.
type Options struct {
	// Binary is the go2rtc executable. Empty means DefaultBinary().
	Binary string
	// Dir is the working directory of go2rtc. Empty means os.TempDir().
	// go2rtc writes nothing there when started by the Sidecar.
	Dir string
	// Logger receives go2rtc's own log lines (credentials redacted) and
	// supervision events. Nil means slog.Default().
	Logger *slog.Logger
	// StartTimeout bounds how long one start waits for the API. Default 10 s.
	StartTimeout time.Duration
	// MinBackoff and MaxBackoff bound the restart delay. Default 1 s and 30 s.
	MinBackoff, MaxBackoff time.Duration
}

// DefaultBinary is go2rtc[.exe] next to the running executable (the packaged
// layout), else core/third_party/bin/<goos>_<goarch>/ found by walking up
// from the working directory (development).
func DefaultBinary() string {
	name := "go2rtc"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	rel := filepath.Join("core", "third_party", "bin", runtime.GOOS+"_"+runtime.GOARCH, name)
	dir, _ := os.Getwd()
	for dir != "" {
		for _, p := range []string{filepath.Join(dir, rel), filepath.Join(dir, "third_party", "bin", runtime.GOOS+"_"+runtime.GOARCH, name)} {
			if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
				return p
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// Sidecar runs go2rtc as a child process. It implements Manager and Upstream.
type Sidecar struct {
	opts Options
	log  *slog.Logger

	mu      sync.Mutex
	cfg     sidecarConfig
	api     *apiClient // nil while not running
	proc    *exec.Cmd
	exited  chan struct{} // closed when proc exits
	active  map[string]string
	started bool
	stopped bool
	stop    chan struct{}
	done    chan struct{} // closed when the supervisor returns
	stall   stallWatch

	debug atomic.Bool // go2rtc logs at debug level
	logMu sync.Mutex
	lines []string // go2rtc's last lines, credentials removed
}

// maxLines bounds the go2rtc output kept for the diagnostics report.
const maxLines = 200

// RecentLog returns go2rtc's last output lines, oldest first.
func (s *Sidecar) RecentLog() []string {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	return append([]string(nil), s.lines...)
}

// SetDebug switches go2rtc's log level. It is set when go2rtc starts, so a
// running one is stopped; the supervisor starts it again and open streams are
// added back.
func (s *Sidecar) SetDebug(on bool) {
	if s.debug.Swap(on) == on {
		return
	}
	s.mu.Lock()
	proc, exited := s.proc, s.exited
	s.mu.Unlock()
	terminate(proc, exited)
}

var _ Manager = (*Sidecar)(nil)
var _ Upstream = (*Sidecar)(nil)

// NewSidecar returns a Manager that has not started yet.
func NewSidecar(opts Options) *Sidecar {
	if opts.Binary == "" {
		opts.Binary = DefaultBinary()
	}
	if opts.Dir == "" {
		opts.Dir = os.TempDir()
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = 10 * time.Second
	}
	if opts.MinBackoff <= 0 {
		opts.MinBackoff = time.Second
	}
	if opts.MaxBackoff < opts.MinBackoff {
		opts.MaxBackoff = 30 * time.Second
	}
	return &Sidecar{
		opts:   opts,
		log:    opts.Logger.With("component", "go2rtc"),
		active: map[string]string{},
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
	}
}

// Start launches go2rtc, waits until its API answers, then keeps it running
// until Stop. ctx bounds only the first start.
func (s *Sidecar) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return ErrNotRunning
	}
	if s.started {
		s.mu.Unlock()
		return errors.New("stream: already started")
	}
	s.started = true
	s.mu.Unlock()

	if s.opts.Binary == "" {
		close(s.done)
		return errors.New("stream: go2rtc binary not found")
	}
	if err := s.launch(ctx, true); err != nil {
		close(s.done)
		return err
	}
	go s.supervise()
	go s.watchStalls()
	return nil
}

// launch starts one go2rtc process and waits for it. Unless fresh, it first
// tries the previous ports, so the gateway's view stays valid.
func (s *Sidecar) launch(ctx context.Context, fresh bool) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		cfg, err := newSidecarConfig()
		if err != nil {
			return err
		}
		cfg.Debug = s.debug.Load()
		s.mu.Lock()
		if !fresh && attempt == 0 && s.cfg.APIAddr != "" {
			// Keep the ports, rotate the credentials.
			cfg.APIAddr, cfg.WebRTCAddr = s.cfg.APIAddr, s.cfg.WebRTCAddr
		}
		s.mu.Unlock()

		lastErr = s.launchOnce(ctx, cfg)
		if lastErr == nil {
			return nil
		}
		if ctx.Err() != nil {
			return lastErr
		}
	}
	return lastErr
}

func (s *Sidecar) launchOnce(ctx context.Context, cfg sidecarConfig) error {
	cmd := exec.Command(s.opts.Binary, "-config", cfg.render())
	cmd.Dir = s.opts.Dir
	cmd.Stdin = nil
	configureCmd(cmd)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		return fmt.Errorf("stream: start go2rtc: %w", err)
	}
	exited := make(chan struct{})
	go s.pipeLog(pr, cfg)
	go func() {
		_ = cmd.Wait()
		pw.Close()
		close(exited)
	}()

	api := newAPIClient(Endpoint{
		APIURL:     "http://" + cfg.APIAddr,
		Username:   cfg.Username,
		Password:   cfg.Password,
		WebRTCAddr: cfg.WebRTCAddr,
	})
	wctx, cancel := context.WithTimeout(ctx, s.opts.StartTimeout)
	err := api.waitReady(wctx, exited)
	cancel()
	if err != nil {
		terminate(cmd, exited)
		return err
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		terminate(cmd, exited)
		return ErrNotRunning
	}
	s.cfg, s.api, s.proc, s.exited = cfg, api, cmd, exited
	streams := make(map[string]string, len(s.active))
	for k, v := range s.active {
		streams[k] = v
	}
	s.mu.Unlock()

	// Re-add what was being watched before a restart.
	for name, src := range streams {
		actx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := api.put(actx, name, src); err != nil {
			s.log.Warn("re-add stream failed", "stream", name, "err", err)
		}
		cancel()
	}
	s.log.Info("go2rtc running", "pid", cmd.Process.Pid)
	return nil
}

func (s *Sidecar) pipeLog(r io.Reader, cfg sidecarConfig) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 64<<10)
	for sc.Scan() {
		line := redact(sc.Text(), cfg.Username, cfg.Password)
		s.log.Debug(line)
		s.logMu.Lock()
		s.lines = append(s.lines, line)
		s.lines = s.lines[max(0, len(s.lines)-maxLines):]
		s.logMu.Unlock()
	}
}

// supervise restarts go2rtc when it exits, with backoff.
func (s *Sidecar) supervise() {
	defer close(s.done)
	backoff := s.opts.MinBackoff
	for {
		s.mu.Lock()
		exited, proc := s.exited, s.proc
		s.mu.Unlock()
		startedAt := time.Now()
		select {
		case <-s.stop:
			terminate(proc, exited)
			return
		case <-exited:
		}

		s.mu.Lock()
		s.api = nil
		s.mu.Unlock()
		if time.Since(startedAt) > time.Minute {
			backoff = s.opts.MinBackoff
		}
		s.log.Warn("go2rtc exited, restarting", "delay", backoff)

		for {
			select {
			case <-s.stop:
				return
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, s.opts.MaxBackoff)
			ctx, cancel := context.WithCancel(context.Background())
			go func() {
				select {
				case <-s.stop:
					cancel()
				case <-ctx.Done():
				}
			}()
			err := s.launch(ctx, false)
			cancel()
			if err == nil {
				break
			}
			if errors.Is(err, ErrNotRunning) {
				return
			}
			s.log.Warn("go2rtc restart failed", "err", err, "next", backoff)
		}
	}
}

// terminate asks the process to exit, then kills it.
func terminate(cmd *exec.Cmd, exited <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = interrupt(cmd.Process)
	select {
	case <-exited:
		return
	case <-time.After(3 * time.Second):
	}
	_ = cmd.Process.Kill()
	<-exited
}

func (s *Sidecar) client() (*apiClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.api == nil {
		return nil, ErrNotRunning
	}
	return s.api, nil
}

// Version asks the running go2rtc for its version.
func (s *Sidecar) Version(ctx context.Context) (string, error) {
	c, err := s.client()
	if err != nil {
		return "", err
	}
	return c.version(ctx)
}

// Endpoint returns the running go2rtc's address and credentials.
func (s *Sidecar) Endpoint() (Endpoint, error) {
	c, err := s.client()
	if err != nil {
		return Endpoint{}, err
	}
	return c.ep, nil
}

// Ensure adds a stream, or replaces its source if it changed. An unchanged
// stream is left alone so current viewers are not cut.
func (s *Sidecar) Ensure(ctx context.Context, name, source string) error {
	if err := validName(name); err != nil {
		return err
	}
	if err := validSource(source); err != nil {
		return err
	}
	source = withoutBackchannel(source)
	s.mu.Lock()
	prev, had := s.active[name]
	s.active[name] = source
	api := s.api
	s.mu.Unlock()
	if api == nil {
		return ErrNotRunning // re-added on the next (re)start
	}
	if had && prev == source {
		if list, err := api.list(ctx); err == nil {
			if _, ok := list[name]; ok {
				return nil
			}
		}
	}
	return api.put(ctx, name, source)
}

// Remove forgets a stream and deletes it from go2rtc.
func (s *Sidecar) Remove(ctx context.Context, name string) error {
	if err := validName(name); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.active, name)
	api := s.api
	s.mu.Unlock()
	if api == nil {
		return nil
	}
	return api.delete(ctx, name)
}

// Codec connects the stream's source if needed and reports its video codec.
func (s *Sidecar) Codec(ctx context.Context, name string) (string, error) {
	if err := validName(name); err != nil {
		return "", err
	}
	api, err := s.client()
	if err != nil {
		return "", err
	}
	return api.probe(ctx, name)
}

// Stop terminates go2rtc and the supervisor. It is safe to call more than once.
func (s *Sidecar) Stop() error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		<-s.done
		return nil
	}
	s.stopped = true
	started := s.started
	close(s.stop)
	s.mu.Unlock()
	if started {
		<-s.done
	} else {
		close(s.done)
	}
	s.mu.Lock()
	s.api = nil
	s.mu.Unlock()
	return nil
}

// pid is the go2rtc process id, or 0. For tests.
func (s *Sidecar) pid() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.api == nil || s.proc == nil || s.proc.Process == nil {
		return 0
	}
	return s.proc.Process.Pid
}

// Record implements Recorder.
func (s *Sidecar) Record(ctx context.Context, name string, w io.Writer) (int64, error) {
	if err := validName(name); err != nil {
		return 0, err
	}
	api, err := s.client()
	if err != nil {
		return 0, err
	}
	rctx, done := s.stall.reading(ctx, name)
	defer done()
	n, err := api.record(rctx, name, w)
	if ctx.Err() == nil && errors.Is(context.Cause(rctx), ErrStalled) {
		err = ErrStalled
	}
	return n, err
}

// withoutBackchannel tells go2rtc not to ask a device for its talk track when
// opening video, as the mobile player does. go2rtc asks by default; a device
// that refuses costs a second connection and handshake (slow over P2P), and one
// that accepts holds its only speaker session. Talk opens its own session.
func withoutBackchannel(source string) string {
	for _, scheme := range []string{"rtsp://", "rtsps://", "onvif://"} {
		if strings.HasPrefix(source, scheme) && !strings.Contains(source, "#") {
			return source + "#backchannel=0"
		}
	}
	return source
}
