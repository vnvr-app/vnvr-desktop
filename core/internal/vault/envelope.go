package vault

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/chacha20poly1305"
)

// [VERIFIED-GOLDEN: vnvr-vm-vault-envelope | 2026-12-31 | DO NOT MODIFY UNLESS TARGETED]
const (
	sealedKeyFile = "vault.key.sealed"
	plainKeyFile  = "vault.key"
	lockFileName  = "vault.lock"
	envelopeSalt       = 16
	envelopeAAD        = "vnvr-master-key-v1"
	maxPassphraseBytes = 4096
)

var envelopeMagic = []byte("vnvr-mkey-v1\x00")

// ZeroBytes clears sensitive byte slices in place.
func ZeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// ReadPassphraseSources loads the vault passphrase from systemd's
// CREDENTIALS_DIRECTORY/vault-passphrase and/or an explicit file path.
// Both must agree if present; files must be regular, private (mode 0600 or
// stricter on Unix), and non-empty after trimming trailing CR/LF.
func ReadPassphraseSources(credDir, filePath string) ([]byte, error) {
	var credPass, filePass []byte
	var err error
	if credDir != "" {
		cp := filepath.Join(credDir, "vault-passphrase")
		if _, statErr := os.Stat(cp); statErr == nil {
			credPass, err = readPassphraseFile(cp)
			if err != nil {
				return nil, fmt.Errorf("vault: systemd credential: %w", err)
			}
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return nil, fmt.Errorf("vault: systemd credential: %w", statErr)
		}
	}
	if filePath != "" {
		filePass, err = readPassphraseFile(filePath)
		if err != nil {
			ZeroBytes(credPass)
			return nil, fmt.Errorf("vault: passphrase file: %w", err)
		}
	}
	if len(credPass) > 0 && len(filePass) > 0 {
		same := bytes.Equal(credPass, filePass)
		ZeroBytes(filePass)
		if !same {
			ZeroBytes(credPass)
			return nil, errors.New("vault: conflicting passphrase sources (CREDENTIALS_DIRECTORY and --vault-passphrase-file)")
		}
		return credPass, nil
	}
	if len(credPass) > 0 {
		return credPass, nil
	}
	return filePass, nil
}

func readPassphraseFile(path string) ([]byte, error) {
	f, err := openNoFollow(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if err := checkPrivateRegularFile(fi); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxPassphraseBytes+1))
	if err != nil {
		ZeroBytes(b)
		return nil, err
	}
	if len(b) > maxPassphraseBytes {
		ZeroBytes(b)
		return nil, fmt.Errorf("passphrase exceeds %d bytes", maxPassphraseBytes)
	}
	trimmed := bytes.TrimRight(b, "\r\n")
	if len(trimmed) == 0 {
		ZeroBytes(b)
		return nil, errors.New("empty passphrase")
	}
	out := append([]byte(nil), trimmed...)
	ZeroBytes(b)
	return out, nil
}

func sealMasterKey(masterKey, passphrase []byte) ([]byte, error) {
	if len(masterKey) != KeySize {
		return nil, fmt.Errorf("vault: master key must be %d bytes", KeySize)
	}
	salt := make([]byte, envelopeSalt)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	kek, err := KeyFromPassphrase(passphrase, salt)
	if err != nil {
		return nil, err
	}
	defer ZeroBytes(kek)
	aead, err := chacha20poly1305.NewX(kek)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(envelopeMagic)+len(salt)+len(nonce)+len(masterKey)+aead.Overhead())
	out = append(out, envelopeMagic...)
	out = append(out, salt...)
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, masterKey, []byte(envelopeAAD))
	return out, nil
}

func openMasterKey(env, passphrase []byte) ([]byte, error) {
	if len(passphrase) == 0 {
		return nil, errors.New("vault: vault.key.sealed requires a passphrase")
	}
	ns := chacha20poly1305.NonceSizeX
	minLen := len(envelopeMagic) + envelopeSalt + ns + KeySize + chacha20poly1305.Overhead
	if len(env) < minLen || !bytes.Equal(env[:len(envelopeMagic)], envelopeMagic) {
		return nil, errors.New("vault: corrupt vault.key.sealed envelope")
	}
	pos := len(envelopeMagic)
	salt := env[pos : pos+envelopeSalt]
	pos += envelopeSalt
	nonce := env[pos : pos+ns]
	ct := env[pos+ns:]

	kek, err := KeyFromPassphrase(passphrase, salt)
	if err != nil {
		return nil, err
	}
	defer ZeroBytes(kek)
	aead, err := chacha20poly1305.NewX(kek)
	if err != nil {
		return nil, err
	}
	mk, err := aead.Open(nil, nonce, ct, []byte(envelopeAAD))
	if err != nil {
		return nil, errors.New("vault: cannot open vault.key.sealed (wrong passphrase or tampered file)")
	}
	if len(mk) != KeySize {
		ZeroBytes(mk)
		return nil, errors.New("vault: unexpected master key size in envelope")
	}
	return mk, nil
}

func verifySampleSecret(secretsDir string, masterKey []byte) error {
	entries, err := os.ReadDir(secretsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sec") {
			continue
		}
		rawKey, err := hex.DecodeString(strings.TrimSuffix(e.Name(), ".sec"))
		if err != nil {
			continue
		}
		fv, err := NewFileVault(secretsDir, masterKey)
		if err != nil {
			return err
		}
		if _, err := fv.Get(string(rawKey)); err != nil {
			return fmt.Errorf("vault: envelope key failed to decrypt existing secret %s: %w", e.Name(), err)
		}
		return nil
	}
	return nil
}

func hasExistingSecrets(secretsDir string) (bool, error) {
	entries, err := os.ReadDir(secretsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sec") {
			return true, nil
		}
	}
	return false, nil
}

func secureDeletePlainKey(path string, expectedKey []byte) error {
	f, err := openNoFollow(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	if err := checkPrivateRegularFile(fi); err != nil {
		f.Close()
		return err
	}
	if fi.Size() != KeySize {
		f.Close()
		return fmt.Errorf("vault: refusing to wipe %s with unexpected size %d", plainKeyFile, fi.Size())
	}
	buf := make([]byte, KeySize)
	if _, err := io.ReadFull(f, buf); err != nil {
		ZeroBytes(buf)
		f.Close()
		return err
	}
	same := bytes.Equal(buf, expectedKey)
	ZeroBytes(buf)
	if !same {
		f.Close()
		return errors.New("vault: plaintext vault.key does not match vault.key.sealed; refusing to delete")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return err
	}
	zeros := make([]byte, KeySize)
	_, werr := f.Write(zeros)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		return err
	}
	return os.Remove(path)
}

func openEnvelopeMasterKeyLocked(dir string, passphrase []byte) ([]byte, error) {
	sealedPath := filepath.Join(dir, sealedKeyFile)
	plainPath := filepath.Join(dir, plainKeyFile)
	saltPath := filepath.Join(dir, "vault.salt")
	secretsDir := filepath.Join(dir, "secrets")

	// Case 1 & 2: sealed envelope already exists -> fail closed on missing/wrong passphrase.
	if env, err := os.ReadFile(sealedPath); err == nil {
		mk, err := openMasterKey(env, passphrase)
		if err != nil {
			return nil, err
		}
		// Recover from interrupted final unlink of plaintext vault.key.
		if _, perr := os.Lstat(plainPath); perr == nil {
			if err := verifySampleSecret(secretsDir, mk); err != nil {
				ZeroBytes(mk)
				return nil, err
			}
			if err := secureDeletePlainKey(plainPath, mk); err != nil {
				ZeroBytes(mk)
				return nil, err
			}
			if err := fsyncDir(dir); err != nil {
				ZeroBytes(mk)
				return nil, err
			}
		} else if !errors.Is(perr, fs.ErrNotExist) {
			ZeroBytes(mk)
			return nil, perr
		}
		return mk, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	if len(passphrase) == 0 {
		return nil, errors.New("vault: passphrase required to create or migrate vault.key.sealed")
	}

	// Case 3: plaintext vault.key exists -> wrap atomically without rewriting secrets/*.sec.
	var mk []byte
	migrating := false
	if b, err := os.ReadFile(plainPath); err == nil {
		if len(b) != KeySize {
			ZeroBytes(b)
			return nil, fmt.Errorf("vault: %s has unexpected size", plainKeyFile)
		}
		mk = b
		migrating = true
	} else if errors.Is(err, fs.ErrNotExist) {
		// Refuse generating a brand-new key if existing secrets or legacy salt exist.
		hasSec, err := hasExistingSecrets(secretsDir)
		if err != nil {
			return nil, err
		}
		if hasSec {
			return nil, errors.New("vault: refusing to generate new master key with existing secrets present")
		}
		if _, serr := os.Stat(saltPath); serr == nil {
			return nil, errors.New("vault: refusing to generate new master key with legacy vault.salt present")
		} else if !errors.Is(serr, fs.ErrNotExist) {
			return nil, serr
		}
		// Case 4: fresh vault with passphrase -> generate master key directly into sealed envelope.
		mk = make([]byte, KeySize)
		if _, err := rand.Read(mk); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}

	env, err := sealMasterKey(mk, passphrase)
	if err != nil {
		ZeroBytes(mk)
		return nil, err
	}
	tmpPath := sealedPath + ".tmp"
	if err := writeFileAtomic(tmpPath, env); err != nil {
		ZeroBytes(mk)
		return nil, err
	}
	// Verify round-trip read + decrypt before committing rename.
	reread, err := os.ReadFile(tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		ZeroBytes(mk)
		return nil, err
	}
	checkKey, err := openMasterKey(reread, passphrase)
	if err != nil || !bytes.Equal(checkKey, mk) {
		ZeroBytes(checkKey)
		_ = os.Remove(tmpPath)
		ZeroBytes(mk)
		return nil, errors.New("vault: envelope round-trip verification failed")
	}
	ZeroBytes(checkKey)
	if migrating {
		if err := verifySampleSecret(secretsDir, mk); err != nil {
			_ = os.Remove(tmpPath)
			ZeroBytes(mk)
			return nil, err
		}
	}
	if err := os.Rename(tmpPath, sealedPath); err != nil {
		_ = os.Remove(tmpPath)
		ZeroBytes(mk)
		return nil, err
	}
	if err := fsyncDir(dir); err != nil {
		ZeroBytes(mk)
		return nil, err
	}
	if migrating {
		if err := secureDeletePlainKey(plainPath, mk); err != nil {
			ZeroBytes(mk)
			return nil, err
		}
		if err := fsyncDir(dir); err != nil {
			ZeroBytes(mk)
			return nil, err
		}
	}
	return mk, nil
}
// [/VERIFIED-GOLDEN]
