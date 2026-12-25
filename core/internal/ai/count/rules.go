package count

import (
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/track"
)

// Crossed returns the crossings recorded so far for a followed track (nil
// when the counter does not follow it). The rules engine (package ai/rules)
// reads it after each Push to find this frame's crossings; the slice must
// not be changed.
func (c *Counter) Crossed(id uint64) []proto.Crossing {
	if s := c.tracks[id]; s != nil {
		return s.crossed
	}
	return nil
}

// Rider reports whether the person track t looks, so far, like the rider
// or passenger of a two-wheeler: standing on one in RiderShare of its
// frames, paired with a bike's crossing, or moving like a vehicle
// (RiderSpeed). Rules keep riders out of their person rules, as counting
// does.
func (c *Counter) Rider(t *track.Track) bool {
	s := c.tracks[t.ID]
	if s == nil || !s.person {
		return false
	}
	if s.paired || (s.frames > 0 && float64(s.rider) >= c.r.RiderShare*float64(s.frames)) {
		return true
	}
	return c.riding(s, t)
}
