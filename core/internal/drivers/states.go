package drivers

import "context"

// ChannelState is whether a recorder gets a picture from one of its cameras.
type ChannelState int

const (
	StateUnknown ChannelState = iota
	StateUp
	StateDown
	// StateUnused: the input is empty or turned off on the recorder.
	StateUnused
)

// ChannelStates is what a recorder says about its cameras, by channel (from 1).
type ChannelStates struct {
	Known map[int]ChannelState
	// Others is the state of the channels not in Known.
	Others ChannelState
}

// Of is the state of a channel.
func (s ChannelStates) Of(ch int) ChannelState {
	if v, ok := s.Known[ch]; ok {
		return v
	}
	return s.Others
}

// StateReader is the optional capability to tell which cameras of a recorder
// are connected, with one or two small requests: it is asked every minute.
// ErrUnsupported means the device answered but does not say.
type StateReader interface {
	ChannelStates(ctx context.Context, t Target) (ChannelStates, error)
}
