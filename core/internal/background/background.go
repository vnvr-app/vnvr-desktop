// Package background keeps the core running when the app window is closed,
// while recording on this computer is on: a Windows service already does;
// on macOS a per-user LaunchAgent starts the core at login. A flag file in
// the data directory tells the app not to stop the core when it quits.
package background

import (
	"errors"
	"os"
	"path/filepath"
)

// Modes reported to the UI.
const (
	ModeService = "service" // Windows service: always running
	ModeLogin   = "login"   // starts at login and keeps running after the app quits
	ModeApp     = "app"     // runs only while the app is open
)

// FlagFile is the file, in the data directory, that asks the app to leave
// the core running when it quits.
const FlagFile = "keep-running"

// Runner turns background running on and off.
type Runner interface {
	Mode() string
	Set(on bool) error
}

// Service is a core already run by the Windows service manager.
type Service struct{}

func (Service) Mode() string   { return ModeService }
func (Service) Set(bool) error { return nil }

// setFlag writes or removes the keep-running flag.
func setFlag(dataDir string, on bool) error {
	p := filepath.Join(dataDir, FlagFile)
	if on {
		return os.WriteFile(p, []byte("recording on this computer is on\n"), 0o600)
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// FlagOnly only writes the flag: the core keeps running after the app quits
// but does not start at login (Linux and others).
type FlagOnly struct{ DataDir string }

func (FlagOnly) Mode() string        { return ModeApp }
func (f FlagOnly) Set(on bool) error { return setFlag(f.DataDir, on) }
