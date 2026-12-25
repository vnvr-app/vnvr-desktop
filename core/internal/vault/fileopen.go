package vault

import "path/filepath"

// OpenFileVault opens a FileVault in o.Dir. The key comes from o.Passphrase
// (Argon2id, salt in Dir/vault.salt) or, without a passphrase, from the key
// file Dir/vault.key (mode 0600).
func OpenFileVault(o Options) (*FileVault, error) {
	var key []byte
	var err error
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
	return NewFileVault(filepath.Join(o.Dir, "secrets"), key)
}
