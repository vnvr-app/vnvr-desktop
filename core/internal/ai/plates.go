package ai

import "context"

// MainStreams is implemented by Streams that can also give a channel's main
// stream: a channel that reads plates is analysed on it, because a plate on
// the sub stream is a few pixels wide.
type MainStreams interface {
	AcquireMain(ctx context.Context, deviceID string, channel int) (name string, release func(), err error)
}

// acquire holds the stream a channel is analysed on: the main stream when it
// reads plates or recognises people and Streams offers it, else the sub
// stream.
func (m *Manager) acquire(ctx context.Context, k chanKey, main bool) (string, func(), error) {
	if ms, ok := m.o.Streams.(MainStreams); ok && main {
		return ms.AcquireMain(ctx, k.device, k.channel)
	}
	return m.o.Streams.Acquire(ctx, k.device, k.channel)
}
