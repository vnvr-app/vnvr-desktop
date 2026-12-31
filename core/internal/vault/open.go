package vault

import "runtime"

const isWindows = runtime.GOOS == "windows"

// Options selects where Open keeps secrets.
type Options struct {
	// Dir is the vault directory (DPAPI blobs, or FileVault files).
	Dir string
	// Service names the Keychain service on macOS. Default "app.vnvr.core".
	Service string
	// Passphrase, when set on a platform that uses FileVault, derives the key
	// with Argon2id instead of reading a key file.
	Passphrase []byte
	// UseEnvelope wraps the random 32-byte master key in vault.key.sealed
	// using Passphrase (Argon2id + XChaCha20-Poly1305) and atomically migrates
	// any existing plaintext vault.key without rewriting secrets/*.sec.
	UseEnvelope bool
}

// Open returns the native vault for this platform:
//   - Windows: DPAPI blobs in Dir (see dpapi_windows.go for the scope).
//   - macOS (cgo): generic passwords in the login Keychain.
//   - otherwise: FileVault in Dir, keyed by Passphrase or by Dir/vault.key.
func Open(o Options) (Vault, error) {
	if o.Service == "" {
		o.Service = "app.vnvr.core"
	}
	return openNative(o)
}
