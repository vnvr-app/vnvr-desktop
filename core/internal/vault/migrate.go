package vault

import "errors"

// MigratingVault keeps every secret in primary and moves secrets out of an
// older legacy vault the first time each one is read. A secret found only
// in legacy is copied to primary, then deleted from legacy.
//
// macOS uses it to move from one Keychain item per secret (each item could
// raise its own password dialog) to a FileVault sealed with a single
// Keychain key (see keychain_darwin.go). Only the secrets VNVR still reads
// are moved, so a dialog for an old item appears at most once.
type MigratingVault struct {
	primary Vault
	legacy  Vault
}

// NewMigratingVault reads and writes primary, falling back to legacy on reads.
func NewMigratingVault(primary, legacy Vault) *MigratingVault {
	return &MigratingVault{primary: primary, legacy: legacy}
}

func (v *MigratingVault) Put(key string, secret []byte) error {
	return v.primary.Put(key, secret)
}

func (v *MigratingVault) Get(key string) ([]byte, error) {
	b, err := v.primary.Get(key)
	if !errors.Is(err, ErrNotFound) {
		return b, err
	}
	b, err = v.legacy.Get(key)
	if err != nil {
		return nil, err
	}
	if err := v.primary.Put(key, b); err != nil {
		return nil, err
	}
	// Best effort: the copy in primary is what counts from now on.
	_ = v.legacy.Delete(key)
	return b, nil
}

func (v *MigratingVault) Delete(key string) error {
	if err := v.primary.Delete(key); err != nil {
		return err
	}
	return v.legacy.Delete(key)
}
