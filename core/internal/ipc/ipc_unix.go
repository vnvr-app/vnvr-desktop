//go:build !windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"time"
)

// Listen opens the unix socket with mode 0600 in a 0700 directory. A stale
// socket left by a crash is replaced; a live one means another vnvr-core runs.
func Listen(c Config) (net.Listener, error) {
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(c.DataDir, 0o700); err != nil {
		return nil, err
	}
	p := c.SocketPath()
	if _, err := os.Lstat(p); err == nil {
		if conn, err := net.DialTimeout("unix", p, 500*time.Millisecond); err == nil {
			conn.Close()
			return nil, fmt.Errorf("another vnvr-core is listening on %s", p)
		}
		if err := os.Remove(p); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	l, err := net.Listen("unix", p)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(p, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	// The socket file is removed when the listener closes.
	l.(*net.UnixListener).SetUnlinkOnClose(true)
	return l, nil
}

// Dial connects to a running vnvr-core.
func Dial(ctx context.Context, c Config) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", c.SocketPath())
}

func writePrivateFile(_ Config, path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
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
