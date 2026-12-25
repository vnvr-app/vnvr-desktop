package announce

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

// TestLiveAnnounce advertises a test Hub on this machine's LAN for 15 s, to
// check it from another machine (VNVR scan) or with the system's own mDNS
// browser (macOS: dns-sd -B _vnvr._tcp). It only runs when
// VNVR_ANNOUNCE_LIVE=1.
func TestLiveAnnounce(t *testing.T) {
	if os.Getenv("VNVR_ANNOUNCE_LIVE") != "1" {
		t.Skip("set VNVR_ANNOUNCE_LIVE=1 to announce on the real network")
	}
	a := New(Options{Logger: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	a.Start(testKey(), func() proto.DiscoverInfo { return proto.DiscoverInfo{Name: "VNVR test Hub"} })
	time.Sleep(15 * time.Second)
	a.Stop()
}
