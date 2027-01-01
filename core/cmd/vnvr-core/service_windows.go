//go:build windows

package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ipc"
)

// serviceAccount is the virtual account the service runs as: it exists as soon as the service does and needs no password.
const serviceAccount = `NT SERVICE\` + serviceName

// serviceCommand handles `vnvr-core service install|uninstall|stop`, run by
// the NSIS installer (ui/src-tauri/windows/hooks.nsh) from an elevated
// process of the installing user. It returns the process exit code.
func serviceCommand(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: vnvr-core service install|uninstall|stop")
		return 2
	}
	var err error
	switch args[0] {
	case "install":
		err = installService(args[1:])
	case "uninstall":
		err = uninstallService()
	case "stop":
		err = stopService()
	default:
		err = fmt.Errorf("unknown service command %q", args[0])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-core service:", err)
		return 1
	}
	return 0
}

// installService registers (or updates) the vnvr-core service: automatic
// start, the virtual account, restart after a failure, and the installing user's data folder, media folder and SID. Running
// it again on an upgrade rewrites the configuration and restarts the service.
func installService(args []string) error {
	fs := flag.NewFlagSet("service install", flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", `data folder (default: the installing user's %LOCALAPPDATA%\VNVR)`)
	mediaDir := fs.String("media-dir", "", `clips and pictures (default: the installing user's Videos\VNVR)`)
	sid := fs.String("allow-sid", "", "SID allowed on the pipe and token (default: the installing user)")
	noStart := fs.Bool("no-start", false, "register without starting")
	if err := fs.Parse(args); err != nil {
		return err
	}

	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if *sid == "" {
		u, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			return fmt.Errorf("installing user: %w", err)
		}
		*sid = u.User.Sid.String()
	}
	if *dataDir == "" {
		if *dataDir, err = ipc.DefaultDataDir(); err != nil {
			return err
		}
	}
	if *mediaDir == "" {
		videos, err := windows.KnownFolderPath(windows.FOLDERID_Videos, 0)
		if err != nil {
			return fmt.Errorf("videos folder: %w", err)
		}
		*mediaDir = filepath.Join(videos, "VNVR")
	}
	for _, d := range []string{*dataDir, *mediaDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}

	bin := commandLine(exe, "--data-dir", *dataDir, "--media-dir", *mediaDir, "--allow-sid", *sid, "--log-file")
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()

	s, err := m.OpenService(serviceName)
	if err == nil {
		if err := stop(s); err != nil {
			s.Close()
			return err
		}
		c, err := s.Config()
		if err != nil {
			s.Close()
			return err
		}
		c.BinaryPathName = bin
		c.StartType = mgr.StartAutomatic
		c.ServiceStartName = serviceAccount
		c.DisplayName = "VNVR Core"
		c.Description = serviceDescription
		if err := s.UpdateConfig(c); err != nil {
			s.Close()
			return fmt.Errorf("update service: %w", err)
		}
	} else {
		s, err = m.CreateService(serviceName, exe, mgr.Config{
			StartType:        mgr.StartAutomatic,
			ServiceStartName: serviceAccount,
			DisplayName:      "VNVR Core",
			Description:      serviceDescription,
			ErrorControl:     mgr.ErrorNormal,
		})
		if err != nil {
			return fmt.Errorf("create service: %w", err)
		}
		// CreateService quotes args its own way; set the exact command line.
		c, err := s.Config()
		if err == nil {
			c.BinaryPathName = bin
			err = s.UpdateConfig(c)
		}
		if err != nil {
			s.Close()
			return fmt.Errorf("configure service: %w", err)
		}
	}
	defer s.Close()

	if err := restartAfterFailure(s); err != nil {
		return err
	}

	// The virtual account exists now: let it write the user's VNVR folders.
	for _, d := range []string{*dataDir, *mediaDir} {
		if err := grantModify(d, serviceAccount); err != nil {
			return err
		}
	}

	fmt.Printf("service %s: %s\n", serviceName, bin)
	if *noStart {
		return nil
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("start service: %w", err)
	}
	return nil
}

// restartAfterFailure starts the service again 3 s after it ends by itself,
// and every minute once it has failed three times within an hour.
func restartAfterFailure(s *mgr.Service) error {
	soon := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 3 * time.Second}
	later := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: time.Minute}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{soon, soon, soon, later}, uint32(time.Hour/time.Second)); err != nil {
		return fmt.Errorf("recovery actions: %w", err)
	}
	// Without this Windows restarts only a process that crashed, not one that
	// reports a failure and stops, as the core does to apply a restore.
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return fmt.Errorf("recovery after a failure: %w", err)
	}
	return nil
}

const serviceDescription = "VNVR background service: cameras, recorders and the local connection used by the VNVR app."

// uninstallService stops and removes the service. A missing service is fine.
func uninstallService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return err
	}
	defer s.Close()
	if err := stop(s); err != nil {
		return err
	}
	if err := s.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return fmt.Errorf("delete service: %w", err)
	}
	return nil
}

// stopService stops the service so an upgrade can replace its files.
func stopService() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		return err
	}
	defer s.Close()
	return stop(s)
}

// stop asks the service to stop and waits up to 30 s for it (and go2rtc,
// which it stops first) to exit.
func stop(s *mgr.Service) error {
	st, err := s.Query()
	if err != nil {
		return err
	}
	if st.State == svc.Stopped {
		return nil
	}
	if st.State != svc.StopPending {
		if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return fmt.Errorf("stop service: %w", err)
		}
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if st, err = s.Query(); err != nil {
			return err
		}
		if st.State == svc.Stopped {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return errors.New("service did not stop within 30 s")
}

// grantModify adds an inheritable Modify entry for account on dir. The entry
// propagates to what is already inside.
func grantModify(dir, account string) error {
	icacls := filepath.Join(os.Getenv("SystemRoot"), "System32", "icacls.exe")
	out, err := exec.Command(icacls, dir, "/grant", account+":(OI)(CI)M", "/Q").CombinedOutput()
	if err != nil {
		return fmt.Errorf("grant %s on %s: %v: %s", account, dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// commandLine quotes exe and args the way the service control manager and
// Go's flag parsing (CommandLineToArgv rules) read them back.
func commandLine(exe string, args ...string) string {
	parts := []string{syscall.EscapeArg(exe)}
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	return strings.Join(parts, " ")
}
