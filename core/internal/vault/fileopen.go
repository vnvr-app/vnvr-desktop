package vault

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// OpenFileVault opens a FileVault in o.Dir. When vault.key.sealed exists or
// o.UseEnvelope is set, the random master key is wrapped in an authenticated
// Argon2id + XChaCha20-Poly1305 envelope and fails closed on missing/wrong
// passphrase. Otherwise upstream vault.salt / vault.key behavior is kept.
func OpenFileVault(o Options) (*FileVault, error) {
	if err := os.MkdirAll(o.Dir, 0o700); err != nil {
		return nil, err
	}
	lf, err := os.OpenFile(filepath.Join(o.Dir, lockFileName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	defer lf.Close()
	if err := lockFile(lf); err != nil {
		return nil, err
	}
	defer func() { _ = unlockFile(lf) }()

	_, sealedErr := os.Stat(filepath.Join(o.Dir, sealedKeyFile))
	if sealedErr == nil || o.UseEnvelope {
		mk, err := openEnvelopeMasterKeyLocked(o.Dir, o.Passphrase)
		if err != nil {
			return nil, err
		}
		defer ZeroBytes(mk)
		return NewFileVault(filepath.Join(o.Dir, "secrets"), mk)
	}
	if !errors.Is(sealedErr, fs.ErrNotExist) {
		return nil, sealedErr
	}

	var key []byte
	if len(o.Passphrase) > 0 {
		var salt []byte
		salt, err = LoadOrCreateSalt(filepath.Join(o.Dir, "vault.salt"))
		if err != nil {
			return nil, err
		}
		key, err = KeyFromPassphrase(o.Passphrase, salt)
	} else {
		key, err = LoadOrCreateKeyFile(filepath.Join(o.Dir, "vault.key"))
	}
	if err != nil {
		return nil, err
	}
	defer ZeroBytes(key)
	return NewFileVault(filepath.Join(o.Dir, "secrets"), key)
}
