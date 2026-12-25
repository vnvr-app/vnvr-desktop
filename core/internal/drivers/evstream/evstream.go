// Package evstream opens the long-lived HTTP event streams of recorders
// (multipart bodies that never end) and splits them into lines.
package evstream

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

// ErrIdle means the device sent nothing (not even a heartbeat) for too long.
var ErrIdle = fmt.Errorf("%w: event stream silent", drivers.ErrUnreachable)

// streamClient is t.Client without an overall timeout (the body never ends),
// or a client that bounds only the dial and the wait for response headers.
func streamClient(t drivers.Target) *http.Client {
	if t.Client != nil {
		c := *t.Client
		c.Timeout = 0
		return &c
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	tr.ResponseHeaderTimeout = max(10*time.Second, t.Timeout)
	return &http.Client{Transport: tr}
}

// Open GETs url and returns the open body. The body fails with ErrIdle once
// nothing arrives for idle, and is closed when ctx ends. A non-2xx answer
// is read whole (up to 64 KiB) and returned as resp with a nil body, so the
// caller maps it like any other device answer.
func Open(ctx context.Context, t drivers.Target, url string, idle time.Duration) (resp *httpauth.Response, body io.ReadCloser, err error) {
	t.Client = streamClient(t)
	c := httpauth.Client(t)
	rctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	r, err := c.Do(req)
	if err != nil {
		cancel()
		return nil, nil, httpauth.NetError(ctx, err)
	}
	out := &httpauth.Response{Status: r.StatusCode, Header: r.Header}
	if r.StatusCode < 200 || r.StatusCode > 299 {
		out.Body, _ = io.ReadAll(io.LimitReader(r.Body, 64<<10))
		r.Body.Close()
		cancel()
		return out, nil, nil
	}
	b := &idleBody{rc: r.Body, cancel: cancel, ctx: ctx}
	b.timer = time.AfterFunc(idle, func() {
		b.mu.Lock()
		b.idle = true
		b.mu.Unlock()
		cancel()
	})
	b.d = idle
	return out, b, nil
}

type idleBody struct {
	rc     io.ReadCloser
	ctx    context.Context
	cancel context.CancelFunc
	timer  *time.Timer
	d      time.Duration
	mu     sync.Mutex
	idle   bool
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 {
		b.timer.Reset(b.d)
	}
	if err != nil && err != io.EOF {
		b.mu.Lock()
		idle := b.idle
		b.mu.Unlock()
		switch {
		case idle:
			return n, ErrIdle
		case b.ctx.Err() != nil:
			return n, b.ctx.Err()
		default:
			return n, httpauth.NetError(b.ctx, err)
		}
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.timer.Stop()
	b.cancel()
	return b.rc.Close()
}

// MaxLine is the longest line Lines hands over; longer lines (JPEG parts of a
// multipart stream) are skipped.
const MaxLine = 256 << 10

// Lines calls fn for every line of r, without the line ending, until r ends
// or fn returns an error. Lines longer than MaxLine are skipped.
func Lines(r io.Reader, fn func(line []byte) error) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var long []byte
	skipping := false
	for {
		chunk, err := br.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			if !skipping {
				long = append(long, chunk...)
				if len(long) > MaxLine {
					skipping, long = true, long[:0]
				}
			}
			continue
		}
		if len(chunk) > 0 || len(long) > 0 {
			line := chunk
			if len(long) > 0 {
				line = append(long, chunk...)
			}
			for n := len(line); n > 0 && (line[n-1] == '\n' || line[n-1] == '\r'); n = len(line) {
				line = line[:n-1]
			}
			if !skipping && len(line) <= MaxLine {
				if ferr := fn(line); ferr != nil {
					return ferr
				}
			}
			long, skipping = long[:0], false
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}
