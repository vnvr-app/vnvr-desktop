package vault

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

// KeySize is the size of a FileVault key.
const KeySize = chacha20poly1305.KeySize

// fileMagic prefixes every sealed file so a format change can be detected.
var fileMagic = []byte("vnvr-vault-v1\x00")

// FileVault keeps each secret in its own file, sealed with XChaCha20-Poly1305.
// The secret's key is bound as additional data, so a file renamed to another
// key fails to open. Used on Linux and for development; Windows and macOS use
// DPAPI and the Keychain (see Open).
type FileVault struct {
	dir  string
	aead interface {
		NonceSize() int
		Seal(dst, nonce, plaintext, additionalData []byte) []byte
		Open(dst, nonce, ciphertext, additionalData []byte) ([]byte, error)
	}
	mu sync.Mutex
}

// NewFileVault opens (creating if needed) a vault directory sealed with key.
func NewFileVault(dir string, key []byte) (*FileVault, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("vault key must be %d bytes", KeySize)
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &FileVault{dir: dir, aead: aead}, nil
}

// KeyFromPassphrase derives a FileVault key with Argon2id. salt must be at
// least 16 random bytes, stored next to the vault (it is not secret).
func KeyFromPassphrase(passphrase, salt []byte) ([]byte, error) {
	if len(passphrase) == 0 {
		return nil, errors.New("empty passphrase")
	}
	if len(salt) < 16 {
		return nil, errors.New("salt too short")
	}
	return argon2.IDKey(passphrase, salt, 3, 64*1024, 4, KeySize), nil
}

// LoadOrCreateSalt reads a salt file, creating a random one if missing.
func LoadOrCreateSalt(path string) ([]byte, error) {
	return loadOrCreateRandom(path, 16)
}

// LoadOrCreateKeyFile reads a raw key file (mode 0600), creating a random one if
// missing. It protects secrets only as well as the file permissions do: use it
// for development or where no OS key store exists.
func LoadOrCreateKeyFile(path string) ([]byte, error) {
	return loadOrCreateRandom(path, KeySize)
}

func loadOrCreateRandom(path string, n int) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		if len(b) != n {
			return nil, fmt.Errorf("%s: unexpected size", filepath.Base(path))
		}
		return b, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	b = make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(path, b); err != nil {
		return nil, err
	}
	return b, nil
}

func (v *FileVault) path(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	return filepath.Join(v.dir, hex.EncodeToString([]byte(key))+".sec"), nil
}

func (v *FileVault) Put(key string, secret []byte) error {
	p, err := v.path(key)
	if err != nil {
		return err
	}
	nonce := make([]byte, v.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	out := append([]byte{}, fileMagic...)
	out = append(out, nonce...)
	out = v.aead.Seal(out, nonce, secret, []byte(key))
	v.mu.Lock()
	defer v.mu.Unlock()
	return writeFileAtomic(p, out)
}

func (v *FileVault) Get(key string) ([]byte, error) {
	p, err := v.path(key)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	b, err := os.ReadFile(p)
	v.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	ns := v.aead.NonceSize()
	if len(b) < len(fileMagic)+ns || string(b[:len(fileMagic)]) != string(fileMagic) {
		return nil, errors.New("vault: corrupt secret file")
	}
	b = b[len(fileMagic):]
	pt, err := v.aead.Open(nil, b[:ns], b[ns:], []byte(key))
	if err != nil {
		return nil, errors.New("vault: cannot decrypt secret (wrong key or tampered file)")
	}
	return pt, nil
}

func (v *FileVault) Delete(key string) error {
	p, err := v.path(key)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// checkKey rejects keys that are empty or absurdly long.
func checkKey(key string) error {
	if key == "" || len(key) > 200 {
		return errors.New("vault: invalid key")
	}
	return nil
}

// writeFileAtomic writes b to path with mode 0600 through a temporary file.
func writeFileAtomic(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil && !isWindows {
		f.Close()
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
