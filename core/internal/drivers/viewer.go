package drivers

import (
	"context"
	"errors"
)

// ErrUserExists: the device already has an account of that name.
var ErrUserExists = errors.New("drivers: user already exists")

// ViewerCreator adds an account that may only view. A driver implements it
// only where the vendor's user API is one VNVR can rely on to grant no more
// than viewing.
type ViewerCreator interface {
	AddViewer(ctx context.Context, t Target, user, password string) error
}
