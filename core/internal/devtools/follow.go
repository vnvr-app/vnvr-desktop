package devtools

import (
	"context"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// Follow states.
const (
	StateWaiting   = "waiting"   // trying the new address, or waiting for the restart
	StateBack      = "back"      // answers at Host:Port
	StateUnchanged = "unchanged" // still answers at the old address: it did not apply
	StateLost      = "lost"      // nothing answered before the timeout
)

// FollowSpec describes a device that is moving to a new address or port,
// or restarting.
type FollowSpec struct {
	FromHost string
	FromPort int
	// Host and Port are where the device should answer next. An empty Host
	// (DHCP) is looked up with Find on every try.
	Host   string
	Port   int
	Reboot bool
	// Answers reports whether the device logs in at host:port.
	Answers func(ctx context.Context, host string, port int) bool
	// Find returns the device's current address (a LAN scan by MAC), or "".
	Find    func(ctx context.Context) string
	Every   time.Duration // default 3 s
	Timeout time.Duration // default 3 min
	Since   time.Time     // when the change was made; default now
}

// FollowResult is where the device ended up. On StateLost after a move,
// Host is the new address (the device most likely took it); after a
// restart, or when DHCP gave no address, it is the old one.
type FollowResult struct {
	State string
	Host  string
	Port  int
}

// Follow tries the device every Every until it answers, is seen still at
// the old address, or Timeout passes. It returns an error only when ctx
// ends.
func Follow(ctx context.Context, s FollowSpec) (FollowResult, error) {
	every, timeout := s.Every, s.Timeout
	if every <= 0 {
		every = 3 * time.Second
	}
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	since := s.Since
	if since.IsZero() {
		since = time.Now()
	}
	until := since.Add(timeout)
	// After a restart the device first goes away: an answer in the first
	// seconds is the device before it went down, not "back".
	grace := time.Time{}
	if s.Reboot {
		grace = since.Add(min(20*time.Second, timeout/4))
	}
	answers := func(host string, port int) bool {
		return host != "" && s.Answers(ctx, host, port)
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return FollowResult{}, ctx.Err()
		case <-tick.C:
		}
		now := time.Now()
		host := s.Host
		if host == "" && s.Find != nil {
			host = s.Find(ctx)
		}
		if now.After(grace) && answers(host, s.Port) {
			return FollowResult{StateBack, host, s.Port}, nil
		}
		moved := host != s.FromHost || s.Port != s.FromPort
		if moved && !s.Reboot && now.Sub(since) > timeout/3 && answers(s.FromHost, s.FromPort) {
			return FollowResult{StateUnchanged, s.FromHost, s.FromPort}, nil
		}
		if now.After(until) {
			if s.Reboot || host == "" {
				return FollowResult{StateLost, s.FromHost, s.FromPort}, nil
			}
			return FollowResult{StateLost, host, s.Port}, nil
		}
	}
}

// Answers returns a FollowSpec.Answers that logs in with drv at the given
// address, each try bounded by timeout.
func Answers(drv drivers.Driver, t drivers.Target, timeout time.Duration) func(ctx context.Context, host string, port int) bool {
	return func(ctx context.Context, host string, port int) bool {
		tt := t
		tt.Host, tt.Port = host, port
		pctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		_, err := drv.Probe(pctx, tt)
		return err == nil
	}
}
