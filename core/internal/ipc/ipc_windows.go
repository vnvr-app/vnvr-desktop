//go:build windows

package ipc

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// sddl builds a protected DACL granting full access to SYSTEM, the account
// running vnvr-core and every allowed SID, and nobody else.
func sddl(c Config) (string, error) {
	tok := windows.GetCurrentProcessToken()
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", err
	}
	sids := []string{"SY", u.User.Sid.String()}
	for _, s := range c.AllowSIDs {
		if _, err := windows.StringToSid(s); err != nil {
			return "", fmt.Errorf("invalid SID %q: %w", s, err)
		}
		sids = append(sids, s)
	}
	d := "D:P"
	for _, s := range sids {
		d += "(A;;GA;;;" + s + ")"
	}
	return d, nil
}

// Listen opens \\.\pipe\<name> with a DACL limited to SYSTEM, the account
// running vnvr-core and Config.AllowSIDs. Remote (network) clients are refused
// by go-winio's default of rejecting remote clients.
func Listen(c Config) (net.Listener, error) {
	sd, err := sddl(c)
	if err != nil {
		return nil, err
	}
	return winio.ListenPipe(c.PipePath(), &winio.PipeConfig{
		SecurityDescriptor: sd,
		InputBufferSize:    64 << 10,
		OutputBufferSize:   64 << 10,
	})
}

// Dial connects to a running vnvr-core.
func Dial(ctx context.Context, c Config) (net.Conn, error) {
	return winio.DialPipeContext(ctx, c.PipePath())
}

func writePrivateFile(c Config, path string, b []byte) error {
	sd, err := sddl(c)
	if err != nil {
		return err
	}
	desc, err := windows.SecurityDescriptorFromString(sd)
	if err != nil {
		return err
	}
	dacl, _, err := desc.DACL()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	// Lock the file down before the secret is written into it.
	if err := windows.SetNamedSecurityInfo(tmp, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
