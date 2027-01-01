package offsite

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"filippo.io/age"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
)

// Encrypted files: each installation has a key pair. Files are encrypted to
// the public key with age, so the same free tools open them; the private key
// lies in the vault here and, locked with the user's password, beside the
// files, so that a new computer needs only the password.

const keyFile = "vnvr-key.age"

// key is a key pair and its copy locked with the password.
type key struct {
	Identity string `json:"identity"`
	Locked   []byte `json:"locked"`
	// At is the storage the locked copy was put on.
	At string `json:"at,omitempty"`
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
		m[""] = key{Identity: identity, Locked: locked}
		m[me] = key{Identity: identity}
	})
}

// shareKey puts the locked key beside the files before the first encrypted
// one: files nobody can open later would be worthless.
func (s *Service) shareKey(ctx context.Context, o remote.Objects, tgt, folder string) (*age.X25519Identity, error) {
	k := s.keys()[""]
	if k.Identity == "" {
		return nil, ErrNoPassword
	}
	id, err := age.ParseX25519Identity(k.Identity)
	if err != nil {
		return nil, err
	}
	at := tgt + "/" + folder
	if k.At == at {
		return id, nil
	}
	if _, err := o.Put(ctx, folder+"/"+keyFile, bytes.NewReader(k.Locked), int64(len(k.Locked)), "", func(string) {}); err != nil {
		return nil, err
	}
	me, err := s.o.Install()
	if err != nil {
		return nil, err
	}
	return id, s.changeKeys(func(m map[string]key) {
		if now := m[""]; bytes.Equal(now.Locked, k.Locked) {
			now.At = at
			m[""] = now
		}
		m[me] = key{Identity: k.Identity}
	})
}

// Unlock opens the files of another computer with its password.
func (s *Service) Unlock(ctx context.Context, password string) (int, error) {
	o, tgt, err := s.dest(s.Config(ctx))
	if err != nil {
		return 0, err
	}
	rows, err := s.o.DB.QueryContext(ctx, `SELECT DISTINCT install, substr(path, 1, instr(path, '/') - 1) FROM offsite_files WHERE state = ? AND target = ? AND encrypted = 1`, FileSent, tgt)
	if err != nil {
		return 0, err
	}
	folders := map[string]string{}
	for rows.Next() {
		var in, folder string
		if err := rows.Scan(&in, &folder); err == nil {
			folders[in] = folder
		}
	}
	rows.Close()
	keys, opened := s.keys(), 0
	locked := 0
	for in, folder := range folders {
		if keys[in].Identity != "" {
			continue
		}
		locked++
		x, err := o.Stat(ctx, remote.Object{Path: folder + "/" + keyFile, ID: s.keyID(ctx, o, folder)})
		if errors.Is(err, remote.ErrMissing) {
			continue
		}
		if err != nil {
			return opened, err
		}
		r, err := o.Read(ctx, x, 0)
		if err != nil {
			return opened, err
		}
		b, err := io.ReadAll(io.LimitReader(r, 64<<10))
		r.Close()
		if err != nil {
			return opened, err
		}
		id, err := age.NewScryptIdentity(password)
		if err != nil {
			return opened, ErrPassword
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
		if err := s.changeKeys(func(m map[string]key) { m[in] = key{Identity: string(secret)} }); err != nil {
			return opened, err
		}
		opened++
		s.nameFiles(ctx, tgt, in, string(secret))
	}
	if opened == 0 && locked > 0 {
		return 0, ErrPassword
	}
	return opened, nil
}

// keyID finds the key file's id: some services read files only by id.
func (s *Service) keyID(ctx context.Context, o remote.Objects, folder string) string {
	id := ""
	_ = o.Walk(ctx, folder, func(x remote.Object) error {
		if x.Path == folder+"/"+keyFile {
			id = x.ID
			return errors.New("found")
		}
		return nil
	})
	return id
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
	l, err := s.query(ctx, `WHERE state = ? AND target = ? AND install = ? AND encrypted = 1 AND camera = ''`, FileSent, tgt, install)
	if err != nil {
		return
	}
	for _, f := range l {
		if named(&f, identity) {
			_, _ = s.o.DB.ExecContext(ctx, `UPDATE offsite_files SET camera = ?, kind = ?, label = ?, end_ms = ? WHERE id = ?`, f.Camera, f.Kind, f.Label, f.End.UnixMilli(), f.ID)
		}
	}
}

func named(f *File, identity string) bool {
	base := strings.TrimSuffix(f.Path[strings.LastIndexByte(f.Path, '/')+1:], ".mp4.age")
	if len(base) < 10 {
		return false
	}
	t, ok := openTag(identity, base[9:])
	if ok {
		f.Camera, f.Kind, f.Label, f.End = t.Camera, t.Kind, t.Label, f.Start.Add(seconds(t.Secs))
	}
	return ok
}
