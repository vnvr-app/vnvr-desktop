package app

import (
	"errors"
	"fmt"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

func TestPlaybackErrSaysWhoRefused(t *testing.T) {
	if got := playbackErr(fmt.Errorf("hikvision: %w: HTTP status 400, badXmlContent", drivers.ErrRefused)); !errors.Is(got, errRefused) {
		t.Fatalf("refused search: %v", got)
	}
	if got := playbackErr(drivers.ErrAuth); !errors.Is(got, errDeviceAuth) {
		t.Fatalf("wrong password: %v", got)
	}
}
