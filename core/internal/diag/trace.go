// Package diag collects what happened while the core talked to a camera, for
// the report a technician copies to the VNVR team. It is always on and in
// memory. Only the fields below are ever collected; free text from a device
// is reduced to its known parts (sanitize.go) before it is stored, and the
// finished report goes through a Scrubber once more.
package diag

import (
	"context"
	"sync"
)

// maxTries bounds one trace: a 64-channel recorder asks once per channel.
const maxTries = 60

// Try is one exchange with the device.
type Try struct {
	Driver  string
	Proto   string // "http" | "rtsp"
	Method  string
	Path    string // sanitised (PathPattern)
	Status  int
	Codes   []string // vendor error or ONVIF fault codes
	Offered []string // sign-in schemes the device offered, e.g. "Digest MD5 qop=auth"
	Sent    string   // scheme we answered with, "" for none
	Server  string
	MS      int64
	Error   string // error class, "" when answered
	Codec   string
	SDP     []string
}

// Trace collects the tries of one operation. A nil Trace ignores everything.
type Trace struct {
	mu       sync.Mutex
	tries    []Try
	dropped  int
	hardware string
}

type traceKey struct{}
type driverKey struct{}

// With returns ctx carrying t.
func With(ctx context.Context, t *Trace) context.Context {
	return context.WithValue(ctx, traceKey{}, t)
}

// From returns the Trace of ctx, or nil.
func From(ctx context.Context) *Trace {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

// WithDriver names the driver the tries made under ctx belong to.
func WithDriver(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, driverKey{}, name)
}

// Add records try.
func (t *Trace) Add(ctx context.Context, try Try) {
	if t == nil {
		return
	}
	if try.Driver == "" {
		try.Driver, _ = ctx.Value(driverKey{}).(string)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.tries) >= maxTries {
		t.dropped++
		return
	}
	t.tries = append(t.tries, try)
}

// Tries returns what was recorded and how many more did not fit.
func (t *Trace) Tries() ([]Try, int) {
	if t == nil {
		return nil, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]Try(nil), t.tries...), t.dropped
}

// SetHardware records the hardware id or version the device reports.
func (t *Trace) SetHardware(s string) {
	if t == nil || s == "" {
		return
	}
	t.mu.Lock()
	t.hardware = Clean(s, 40)
	t.mu.Unlock()
}

// Hardware returns what SetHardware stored.
func (t *Trace) Hardware() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.hardware
}
