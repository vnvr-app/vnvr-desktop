// Package ipc is the local transport between vnvr-core and the desktop UI:
// a named pipe on Windows, a unix socket elsewhere, plus the local token file
// (docs/reference/local-rpc.md, "Đường truyền").
package ipc

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultPipeName is the Windows pipe name: \\.\pipe\vnvr-core.
const DefaultPipeName = "vnvr-core"

// Config says where vnvr-core listens and who may connect.
type Config struct {
	// DataDir holds core.sock (Unix) and core.token.
	DataDir string
	// PipeName is the Windows pipe name without the \\.\pipe\ prefix.
	PipeName string
	// AllowSIDs are extra Windows SIDs (for example the user who installed the
	// app, when vnvr-core runs as a service account) granted access to the pipe
	// and the token file. SYSTEM and the account running vnvr-core always are.
	AllowSIDs []string
}

func (c Config) pipeName() string {
	if c.PipeName == "" {
		return DefaultPipeName
	}
	return c.PipeName
}

// PipePath is the full Windows pipe path.
func (c Config) PipePath() string { return `\\.\pipe\` + c.pipeName() }

// SocketPath is the unix socket path.
func (c Config) SocketPath() string { return filepath.Join(c.DataDir, "core.sock") }

// TokenPath is the local token file path.
func (c Config) TokenPath() string { return filepath.Join(c.DataDir, "core.token") }

// Address describes the endpoint for logs.
func (c Config) Address() string {
	if runtime.GOOS == "windows" {
		return c.PipePath()
	}
	return c.SocketPath()
}

// DefaultDataDir follows the spec: %LOCALAPPDATA%\VNVR on Windows,
// ~/Library/Application Support/VNVR on macOS, $XDG_DATA_HOME/vnvr elsewhere.
func DefaultDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "VNVR"), nil
		}
		return "", errors.New("LOCALAPPDATA is not set")
	case "darwin":
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(h, "Library", "Application Support", "VNVR"), nil
	default:
		if d := os.Getenv("XDG_DATA_HOME"); d != "" {
			return filepath.Join(d, "vnvr"), nil
		}
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(h, ".local", "share", "vnvr"), nil
	}
}

// NewToken returns 32 random bytes, hex encoded.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// WriteToken creates a fresh token and writes it to TokenPath, readable only by
// the allowed accounts (0600 on Unix, a protected DACL on Windows).
func WriteToken(c Config) (string, error) {
	tok, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return "", err
	}
	if err := writePrivateFile(c, c.TokenPath(), []byte(tok)); err != nil {
		return "", err
	}
	return tok, nil
}

// ReadToken reads the token file, as the UI does.
func ReadToken(c Config) (string, error) {
	b, err := os.ReadFile(c.TokenPath())
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// RemoveToken deletes the token file on shutdown.
func RemoveToken(c Config) { _ = os.Remove(c.TokenPath()) }
