package installer

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"golang.org/x/crypto/chacha20poly1305"
)

// The store is one file: magic, 24-byte nonce, XChaCha20-Poly1305 of the
// JSON state with the magic as additional data. The copy before the last
// write is kept next to it.
const (
	fileName   = "installer.vnvr"
	backupName = fileName + ".bak"
	magic      = "VNVRSITE1"
	// magicFamily starts the magic of every version.
	magicFamily = "VNVRSITE"
)

// ErrRead means the store exists but cannot be read (wrong key, damaged, or
// from a newer version). Nothing is written in that case.
var ErrRead = errors.New("Could not read the installer data. Nothing was changed.")

// readFile returns the state in dir, or a fresh one when there is none yet.
func readFile(dir string, key []byte) (*state, error) {
	b, err := os.ReadFile(filepath.Join(dir, fileName))
	if errors.Is(err, fs.ErrNotExist) {
		// Writing never leaves a copy without the file itself.
		if _, err := os.Stat(filepath.Join(dir, backupName)); !errors.Is(err, fs.ErrNotExist) {
			return nil, ErrRead
		}
		return &state{V: stateVersion}, nil
	}
	if err != nil {
		return nil, ErrRead
	}
	return decrypt(b, key)
}

// newer reports whether the file is of a later format: it is not to be
// replaced by an older copy.
func newer(b, key []byte) bool {
	if bytes.HasPrefix(b, []byte(magicFamily)) && !bytes.HasPrefix(b, []byte(magic)) {
		return true
	}
	aead, err := chacha20poly1305.NewX(key)
	head := len(magic) + chacha20poly1305.NonceSizeX
	if err != nil || len(b) < head {
		return false
	}
	plain, err := aead.Open(nil, b[len(magic):head], b[head:], []byte(magic))
	var v struct {
		V int `json:"v"`
	}
	return err == nil && json.Unmarshal(plain, &v) == nil && v.V > stateVersion
}

// restoreFile replaces an unreadable or missing store with the previous copy.
func restoreFile(dir string, key []byte, now time.Time) (*state, error) {
	name := filepath.Join(dir, fileName)
	bad, err := os.ReadFile(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		bad = nil
	case err != nil:
		return nil, ErrRead
	default:
		if _, err := decrypt(bad, key); err == nil {
			return nil, invalid("The installer data can be read; there is nothing to restore")
		}
		if newer(bad, key) {
			return nil, ErrRead
		}
	}
	prev, err := os.ReadFile(filepath.Join(dir, backupName))
	if err != nil {
		return nil, ErrRead
	}
	st, err := decrypt(prev, key)
	if err != nil {
		return nil, err
	}
	// The copy is one write behind: a package may have been built since, so
	// its revision number is not used again.
	for i := range st.Projects {
		if st.Projects[i].Revision > 0 {
			st.Projects[i].Revision++
		}
	}
	for _, r := range st.Records {
		r.BuiltHash = ""
	}
	out, err := encrypt(st, key)
	if err != nil {
		return nil, ErrSave
	}
	if bad != nil {
		aside := name + ".damaged-" + strconv.FormatInt(now.UnixMilli(), 10)
		if err := replace(aside, bad); err != nil {
			return nil, ErrSave
		}
	}
	// The copy itself stays as it is.
	if err := replace(name, out); err != nil {
		return nil, ErrSave
	}
	return st, nil
}

// setAsideFiles renames the store and its copy; nothing is deleted. A store
// this key reads, or one from a newer version, stays where it is.
func setAsideFiles(dir string, key []byte, now time.Time) error {
	var found []string
	for _, n := range []string{fileName, backupName} {
		name := filepath.Join(dir, n)
		b, err := os.ReadFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || newer(b, key) {
			return ErrRead
		}
		if _, err := decrypt(b, key); err == nil && n == fileName {
			return invalid("The installer data can be read; there is nothing to set aside")
		}
		found = append(found, name)
	}
	if len(found) == 0 {
		return invalid("The installer data can be read; there is nothing to set aside")
	}
	suffix := ".unreadable-" + strconv.FormatInt(now.UnixMilli(), 10)
	// The copy goes first: a store left with only its copy is never written over.
	slices.Reverse(found)
	for _, name := range found {
		if err := os.Rename(name, name+suffix); err != nil {
			return ErrSave
		}
	}
	return nil
}

func decrypt(b, key []byte) (*state, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, ErrRead
	}
	head := len(magic) + aead.NonceSize()
	if len(b) < head || string(b[:len(magic)]) != magic {
		return nil, ErrRead
	}
	plain, err := aead.Open(nil, b[len(magic):head], b[head:], []byte(magic))
	if err != nil {
		return nil, ErrRead
	}
	var s state
	if err := json.Unmarshal(plain, &s); err != nil || s.V != stateVersion {
		return nil, ErrRead
	}
	return &s, nil
}

func encrypt(s *state, key []byte) ([]byte, error) {
	plain, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(magic)+aead.NonceSize())
	copy(out, magic)
	nonce := out[len(magic):]
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(out, nonce, plain, []byte(magic)), nil
}

// writeFile replaces the store atomically, keeping the previous version. The
// store itself is never absent in between.
func writeFile(dir string, key []byte, s *state) error {
	out, err := encrypt(s, key)
	if err != nil {
		return err
	}
	name := filepath.Join(dir, fileName)
	old, err := os.ReadFile(name)
	switch {
	case err == nil:
		if err := replace(filepath.Join(dir, backupName), old); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return replace(name, out)
}

// replace writes b through a temporary file and renames it over name.
func replace(name string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".tmp-*") // mode 0600
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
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
	if err := os.Rename(tmp, name); err != nil {
		return err
	}
	syncDir(filepath.Dir(name))
	return nil
}

// syncDir makes a rename durable. Best effort: the rename has happened, and
// some systems (Windows) cannot sync a directory.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
}
