// Package picdir decides where the pictures VNVR keeps by itself are: in the
// data directory, or in a folder the user chose, which may be on a NAS.
//
// The packages that keep pictures name their folder in the data directory
// (".../events"); a chosen folder has one of the same name. New pictures go to
// the chosen folder, and to the data directory while that one does not
// answer. Nothing is moved: a picture is looked for in every folder that was
// ever in use, so changing the folder needs no copying and no restart.
package picdir

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
)

const (
	settingKey = "pictures.folders"
	markerName = ".vnvr-pictures"
	// Prefix starts the name of VNVR's own folder inside the chosen one. The
	// rest is this installation's id: two computers may choose the same
	// folder of a NAS, and their pictures have the same names.
	Prefix = "VNVR-pictures-"

	ioWait    = 5 * time.Second
	pruneWait = time.Minute
	lookEvery = 20 * time.Second
)

// Settings keeps the choice.
type Settings interface {
	GetSetting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Options configure New.
type Options struct {
	Store Settings
	// Default is the data directory.
	Default string
	// Login opens a network folder on Windows (nil: none).
	Login  func(dir string) *recorder.Login
	Logger *slog.Logger
}

// saved is the setting.
type saved struct {
	ID      string  `json:"id"`            // of this installation
	Dir     string  `json:"dir,omitempty"` // chosen; empty: the data directory
	Folders []place `json:"folders,omitempty"`
}

// place is a folder that was chosen once. Mark says it is really that one,
// not the empty mount point of a drive that is gone.
type place struct {
	Dir  string `json:"dir"`
	Mark string `json:"mark"`
}

type state struct {
	online, looking, network bool
	free, total              uint64
}

// Folders are the folders in use. A nil *Folders has only the data directory.
type Folders struct {
	o Options

	setMu sync.Mutex // one change at a time
	mu    sync.Mutex
	s     saved
	st    map[string]*state // by place.Dir
}

// New reads the choice. Folders answer after the first Look.
func New(ctx context.Context, o Options) *Folders {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	f := &Folders{o: o, st: map[string]*state{}}
	if v, err := o.Store.GetSetting(ctx, settingKey); err == nil {
		_ = json.Unmarshal([]byte(v), &f.s)
	}
	return f
}

// Run looks at the chosen folders until ctx ends.
func (f *Folders) Run(ctx context.Context) {
	t := time.NewTicker(lookEvery)
	defer t.Stop()
	for {
		f.Look()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (f *Folders) root(p place) string { return filepath.Join(p.Dir, Prefix+f.s.ID) }

func (f *Folders) stateLocked(dir string) *state {
	st := f.st[dir]
	if st == nil {
		st = &state{}
		f.st[dir] = st
	}
	return st
}

// Look finds out which folders answer, waiting a few seconds at most. A
// folder whose last look still hangs is not looked at again.
func (f *Folders) Look() {
	f.mu.Lock()
	places := slices.Clone(f.s.Folders)
	f.mu.Unlock()
	var wg sync.WaitGroup
	for _, p := range places {
		f.mu.Lock()
		st := f.stateLocked(p.Dir)
		if st.looking {
			st.online = false
			f.mu.Unlock()
			continue
		}
		st.looking = true
		root := f.root(p)
		f.mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := recorder.Limited(ioWait, func() error {
				var got state
				if _, err := os.Stat(root); err != nil && f.o.Login != nil {
					if err := recorder.Connect(p.Dir, f.o.Login(p.Dir)); err != nil {
						f.o.Logger.Warn("pictures: network folder not connected", "err", err)
					}
				}
				if got.online = recorder.Marked(root, markerName, p.Mark); got.online {
					got.network = recorder.Network(root)
					got.free, got.total, _ = recorder.DiskFree(root)
				}
				f.mu.Lock()
				defer f.mu.Unlock()
				if st.online != got.online {
					f.o.Logger.Info("pictures: folder", "online", got.online)
				}
				*st = got
				return nil
			})
			if err != nil {
				f.lost(p.Dir)
			}
		}()
	}
	wg.Wait()
}

func (f *Folders) lost(dir string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stateLocked(dir).online = false
}

type target struct{ dir, root, mark string }

// targets are the chosen folders that answer, the one in use first.
func (f *Folders) targets() []target {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []target
	for _, p := range f.s.Folders {
		if !f.stateLocked(p.Dir).online {
			continue
		}
		t := target{p.Dir, f.root(p), p.Mark}
		if p.Dir == f.s.Dir {
			out = slices.Insert(out, 0, t)
		} else {
			out = append(out, t)
		}
	}
	return out
}

// do runs fn on a folder of dir's name in t, within d. A folder that hangs, or
// is no longer the marked one, is not used until it answers again.
func (f *Folders) do(t target, dir string, d time.Duration, fn func(at string) error) error {
	err := recorder.Limited(d, func() error {
		if !recorder.Marked(t.root, markerName, t.mark) {
			return recorder.ErrOffline
		}
		return fn(filepath.Join(t.root, filepath.Base(dir)))
	})
	if errors.Is(err, recorder.ErrOffline) {
		f.lost(t.dir)
	}
	return err
}

// Write keeps a picture as rel in the folder in use for dir. An older picture
// of that name in another folder is deleted: SQLite gives the number of a
// removed event to a new one, and Read would show the wrong picture.
func (f *Folders) Write(dir, rel string, b []byte) error {
	if f != nil {
		f.mu.Lock()
		chosen := f.s.Dir
		f.mu.Unlock()
		if ts := f.targets(); chosen != "" && len(ts) > 0 && ts[0].dir == chosen {
			err := f.do(ts[0], dir, ioWait, func(at string) error { return write(filepath.Join(at, rel), b) })
			if err == nil {
				_ = os.Remove(filepath.Join(dir, rel))
				f.drop(ts[1:], dir, rel)
				return nil
			}
			f.o.Logger.Warn("pictures: kept in the data directory instead", "err", err)
		}
	}
	if err := write(filepath.Join(dir, rel), b); err != nil {
		return err
	}
	f.drop(f.targets(), dir, rel)
	return nil
}

func (f *Folders) drop(ts []target, dir, rel string) {
	for _, t := range ts {
		_ = f.do(t, dir, ioWait, func(at string) error { return os.Remove(filepath.Join(at, rel)) })
	}
}

func write(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Read finds the picture rel of dir.
func (f *Folders) Read(dir, rel string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err == nil {
		return b, nil
	}
	for _, t := range f.targets() {
		got := make(chan []byte, 1)
		if f.do(t, dir, ioWait, func(at string) error {
			b, err := os.ReadFile(filepath.Join(at, rel))
			if err == nil {
				got <- b
			}
			return err
		}) == nil {
			return <-got, nil
		}
	}
	return nil, err
}

// Remove deletes the picture, or the day's folder, rel of dir.
func (f *Folders) Remove(dir, rel string) {
	if rel == "" || !filepath.IsLocal(rel) || filepath.Clean(rel) == "." {
		return
	}
	_ = os.RemoveAll(filepath.Join(dir, rel))
	for _, t := range f.targets() {
		_ = f.do(t, dir, ioWait, func(at string) error { return os.RemoveAll(filepath.Join(at, rel)) })
	}
}

// Days are the names of the folders in dir, wherever they are.
func (f *Folders) Days(dir string) []string {
	var out []string
	add := func(ents []fs.DirEntry) {
		for _, e := range ents {
			if e.IsDir() && !slices.Contains(out, e.Name()) {
				out = append(out, e.Name())
			}
		}
	}
	ents, _ := os.ReadDir(dir)
	add(ents)
	for _, t := range f.targets() {
		got := make(chan []fs.DirEntry, 1)
		if f.do(t, dir, ioWait, func(at string) error {
			ents, err := os.ReadDir(at)
			if err == nil {
				got <- ents
			}
			return err
		}) == nil {
			add(<-got)
		}
	}
	return out
}

// RemoveOlder deletes the files of dir last written before the given time.
func (f *Folders) RemoveOlder(dir string, before time.Time) {
	prune := func(at string) error {
		ents, err := os.ReadDir(at)
		for _, e := range ents {
			if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && fi.ModTime().Before(before) {
				_ = os.Remove(filepath.Join(at, e.Name()))
			}
		}
		return err
	}
	_ = prune(dir)
	for _, t := range f.targets() {
		_ = f.do(t, dir, pruneWait, prune)
	}
}

// All are the folders of dir that answer now, to be walked in the background:
// calls on them have no time limit.
func (f *Folders) All(dir string) []string {
	if dir == "" {
		return nil
	}
	out := []string{dir}
	for _, t := range f.targets() {
		out = append(out, filepath.Join(t.root, filepath.Base(dir)))
	}
	return out
}

// Status is the choice and the disk pictures go to.
type Status struct {
	// Dir is the chosen folder, empty for the data directory (Default).
	Dir, Default string
	// InUse is where pictures go now: the data directory while Offline.
	InUse string
	// Offline: the chosen folder does not answer. Away are earlier folders
	// that do not: their pictures are not shown.
	Offline bool
	Away    []string
	Network bool
	Free    uint64
	Total   uint64
}

// Status tells where pictures go.
func (f *Folders) Status() Status {
	f.mu.Lock()
	s := Status{Dir: f.s.Dir, Default: f.o.Default, InUse: f.o.Default}
	for _, p := range f.s.Folders {
		st := f.stateLocked(p.Dir)
		switch {
		case p.Dir != f.s.Dir:
			if !st.online {
				s.Away = append(s.Away, p.Dir)
			}
		case st.online:
			s.InUse, s.Network, s.Free, s.Total = f.root(p), st.network, st.free, st.total
		default:
			s.Offline = true
		}
	}
	f.mu.Unlock()
	if s.InUse == f.o.Default {
		s.Free, s.Total, _ = recorder.DiskFree(f.o.Default)
	}
	return s
}

// Set chooses the folder for new pictures; empty: the data directory.
func (f *Folders) Set(ctx context.Context, dir string, login *recorder.Login) error {
	f.setMu.Lock()
	defer f.setMu.Unlock()
	f.mu.Lock()
	next := f.s
	next.Folders = slices.Clone(f.s.Folders)
	f.mu.Unlock()
	if next.ID == "" {
		var r [4]byte
		if _, err := rand.Read(r[:]); err != nil {
			return err
		}
		next.ID = hex.EncodeToString(r[:])
	}
	if dir != "" {
		if !filepath.IsAbs(dir) {
			return recorder.ErrBadDir
		}
		dir = filepath.Clean(dir)
		// The folder VNVR made, chosen again by hand, is the same choice.
		if strings.HasPrefix(filepath.Base(dir), Prefix) {
			dir = filepath.Dir(dir)
		}
		mark := make(chan string, 1)
		root := filepath.Join(dir, Prefix+next.ID)
		if err := recorder.Limited(3*ioWait, func() error {
			if err := recorder.Connect(dir, login); err != nil {
				return err
			}
			id, err := recorder.UseFolder(root, markerName, login)
			mark <- id
			return err
		}); err != nil {
			return err
		}
		p := place{Dir: dir, Mark: <-mark}
		next.Folders = append(slices.DeleteFunc(next.Folders, func(x place) bool { return x.Dir == dir }), p)
	}
	next.Dir = dir
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := f.o.Store.SetSetting(ctx, settingKey, string(b)); err != nil {
		return err
	}
	f.mu.Lock()
	f.s = next
	f.mu.Unlock()
	f.Look()
	return nil
}
