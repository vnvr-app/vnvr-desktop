package offsite

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
)

// Encrypted files: each installation has a key pair. Files are encrypted to
// the public key with age, so the same free tools open them; the private key
// lies in the vault here and, locked with the user's password, beside the
// files, so that a new computer needs only the password.

// keyName is the file of a locked key. The mark of the key in it keeps one
// from replacing another: a computer restored from a backup goes on with that
// one's key, and its earlier files still need theirs.
func keyName(identity string) string { return keyPrefix + keyMark(identity) + ".age" }

const keyPrefix = "vnvr-key-"

func keyMark(identity string) string {
	h := sha256.Sum256([]byte("vnvr offsite key\n" + identity))
	return hex.EncodeToString(h[:4])
}

// keyCheck is how often the locked key is looked for on the storage: without
// it the password opens nothing on a new computer.
const keyCheck = time.Hour

// key is a key pair and its copy locked with the password.
type key struct {
	Identity string `json:"identity"`
	Locked   []byte `json:"locked"`
	// At is the storage the locked copy was put on, RemoteID what it is
	// called there.
	At       string `json:"at,omitempty"`
	RemoteID string `json:"remoteId,omitempty"`
	// Also are other keys files of the same installation were made with.
	Also []string `json:"also,omitempty"`
}

func (k key) all() []string {
	if k.Identity == "" {
		return k.Also
	}
	return append([]string{k.Identity}, k.Also...)
}

// with returns k knowing identity too.
func (k key) with(identity string) key {
	switch {
	case identity == "" || slices.Contains(k.all(), identity):
	case k.Identity == "":
		k.Identity = identity
	default:
		k.Also = append(slices.Clone(k.Also), identity)
	}
	return k
}

// MergeKeys is what the vault holds after a restore: the restored keys, and
// those this computer had, or what it sent could never be opened again.
func MergeKeys(current, restored []byte) []byte {
	was, out := map[string]key{}, map[string]key{}
	if json.Unmarshal(restored, &out) != nil || out == nil {
		return current
	}
	if json.Unmarshal(current, &was) != nil {
		return restored
	}
	for in, k := range was {
		now, ok := out[in]
		if !ok {
			out[in] = k
			continue
		}
		for _, id := range k.all() {
			now = now.with(id)
		}
		out[in] = now
	}
	b, err := json.Marshal(out)
	if err != nil {
		return restored
	}
	return b
}

// identities are all keys known here.
func identities(m map[string]key) []string {
	var out []string
	for _, k := range m {
		for _, id := range k.all() {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out
}

// keys by installation; "" is the one in use here. It is kept on its own
// because a computer restored from a backup has another installation mark and
// goes on with the key it was restored with.
func (s *Service) keys() map[string]key {
	m := map[string]key{}
	if b, err := s.o.Vault.Get(VaultKeys); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (s *Service) changeKeys(change func(map[string]key)) error {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	m := s.keys()
	change(m)
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return s.o.Vault.Put(VaultKeys, b)
}

// HasPassword reports whether encryption is set up.
func (s *Service) HasPassword() bool { return s.keys()[""].Identity != "" }

func (s *Service) lock(identity, password string) ([]byte, error) {
	r, err := age.NewScryptRecipient(password)
	if err != nil {
		return nil, err
	}
	if s.o.WorkFactor > 0 {
		r.SetWorkFactor(s.o.WorkFactor)
	}
	var b bytes.Buffer
	w, err := age.Encrypt(&b, r)
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(w, identity); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// newKey locks this installation's key with a new password, making the key
// the first time. Files sent before stay readable with either.
func (s *Service) newKey(_ context.Context, password string) error {
	me, err := s.o.Install()
	if err != nil {
		return err
	}
	identity := s.keys()[""].Identity
	if identity == "" {
		id, err := age.GenerateX25519Identity()
		if err != nil {
			return err
		}
		identity = id.String()
	}
	locked, err := s.lock(identity, password)
	if err != nil {
		return err
	}
	return s.changeKeys(func(m map[string]key) {
		m[""] = key{Identity: identity, Locked: locked, Also: m[""].Also}
		m[me] = m[me].with(identity)
	})
}

// shareKey puts the locked key beside the files before the first encrypted
// one: files nobody can open later would be worthless. Now and then it looks
// whether the key is still there.
func (s *Service) shareKey(ctx context.Context, o remote.Objects, tgt, folder string) (*age.X25519Identity, error) {
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	k := s.keys()[""]
	if k.Identity == "" {
		return nil, ErrNoPassword
	}
	id, err := age.ParseX25519Identity(k.Identity)
	if err != nil {
		return nil, err
	}
	p := folder + "/" + keyName(k.Identity)
	at := tgt + "/" + p
	now := s.o.Now()
	if k.At == at {
		if d := now.Sub(s.keySeen); d >= 0 && d < keyCheck {
			return id, nil
		}
		there, err := o.Stat(ctx, remote.Object{ID: k.RemoteID, Path: p, Size: int64(len(k.Locked))})
		if err != nil && !errors.Is(err, remote.ErrMissing) {
			return nil, err
		}
		if err == nil && there.Size == int64(len(k.Locked)) {
			s.keySeen = now
			return id, nil
		}
		s.log.Warn("offsite: the key is missing on the storage; sending it again")
	}
	put, err := o.Put(ctx, p, bytes.NewReader(k.Locked), int64(len(k.Locked)), "", func(string) {})
	if err != nil {
		return nil, err
	}
	put.Path = p
	if err := remote.KeepOne(ctx, o, put); err != nil {
		return nil, err
	}
	s.keySeen = now
	me, err := s.o.Install()
	if err != nil {
		return nil, err
	}
	return id, s.changeKeys(func(m map[string]key) {
		if now := m[""]; bytes.Equal(now.Locked, k.Locked) {
			now.At, now.RemoteID = at, put.ID
			m[""] = now
		}
		m[me] = m[me].with(k.Identity)
	})
}

// Unlock opens the files of another computer with its password.
func (s *Service) Unlock(ctx context.Context, password string) (int, error) {
	o, tgt, err := s.dest(s.Config(ctx))
	if err != nil {
		return 0, err
	}
	// What a file is gets its label once a key opens its name.
	rows, err := s.o.DB.QueryContext(ctx, `SELECT DISTINCT install, substr(path, 1, instr(path, '/') - 1) FROM offsite_files WHERE state = ? AND target = ? AND encrypted = 1 AND label = ''`, FileSent, tgt)
	if err != nil {
		return 0, err
	}
	folders := map[string]string{} // folder -> installation
	for rows.Next() {
		var in, folder string
		if err := rows.Scan(&in, &folder); err == nil {
			folders[folder] = in
		}
	}
	rows.Close()
	if len(folders) == 0 {
		return 0, nil
	}
	known := map[string]bool{}
	for _, id := range identities(s.keys()) {
		known[keyName(id)] = true
	}
	// A folder may have several: see keyName. Some services read files only
	// by the id found here.
	var found []remote.Object
	if err := o.Walk(ctx, "", func(x remote.Object) error {
		folder, name, _ := strings.Cut(x.Path, "/")
		if folders[folder] != "" && strings.HasPrefix(name, keyPrefix) && strings.HasSuffix(name, ".age") && !known[name] {
			found = append(found, x)
		}
		return nil
	}); err != nil {
		return 0, err
	}
	opened := map[string]bool{}
	for _, x := range found {
		r, err := o.Read(ctx, x, 0)
		if errors.Is(err, remote.ErrMissing) {
			continue
		}
		if err != nil {
			return len(opened), err
		}
		b, err := io.ReadAll(io.LimitReader(r, 64<<10))
		r.Close()
		if err != nil {
			return len(opened), err
		}
		id, err := age.NewScryptIdentity(password)
		if err != nil {
			return len(opened), ErrPassword
		}
		id.SetMaxWorkFactor(20)
		p, err := age.Decrypt(bytes.NewReader(b), id)
		if err != nil {
			continue // another computer's password
		}
		secret, err := io.ReadAll(io.LimitReader(p, 4096))
		if err != nil {
			continue
		}
		if _, err := age.ParseX25519Identity(string(secret)); err != nil {
			continue
		}
		folder, _, _ := strings.Cut(x.Path, "/")
		in := folders[folder]
		if err := s.changeKeys(func(m map[string]key) { m[in] = m[in].with(string(secret)) }); err != nil {
			return len(opened), err
		}
		opened[in] = true
		s.nameFiles(ctx, tgt, in, string(secret))
	}
	if len(opened) == 0 {
		return 0, ErrPassword
	}
	return len(opened), nil
}

// tag is what an encrypted file's name hides.
type tag struct {
	Camera string `json:"c"`
	Kind   string `json:"k"`
	Label  string `json:"l"`
	Secs   int    `json:"s"`
}

func tagCipher(identity string) cipher.AEAD {
	k := sha256.Sum256([]byte("vnvr offsite names\n" + identity))
	b, err := aes.NewCipher(k[:])
	if err != nil {
		panic(err) // the key has a fixed, valid size
	}
	a, err := cipher.NewGCM(b)
	if err != nil {
		panic(err)
	}
	return a
}

func sealTag(identity string, t tag) string {
	if r := []rune(t.Camera); len(r) > 40 {
		t.Camera = string(r[:40])
	}
	b, _ := json.Marshal(t)
	nonce := make([]byte, 12)
	_, _ = rand.Read(nonce)
	return base64.RawURLEncoding.EncodeToString(tagCipher(identity).Seal(nonce, nonce, b, nil))
}

func openTag(identity, name string) (t tag, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(name)
	if err != nil || len(b) < 12 {
		return t, false
	}
	p, err := tagCipher(identity).Open(nil, b[:12], b[12:], nil)
	return t, err == nil && json.Unmarshal(p, &t) == nil
}

// nameFiles fills in what an installation's encrypted names hide.
func (s *Service) nameFiles(ctx context.Context, tgt, install, identity string) {
	l, err := s.query(ctx, `WHERE state = ? AND target = ? AND install = ? AND encrypted = 1 AND label = ''`, FileSent, tgt, install)
	if err != nil {
		return
	}
	for _, f := range l {
		if named(&f, identity) {
			_, _ = s.o.DB.ExecContext(ctx, `UPDATE offsite_files SET camera = ?, kind = ?, label = ?, end_ms = ? WHERE id = ?`, f.Camera, f.Kind, f.Label, f.End.UnixMilli(), f.ID)
		}
	}
}

// named reads what an encrypted name hides with whichever key opens it.
func named(f *File, identities ...string) bool {
	base := strings.TrimSuffix(f.Path[strings.LastIndexByte(f.Path, '/')+1:], ".mp4.age")
	if len(base) < 10 {
		return false
	}
	for _, id := range identities {
		t, ok := openTag(id, base[9:])
		if !ok {
			continue
		}
		f.Camera, f.Kind, f.Label, f.End = t.Camera, t.Kind, t.Label, f.Start.Add(seconds(t.Secs))
		return true
	}
	return false
}
