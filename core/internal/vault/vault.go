// Package vault keeps device passwords encrypted at rest: DPAPI on Windows,
// Keychain on macOS, and an encrypted file elsewhere (development and VNVR Box).
package vault

import "errors"

var ErrNotFound = errors.New("secret not found")

// Vault stores small secrets by key (for example "device/<id>").
type Vault interface {
	Put(key string, secret []byte) error
	Get(key string) ([]byte, error)
	Delete(key string) error
}
