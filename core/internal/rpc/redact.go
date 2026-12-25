package rpc

import "github.com/vnvr-app/vnvr-desktop/core/internal/redact"

// Redact removes credentials embedded in URLs from s, for logging errors that
// may quote a source URL.
func Redact(s string) string {
	return redact.Secrets(s)
}
