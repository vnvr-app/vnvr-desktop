package recorder

// The recording folder may be on a NAS or another network drive, which can go
// away at any time: file calls then hang instead of failing, and the folder
// may be missing or, worse, an empty folder of this computer's own disk (a
// mount point). So every call is given a time limit, and a folder the user
// chose carries a small file whose id says it is really that folder.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

const (
	foldersKey = "rec.folders" // {folder: id}
	markerName = ".vnvr-recordings"

	// probeWait is how long a look at the folder may take; ioWait one write,
	// long enough for a sleeping disk to spin up.
	probeWait = 5 * time.Second
	ioWait    = 15 * time.Second
	// testSize is what CheckFolder writes to measure the folder's speed.
	testSize = 16 << 20
)

// ErrOffline: the recording folder cannot be reached (a NAS that is off, a
// drive not connected).
var ErrOffline = errors.New("The recording folder is not connected")

// ErrLogin: the network folder refused the user name or password.
var ErrLogin = errors.New("the network folder refused the login")

// ErrMapped: a drive letter only the user's own session has.
var ErrMapped = errors.New("a mapped drive is not visible to the VNVR service")

// Login opens a network folder on Windows, where the VNVR service does not
// have the user's own connections.
type Login struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// limited runs fn for at most d. A call that hangs is left behind and ends
// when the system gives up on it; fn must not touch what the caller uses next.
func limited(d time.Duration, fn func() error) error {
	done := make(chan error, 1)
	go func() { done <- fn() }()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case err := <-done:
		return err
	case <-t.C:
		return ErrOffline
	}
}

// Limited is limited for other packages with files on a network drive.
func Limited(d time.Duration, fn func() error) error { return limited(d, fn) }

// Connect opens the share dir is on with login, where that is needed.
func Connect(dir string, login *Login) error {
	if login == nil || !isShare(dir) {
		return nil
	}
	return connectShare(dir, *login)
}

// Network reports whether dir is on another machine.
func Network(dir string) bool { return isNetwork(existing(dir)) }

// look is what one look at a folder found.
type look struct {
	free, total uint64
	network     bool
	err         error // ErrOffline, or nil
}

type looking struct {
	done chan struct{}
	look look
}

// lookAt examines a folder, one look at a time per folder: while one hangs,
// later callers wait for the same and get ErrOffline.
func (m *Manager) lookAt(ctx context.Context, dir string) look {
	id := m.folderIDs(ctx)[dir]
	login := m.login()
	m.mu.Lock()
	l := m.looks[dir]
	if l == nil {
		l = &looking{done: make(chan struct{})}
		m.looks[dir] = l
		go func() {
			res := m.examine(dir, id, login)
			m.mu.Lock()
			l.look = res
			delete(m.looks, dir)
			m.mu.Unlock()
			close(l.done)
		}()
	}
	m.mu.Unlock()
	t := time.NewTimer(probeWait)
	defer t.Stop()
	select {
	case <-l.done:
		return l.look
	case <-ctx.Done():
	case <-t.C:
	}
	return look{err: ErrOffline}
}

func (m *Manager) examine(dir, id string, login *Login) look {
	if id != "" {
		if login != nil && isShare(dir) {
			if _, err := os.Stat(dir); err != nil {
				if err := connectShare(dir, *login); err != nil {
					m.log.Warn("recorder: network folder not connected", "err", err)
				}
			}
		}
		if !marked(dir, id) {
			return look{err: ErrOffline}
		}
	}
	l := look{network: isNetwork(existing(dir))}
	l.free, l.total, _ = m.o.DiskFree(dir)
	return l
}

// marked reports whether dir carries id.
func marked(dir, id string) bool { return Marked(dir, markerName, id) }

// Marked reports whether the file name in dir holds id.
func Marked(dir, name, id string) bool {
	b, err := os.ReadFile(filepath.Join(dir, name))
	return err == nil && strings.TrimSpace(string(b)) == id
}

// mark gives dir an id, or returns the one it has.
func mark(dir, name string) (string, error) {
	p := filepath.Join(dir, name)
	if b, err := os.ReadFile(p); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, nil
		}
	}
	var r [16]byte
	if _, err := rand.Read(r[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(r[:])
	return id, os.WriteFile(p, []byte(id+"\n"), 0o640)
}

func (m *Manager) folderIDs(ctx context.Context) map[string]string {
	ids := map[string]string{}
	if v, err := m.o.Store.GetSetting(ctx, foldersKey); err == nil {
		_ = json.Unmarshal([]byte(v), &ids)
	}
	return ids
}

func (m *Manager) login() *Login {
	if m.o.Login == nil {
		return nil
	}
	return m.o.Login()
}

// rootOf is the recording folder a file is in: files are
// <root>/<device>/<channel>/<day>/<file>.
func rootOf(path string) string {
	return filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(path))))
}

// reachable reports whether files under root can be judged: a file missing
// from a folder that is not connected is not a deleted file.
func (m *Manager) reachable(ctx context.Context, root string, ids map[string]string) bool {
	if m.lookAt(ctx, root).err != nil {
		return false
	}
	if ids[root] != "" {
		return true
	}
	// A folder from before ids: at least it must be there.
	return limited(probeWait, func() error { _, err := os.Stat(root); return err }) == nil
}

// Reachable reports whether a recording's file can be opened now.
func (m *Manager) Reachable(ctx context.Context, path string) bool {
	return m.reachable(ctx, rootOf(path), m.folderIDs(ctx))
}

// dirInUse is the chosen folder, or the default one while the chosen one is
// not connected: a camera keeps being recorded when the NAS is gone. What was
// recorded there stays there; recording goes back to the chosen folder once
// it answers again.
func (m *Manager) dirInUse(ctx context.Context) (string, error) {
	c, err := m.GetConfig(ctx)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.offline {
		return m.o.DefaultDir, nil
	}
	return c.Dir, nil
}

// adopt gives an id to a network folder chosen before folders had one.
func (m *Manager) adopt(ctx context.Context) {
	c, err := m.GetConfig(ctx)
	if err != nil || m.folderIDs(ctx)[c.Dir] != "" {
		return
	}
	if l := m.lookAt(ctx, c.Dir); l.err != nil || !l.network {
		return
	}
	var id string
	err = limited(probeWait, func() (err error) { id, err = mark(c.Dir, markerName); return err })
	if err == nil {
		err = m.saveID(ctx, c.Dir, id)
	}
	if err != nil {
		m.log.Warn("recorder: the network folder has no id", "err", err)
	}
}

func (m *Manager) saveID(ctx context.Context, dir, id string) error {
	ids := m.folderIDs(ctx)
	ids[dir] = id
	b, _ := json.Marshal(ids)
	return m.o.Store.SetSetting(ctx, foldersKey, string(b))
}

func cleanDir(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%w: it must be a full path", ErrBadDir)
	}
	return filepath.Clean(dir), nil
}

// open connects dir's share when a login is given. A drive letter of the
// user's session does not exist for the service.
func open(dir string, login *Login) error {
	if login != nil && isShare(dir) {
		if err := connectShare(dir, *login); err != nil {
			return err
		}
	}
	if runtime.GOOS == "windows" && !isShare(dir) {
		if _, err := os.Stat(filepath.VolumeName(dir) + `\`); err != nil {
			return ErrMapped
		}
	}
	return nil
}

// use prepares dir for recordings: created, writable, marked. It returns the
// folder's id.
func use(dir string, login *Login) (string, error) { return UseFolder(dir, markerName, login) }

// UseFolder is use for a folder of something else, marked by the file name.
func UseFolder(dir, name string, login *Login) (string, error) {
	if err := open(dir, login); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadDir, err)
	}
	probe, err := os.CreateTemp(dir, ".vnvr-probe-*")
	if err != nil {
		return "", fmt.Errorf("%w: it is not writable", ErrBadDir)
	}
	probe.Close()
	os.Remove(probe.Name())
	id, err := mark(dir, name)
	if err != nil {
		return "", fmt.Errorf("%w: it is not writable", ErrBadDir)
	}
	return id, nil
}

// FolderCheck is what CheckFolder found.
type FolderCheck struct {
	Dir string `json:"dir"`
	// Network: the folder is on another machine.
	Network bool   `json:"network"`
	Free    uint64 `json:"free"`
	Total   uint64 `json:"total"`
	// Speed is how fast a test file was written, bytes per second.
	Speed int64 `json:"speed"`
}

// CheckFolder tries a folder before the user decides: it writes a test file
// and deletes it, and changes nothing else.
func (m *Manager) CheckFolder(_ context.Context, dir string, login *Login) (FolderCheck, error) {
	if login == nil {
		login = m.login()
	}
	return checkFolder(dir, login, m.o.DiskFree)
}

// TryFolder is CheckFolder for a folder of something else.
func TryFolder(dir string, login *Login) (FolderCheck, error) {
	return checkFolder(dir, login, existingDiskFree)
}

func checkFolder(dir string, login *Login, diskFree func(string) (uint64, uint64, error)) (FolderCheck, error) {
	dir, err := cleanDir(dir)
	if err != nil {
		return FolderCheck{}, err
	}
	var out FolderCheck
	err = limited(ioWait, func() error {
		if err := open(dir, login); err != nil {
			return err
		}
		at := existing(dir)
		if isShare(dir) {
			if _, err := os.Stat(at); err != nil {
				return ErrOffline
			}
		}
		c := FolderCheck{Dir: dir, Network: isNetwork(at)}
		var err error
		if c.Free, c.Total, err = diskFree(dir); err != nil {
			return fmt.Errorf("%w: %v", ErrBadDir, err)
		}
		f, err := os.CreateTemp(at, ".vnvr-probe-*")
		if err != nil {
			return fmt.Errorf("%w: it is not writable", ErrBadDir)
		}
		defer os.Remove(f.Name())
		defer f.Close()
		buf := make([]byte, 1<<20)
		_, _ = rand.Read(buf) // so a compressing disk does not look fast
		t0 := time.Now()
		n := 0
		// A slow folder is known after a few seconds.
		for n < testSize && time.Since(t0) < 5*time.Second {
			k, err := f.Write(buf)
			if err != nil {
				return fmt.Errorf("%w: it is not writable", ErrBadDir)
			}
			n += k
		}
		if err := f.Sync(); err != nil {
			return fmt.Errorf("%w: it is not writable", ErrBadDir)
		}
		c.Speed = int64(float64(n) / max(time.Since(t0).Seconds(), 0.001))
		out = c
		return nil
	})
	if err != nil {
		return FolderCheck{}, err
	}
	return out, nil
}

// under selects recordings in the recording folder dir.
func under(dir string) store.RecordingQuery {
	return store.RecordingQuery{OldestFirst: true, Limit: 20, Under: dir + string(filepath.Separator)}
}
