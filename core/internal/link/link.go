// Package link is how vnvr-core reaches devices that are not addressed by
// host and port: vendor P2P and cloud services.
//
// Each service is a Provider, registered once in cmd/vnvr-core. The app layer
// knows nothing about any one service: devices.add looks the provider up by
// the device's model.Link, asks it to normalise the serial number and check
// that the device can be reached, then stores the device; every later driver
// call gets its drivers.Target from the provider. Adding a service is a new
// package under internal/link plus one Register line (and a UI entry); the
// app, store and RPC layers do not change.
package link

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// Errors a provider's Check returns, so the app can say what went wrong. A
// refused login is drivers.ErrAuth (or drivers.ErrLocked), wrapped or not.
var (
	ErrNotFound = errors.New("link: the service does not know this device, or it is offline")
	ErrNoPath   = errors.New("link: no connection to the device")
	// ErrRefused is an ErrNoPath of the service, not of the network: it knows
	// the device and opens no connection to it.
	ErrRefused = fmt.Errorf("%w: the service refused it", ErrNoPath)
	// ErrLogin is an ErrNoPath of a device that wants the right login before it
	// connects and did not answer: wrong password, or offline.
	ErrLogin = fmt.Errorf("%w: the device did not answer the login", ErrNoPath)
	// ErrSignIn is an ErrNoPath of a device that refused the sign-in for
	// another reason than the password.
	ErrSignIn  = fmt.Errorf("%w: the device refused the sign-in, not the password", ErrNoPath)
	ErrInvalid = errors.New("link: invalid serial number")
	ErrClosed  = errors.New("link: closed")
)

// Provider reaches devices through one vendor service.
type Provider interface {
	// ID is stored in model.Device.Link.
	ID() model.Link
	// Vendor is the driver that talks to devices reached this way.
	Vendor() model.Vendor
	// Normalize checks a serial number typed by a user and returns the form
	// it is stored in, or ErrInvalid.
	Normalize(serial string) (string, error)
	// Check reaches the device once, to report early why it cannot be
	// reached (ErrNotFound, ErrNoPath, drivers.ErrAuth).
	Check(serial string, c model.Credentials) error
	// Target is what the driver connects to; usually loopback ports in
	// front of a tunnel. It must be cheap: it is called for every driver call.
	Target(serial string, c model.Credentials) (drivers.Target, error)
	// Forget stops serving the device (it was removed, or its add failed).
	Forget(serial string)
	// Close stops everything; the core is shutting down.
	Close()
}

// Tracer is a Provider that remembers the steps of its recent connections,
// for the diagnostics report. Steps carry no address and no full serial.
type Tracer interface {
	Steps(serial string, since time.Time) []string
}

// Refuser is a Provider whose connection carries the login, so that a refused
// one looks to the driver like a device that does not answer.
type Refuser interface {
	// Refused returns the refusal (drivers.ErrAuth or drivers.ErrLocked) while
	// the device is left alone with this login, else nil.
	Refused(serial string, c model.Credentials) error
}

// Registry holds the providers this core offers. The zero value is empty and
// ready to use.
type Registry struct {
	mu sync.RWMutex
	m  map[model.Link]Provider
}

// Register adds p, replacing any provider with the same ID.
func (r *Registry) Register(p Provider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[model.Link]Provider{}
	}
	r.m[p.ID()] = p
}

// Get returns the provider for id. A nil registry has none.
func (r *Registry) Get(id model.Link) (Provider, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.m[id]
	return p, ok
}

// IDs lists the registered providers, sorted.
func (r *Registry) IDs() []model.Link {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.Link, 0, len(r.m))
	for id := range r.m {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Close closes every provider.
func (r *Registry) Close() {
	if r == nil {
		return
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.m {
		p.Close()
	}
}
