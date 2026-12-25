package pairing

import "github.com/vnvr-app/vnvr-desktop/core/internal/hub/pairclient"

// The client side lives in package pairclient; these keep the old names.
var (
	Pair      = pairclient.Pair
	PairWith  = pairclient.PairWith
	PinnedTLS = pairclient.PinnedTLS

	ErrToken    = pairclient.ErrToken
	ErrRejected = pairclient.ErrRejected
	ErrTimeout  = pairclient.ErrTimeout
	ErrBusy     = pairclient.ErrBusy
	ErrNoHub    = pairclient.ErrNoHub
	ErrPin      = pairclient.ErrPin
)
