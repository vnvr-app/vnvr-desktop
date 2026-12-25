package vnvrmobile

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// logKeep is how large the log file of earlier runs may be before a new run
// starts it over.
const logKeep = 256 << 10

var logFile = sync.OnceValue(func() io.Writer {
	name := filepath.Join(os.TempDir(), "vnvr-core.log")
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(name); err == nil && st.Size() > logKeep {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(name, flags, 0o600)
	if err != nil {
		return io.Discard
	}
	return f
})

// newLog writes Info and above to stderr, which ends up in the phone's own
// log (Console on iOS, logcat on Android), and to a small file in the app's
// temporary folder: nothing leaves the phone. No credentials go in and serials
// are masked; an error can name a device's address.
func newLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.MultiWriter(logFile(), os.Stderr), &slog.HandlerOptions{Level: slog.LevelInfo}))
}
