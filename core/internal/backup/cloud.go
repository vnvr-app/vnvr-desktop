package backup

// Uploading backups to the user's own storage (package remote). A backup is
// written on this computer first, then sent. A failed upload is retried on
// its own: it never makes a new backup, which would push older ones out.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/backup/remote"
)

// KeyCloud is the setting holding the state of each connection.
const KeyCloud = "backup.cloud"

// outboxKeep is how many backups stay on the computer when they go only to
// a connected storage.
const outboxKeep = 2

const uploadTimeout = 3 * time.Hour

// CloudState is one connection and its last upload.
type CloudState struct {
	Account       string    `json:"account"`
	Pending       string    `json:"pending,omitempty"` // the file still to send
	Uploading     bool      `json:"uploading,omitempty"`
	LastAt        time.Time `json:"lastAt,omitzero"`
	LastSuccessAt time.Time `json:"lastSuccessAt,omitzero"`
	Error         string    `json:"error,omitempty"`
	Reconnect     bool      `json:"reconnect,omitempty"`
	Failures      int       `json:"failures,omitempty"`
	RetryAt       time.Time `json:"retryAt,omitzero"`
}

// Cloud is what the app shows about one service.
type Cloud struct {
	Kind      remote.Kind `json:"kind"`
	Available bool        `json:"available"` // this build can connect it
	Connected bool        `json:"connected"`
	CloudState
}

// openTarget is replaced by tests.
func (s *Service) openTarget(k remote.Kind) (remote.Target, error) {
	saved, ok := remote.Load(s.Vault, k)
	if !ok {
		return nil, remote.ErrReconnect
	}
	if s.Open != nil {
		return s.Open(k, saved)
	}
	gen := s.generation(k)
	return remote.Open(k, saved, func(n remote.Saved) error {
		s.cmu.Lock()
		defer s.cmu.Unlock()
		if s.gen[k] != gen {
			return nil // disconnected or replaced: keep nothing
		}
		return remote.Store(s.Vault, k, n)
	})
}

func (s *Service) generation(k remote.Kind) int {
	s.cmu.Lock()
	defer s.cmu.Unlock()
	return s.gen[k]
}

// retire ends work on a connection that is being replaced or removed. The
// caller holds cmu.
func (s *Service) retire(k remote.Kind) {
	if s.gen == nil {
		s.gen = map[remote.Kind]int{}
	}
	s.gen[k]++
	if cancel := s.cancels[k]; cancel != nil {
		cancel()
		delete(s.cancels, k)
	}
}

func (s *Service) connected(k remote.Kind) bool {
	_, ok := remote.Load(s.Vault, k)
	return ok
}

func (s *Service) anyConnected() bool {
	for _, k := range remote.Kinds {
		if s.connected(k) {
			return true
		}
	}
	return false
}

func (s *Service) cloudStates(ctx context.Context) map[remote.Kind]CloudState {
	m := map[remote.Kind]CloudState{}
	if v, err := s.Store.GetSetting(ctx, KeyCloud); err == nil {
		_ = json.Unmarshal([]byte(v), &m)
	}
	return m
}

// updateCloud changes the state of one connection and tells the app.
func (s *Service) updateCloud(ctx context.Context, k remote.Kind, change func(*CloudState)) {
	s.cmu.Lock()
	m := s.cloudStates(ctx)
	c := m[k]
	change(&c)
	if c == (CloudState{}) {
		delete(m, k)
	} else {
		m[k] = c
	}
	b, _ := json.Marshal(m)
	err := s.Store.SetSetting(ctx, KeyCloud, string(b))
	s.cmu.Unlock()
	if err != nil && s.Logger != nil {
		s.Logger.Warn("backup: save drive state", "err", err)
	}
	if s.OnChange != nil {
		s.OnChange(s.Status(ctx))
	}
}

// Clouds lists every service and its state.
func (s *Service) Clouds(ctx context.Context) []Cloud {
	s.cmu.Lock()
	m := s.cloudStates(ctx)
	sending := s.sending
	s.cmu.Unlock()
	out := make([]Cloud, 0, len(remote.Kinds))
	for _, k := range remote.Kinds {
		c := Cloud{Kind: k, Available: remote.Available(k), Connected: s.connected(k)}
		if c.Connected {
			c.CloudState = m[k]
			c.Uploading = sending == k
			if saved, ok := remote.Load(s.Vault, k); ok {
				c.Account = saved.Account
			}
		}
		out = append(out, c)
	}
	return out
}

// DriveFailing returns the error of a connection that needs the user: the
// sign-in is gone, or three uploads in a row failed.
func (s *Service) DriveFailing(ctx context.Context) (string, bool) {
	for _, c := range s.Clouds(ctx) {
		if c.Connected && (c.Reconnect || c.Failures >= 3) {
			return c.Error, true
		}
	}
	return "", false
}

// Connect saves a connection whose keys the user typed, after using it once.
func (s *Service) Connect(ctx context.Context, k remote.Kind, p remote.Params) error {
	if remote.SignsIn(k) || !remote.Available(k) {
		return remote.ErrNotSetUp
	}
	return s.save(ctx, k, remote.Saved{Params: p})
}

// save checks a connection by listing it, then keeps it.
func (s *Service) save(ctx context.Context, k remote.Kind, saved remote.Saved) error {
	open := s.Open
	if open == nil {
		open = func(k remote.Kind, sv remote.Saved) (remote.Target, error) {
			return remote.Open(k, sv, func(n remote.Saved) error { saved.RefreshToken = n.RefreshToken; return nil })
		}
	}
	t, err := open(k, saved)
	if err != nil {
		return err
	}
	if _, err := t.List(ctx); err != nil {
		return err
	}
	if saved.Account, err = t.Account(ctx); err != nil {
		return err
	}
	s.cmu.Lock()
	s.retire(k)
	err = remote.Store(s.Vault, k, saved)
	s.cmu.Unlock()
	if err != nil {
		return err
	}
	last := s.Status(ctx).LastPath
	s.updateCloud(ctx, k, func(c *CloudState) {
		// Send the newest backup now rather than at the next schedule.
		pending := c.Pending
		if fileExists(last) {
			pending = last
		}
		*c = CloudState{Account: saved.Account, Pending: pending}
	})
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return p != "" && err == nil
}

// SignIn starts a sign-in on the service's page and returns its address.
// The connection is saved when the person finishes there.
func (s *Service) SignIn(ctx context.Context, k remote.Kind, vietnamese bool) (string, error) {
	p, ok := remote.Provider(k)
	if !ok || !remote.Available(k) {
		return "", remote.ErrNotSetUp
	}
	s.cmu.Lock()
	for s.signing != nil {
		// A new attempt replaces one that was abandoned in the browser.
		done := s.signing
		s.signing = nil
		done.Cancel()
		s.cmu.Unlock()
		_, _ = done.Wait()
		s.cmu.Lock()
	}
	in, err := remote.Begin(p, vietnamese)
	if err != nil {
		s.cmu.Unlock()
		return "", err
	}
	s.signing, s.signKind = in, k
	s.cmu.Unlock()
	ctx = context.WithoutCancel(ctx)
	go func() {
		saved, err := in.Wait()
		s.cmu.Lock()
		current := s.signing == in
		if current {
			s.signing = nil
		}
		s.cmu.Unlock()
		if !current {
			return
		}
		if err == nil {
			err = s.save(ctx, k, saved)
		}
		if err == nil && s.OnSignedIn != nil {
			if now, ok := remote.Load(s.Vault, k); ok {
				s.OnSignedIn(k, now.Account)
			}
		}
		if err != nil {
			if s.Logger != nil {
				s.Logger.Warn("backup: sign-in", "drive", k, "err", err)
			}
			if s.OnSignInFail != nil {
				s.OnSignInFail(k, err)
			}
			return
		}
		s.Upload(ctx)
	}()
	return in.URL, nil
}

// Disconnect forgets a connection. The files stay in the storage.
func (s *Service) Disconnect(ctx context.Context, k remote.Kind) error {
	s.cmu.Lock()
	if s.signing != nil && s.signKind == k {
		s.signing.Cancel()
		s.signing = nil
	}
	s.retire(k)
	err := s.Vault.Delete(remote.VaultKey(k))
	s.cmu.Unlock()
	if err != nil && s.connected(k) {
		return err
	}
	s.updateCloud(ctx, k, func(c *CloudState) { *c = CloudState{} })
	// Without a folder or a drive there is nowhere to back up to.
	c, _ := s.Config(ctx)
	if c.Enabled && c.Folder == "" && !s.anyConnected() {
		c.Enabled = false
		if _, err := s.Set(ctx, c, nil); err != nil {
			return err
		}
	}
	return nil
}

// queue marks a new backup to be sent to every connection.
func (s *Service) queue(ctx context.Context, path string) {
	for _, k := range remote.Kinds {
		if s.connected(k) {
			s.updateCloud(ctx, k, func(c *CloudState) { c.Pending, c.RetryAt = path, time.Time{} })
		}
	}
}

func retryAfter(failures int) time.Duration {
	switch {
	case failures <= 1:
		return 15 * time.Minute
	case failures == 2:
		return time.Hour
	}
	return 6 * time.Hour
}

// Upload sends what is waiting and due, one file at a time. A second call
// while it runs does nothing.
func (s *Service) Upload(ctx context.Context) {
	s.cmu.Lock()
	if s.uploading {
		s.cmu.Unlock()
		return
	}
	s.uploading = true
	s.cmu.Unlock()
	defer func() {
		s.cmu.Lock()
		s.uploading, s.sending = false, ""
		s.cmu.Unlock()
	}()
	for _, k := range remote.Kinds {
		s.cmu.Lock()
		c := s.cloudStates(ctx)[k]
		s.cmu.Unlock()
		if c.Pending == "" || c.Reconnect || s.now().Before(c.RetryAt) || !s.connected(k) || ctx.Err() != nil {
			continue
		}
		wctx, cancel := context.WithCancel(ctx)
		s.cmu.Lock()
		s.sending = k
		gen := s.gen[k]
		if s.cancels == nil {
			s.cancels = map[remote.Kind]context.CancelFunc{}
		}
		s.cancels[k] = cancel
		s.cmu.Unlock()
		s.updateCloud(ctx, k, func(*CloudState) {})
		err := s.send(wctx, k, c.Pending)
		cancel()
		s.cmu.Lock()
		s.sending = ""
		replaced := s.gen[k] != gen
		delete(s.cancels, k)
		s.cmu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if replaced || !s.connected(k) {
			s.updateCloud(ctx, k, func(*CloudState) {})
			continue
		}
		now := s.now()
		s.updateCloud(ctx, k, func(n *CloudState) {
			n.LastAt = now
			switch {
			case err == nil:
				n.LastSuccessAt, n.Error, n.Failures, n.RetryAt = now, "", 0, time.Time{}
				if n.Pending == c.Pending {
					n.Pending = ""
				}
			case errors.Is(err, os.ErrNotExist) && !fileExists(c.Pending):
				// The file is gone (rotated or removed): the next backup is sent.
				if n.Pending == c.Pending {
					n.Pending = ""
				}
			default:
				n.Error, n.Reconnect = err.Error(), errors.Is(err, remote.ErrReconnect)
				n.Failures++
				n.RetryAt = now.Add(retryAfter(n.Failures))
			}
		})
		if err != nil && s.Logger != nil {
			s.Logger.Warn("backup: upload", "drive", k, "err", err)
		}
	}
}

// vaultInstall holds this installation's mark in the names of uploaded
// files. It is not part of a backup, so a computer restored from another
// one's backup gets its own.
const vaultInstall = "backup/install-id"

// InstallID returns this installation's mark, making it the first time.
func (s *Service) InstallID() (string, error) { return s.installID() }

// Objects opens a connection for large files, with its account, or
// remote.ErrReconnect when there is none.
func (s *Service) Objects(k remote.Kind) (remote.Objects, string, error) {
	saved, ok := remote.Load(s.Vault, k)
	if !ok {
		return nil, "", remote.ErrReconnect
	}
	gen := s.generation(k)
	o, err := remote.OpenObjects(k, saved, func(n remote.Saved) error {
		s.cmu.Lock()
		defer s.cmu.Unlock()
		if s.gen[k] != gen {
			return nil // disconnected or replaced: keep nothing
		}
		return remote.Store(s.Vault, k, n)
	})
	return o, saved.Account, err
}

func (s *Service) installID() (string, error) {
	s.imu.Lock()
	defer s.imu.Unlock()
	if b, err := s.Vault.Get(vaultInstall); err == nil && len(b) == 8 {
		return string(b), nil
	}
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	return id, s.Vault.Put(vaultInstall, []byte(id))
}

// remoteName adds the installation's mark to a backup's file name. Two
// computers with the same name must not remove each other's files.
func (s *Service) remoteName(local string) (name, prefix string, err error) {
	id, err := s.installID()
	if err != nil {
		return "", "", err
	}
	machine := FilePrefix(s.Source.Machine)
	prefix = machine + id + "-"
	return prefix + strings.TrimPrefix(filepath.Base(local), machine), prefix, nil
}

// ours matches the scheduled backups uploaded by this installation.
func ours(prefix string) *regexp.Regexp {
	return regexp.MustCompile("^" + regexp.QuoteMeta(prefix) + `\d{8}-\d{6}` + regexp.QuoteMeta(Ext) + "$")
}

// send uploads one backup and removes this installation's older ones beyond
// Keep.
func (s *Service) send(ctx context.Context, k remote.Kind, path string) error {
	ctx, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	t, err := s.openTarget(k)
	if err != nil {
		return err
	}
	name, prefix, err := s.remoteName(path)
	if err != nil {
		return err
	}
	if err := t.Upload(ctx, name, f, st.Size()); err != nil {
		return err
	}
	// Nothing older is removed until the new copy is seen there, whole.
	files, err := t.List(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(files, func(x remote.File) bool { return x.Name == name && x.Size == st.Size() }) {
		return errors.New("the uploaded file is missing or incomplete")
	}
	c, _ := s.Config(ctx)
	mine := ours(prefix)
	var old []remote.File
	for _, x := range files {
		if x.Name != name && mine.MatchString(x.Name) {
			old = append(old, x)
		}
	}
	sort.Slice(old, func(i, j int) bool { return old[i].Name > old[j].Name })
	// The new file counts as one of those kept, whatever the clocks say.
	for i := max(c.Keep, 1) - 1; i < len(old); i++ {
		if err := t.Delete(ctx, old[i]); err != nil && s.Logger != nil {
			s.Logger.Warn("backup: remove old copy", "drive", k, "file", old[i].Name, "err", err)
		}
	}
	return nil
}

func isBackupName(n string) bool {
	return strings.HasSuffix(n, Ext) && n == filepath.Base(n) && !strings.ContainsAny(n, `/\:`) && !strings.HasPrefix(n, ".")
}

// RemoteFiles lists the backups of a connection, newest first, of every
// computer: a new computer restores the old one's.
func (s *Service) RemoteFiles(ctx context.Context, k remote.Kind) ([]remote.File, error) {
	t, err := s.openTarget(k)
	if err != nil {
		return nil, err
	}
	all, err := t.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []remote.File{}
	for _, f := range all {
		if isBackupName(f.Name) {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}

// Fetch downloads one backup to this computer and returns its path, for the
// ordinary restore.
func (s *Service) Fetch(ctx context.Context, k remote.Kind, id string) (string, error) {
	files, err := s.RemoteFiles(ctx, k)
	if err != nil {
		return "", err
	}
	var found *remote.File
	for i := range files {
		if files[i].ID == id {
			found = &files[i]
		}
	}
	if found == nil {
		return "", os.ErrNotExist
	}
	dir := filepath.Join(s.DataDir, "backups", "downloads")
	// Only the latest download is kept.
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	t, err := s.openTarget(k)
	if err != nil {
		return "", err
	}
	final := filepath.Join(dir, found.Name)
	out, err := os.OpenFile(final+".partial", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	err = t.Download(ctx, *found, out)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(final + ".partial")
		return "", err
	}
	return final, os.Rename(final+".partial", final)
}
