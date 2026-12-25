// Package keepawake stops the computer from going to sleep on its own while
// the core records. The display may still turn off, and a laptop still
// sleeps when its lid is closed: only idle sleep is held off.
package keepawake

import (
	"log/slog"
	"sync"
)

// Holder turns the hold on and off; it is safe for concurrent use and
// cheap to call with the same value again.
type Holder struct {
	mu  sync.Mutex
	on  bool
	log *slog.Logger
	sys holder
}

// holder is the operating system's part.
type holder interface {
	acquire() error
	release()
}

// New returns a Holder for this operating system (a no-op where none is
// known).
func New(log *slog.Logger) *Holder {
	if log == nil {
		log = slog.Default()
	}
	return &Holder{log: log, sys: newSystem()}
}

// Set keeps the computer awake (true) or lets it sleep again (false).
func (h *Holder) Set(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if on == h.on {
		return
	}
	if on {
		if err := h.sys.acquire(); err != nil {
			h.log.Warn("keep awake: cannot hold off sleep", "err", err)
			return
		}
		h.log.Info("keep awake: on while recording")
	} else {
		h.sys.release()
		h.log.Info("keep awake: off")
	}
	h.on = on
}

// On reports whether sleep is being held off.
func (h *Holder) On() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.on
}
