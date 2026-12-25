package installer

import (
	"context"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
)

// MethodSend posts a built package to a desktop waiting on this network. It is
// not a Service method: the store is not held while the network answers.
const MethodSend = "handover.send"

const sendTimeout = 30 * time.Second

// SendPackage runs MethodSend: {receiveLink, packet} -> {}. Success means the
// computer has the package, not that someone accepted it.
func SendPackage(ctx context.Context, paramsJSON string) (string, error) {
	p, err := params[struct {
		ReceiveLink string `json:"receiveLink"`
		Packet      string `json:"packet"`
	}]([]byte(paramsJSON))
	if err != nil || p.Packet == "" {
		return "", invalid("parameters")
	}
	link, err := handover.ParseReceiveLink(p.ReceiveLink, time.Now())
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	if err := handover.Send(ctx, link, []byte(p.Packet)); err != nil {
		return "", err
	}
	return "{}", nil
}
