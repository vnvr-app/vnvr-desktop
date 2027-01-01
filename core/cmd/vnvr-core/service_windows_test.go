//go:build windows

package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const testService = "vnvr-core-test"

// As a service this program is TestServiceStartsAgain's: it notes each start
// in the file named by its last argument, and ends by itself as the core does
// to apply a restore.
func TestMain(m *testing.M) {
	if is, _ := svc.IsWindowsService(); is {
		_ = svc.Run(testService, endsByItself{})
		return
	}
	os.Exit(m.Run())
}

type endsByItself struct{}

func (endsByItself) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	f, err := os.OpenFile(os.Args[len(os.Args)-1], os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, _ = f.WriteString("x")
		f.Close()
	}
	// A core whose data folder is a file fails as soon as it runs.
	return (&service{c: config{DataDir: os.Args[0]}, log: slog.New(slog.DiscardHandler)}).Execute(nil, req, status)
}

// Windows starts the service again when the core ends by itself. Before, it
// stayed off after a restore. It registers a real service, so only CI runs it.
func TestServiceStartsAgain(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") == "" {
		t.Skip("registers a Windows service: CI only")
	}
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	starts := filepath.Join(t.TempDir(), "starts")
	s, err := m.CreateService(testService, exe, mgr.Config{StartType: mgr.StartManual}, starts)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	defer func() {
		_ = s.Delete()
		_ = stop(s)
	}()
	if err := restartAfterFailure(s); err != nil {
		t.Fatal(err)
	}
	_ = s.Start() // it may have ended before Start returns
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if b, _ := os.ReadFile(starts); len(b) >= 2 {
			return
		}
	}
	b, _ := os.ReadFile(starts)
	t.Fatalf("started %d time(s)", len(b))
}

// The service command line must read back as the same arguments, spaces and
// trailing backslashes included.
func TestServiceCommandLineRoundTrip(t *testing.T) {
	want := []string{`C:\Program Files\VNVR\vnvr-core.exe`, "--data-dir", `C:\Users\An Nguyen\AppData\Local\VNVR\`,
		"--allow-sid", "S-1-5-21-1-2-3-1001", "--log-file"}
	got, err := windows.DecomposeCommandLine(commandLine(want[0], want[1:]...))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
