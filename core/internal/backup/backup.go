// Package backup writes scheduled, encrypted backups of the VNVR data to a
// folder the user picks: usually the folder that Google Drive, OneDrive,
// Dropbox or iCloud Drive syncs, so their own app uploads it. VNVR keeps
// nothing in a cloud of its own.
//
// A backup is one .vnvrbak file: a gzipped tar, encrypted with age to the
// user's passphrase (scrypt), holding manifest.json first, a consistent
// copy of the database (VACUUM INTO), the secrets the database needs
// (device logins, notification tokens) and, if chosen, the event pictures.
// It is written as name.partial, synced and renamed, so a sync client only
// ever uploads a whole file; it is read back once to check it; old backups
// of this computer beyond Keep are removed.
package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"filippo.io/age"

	"github.com/vnvr-app/vnvr-desktop/core/internal/picdir"
)

// maxWorkFactor is age's default scrypt cost (log2 N), about 256 MB.
const maxWorkFactor = 18

// Ext is the backup file extension.
const Ext = ".vnvrbak"

// FormatVersion is the manifest format.
const FormatVersion = 1

// The installer's site book (internal/installer): its file, relative to the
// data folder, and the vault key that opens it. Neither is of use without the
// other, so a restore takes both or neither.
const (
	SiteFile     = "site/installer.vnvr"
	SiteVaultKey = "site/key"
	siteEntry    = "site/installer.vnvr" // the name in the archive
)

// Errors the UI explains.
var (
	ErrPassphrase = errors.New("wrong passphrase")
	ErrNotBackup  = errors.New("not a VNVR backup")
	ErrNewer      = errors.New("backup from a newer VNVR")
	ErrFolder     = errors.New("backup folder not writable")
)

// Manifest describes a backup; it is the first entry of the archive.
type Manifest struct {
	Format   int       `json:"format"`
	App      string    `json:"app"`
	Version  string    `json:"version"`
	Schema   int       `json:"schema"`
	Created  time.Time `json:"created"`
	Machine  string    `json:"machine"`
	Pictures bool      `json:"pictures"`
	Devices  int       `json:"devices"`
	Secrets  int       `json:"secrets"`
	DBSize   int64     `json:"dbSize"`
	Files    int       `json:"files"`
}

// Source is what a backup is made from.
type Source struct {
	DB       *sql.DB
	Schema   int
	Version  string
	Machine  string
	TempDir  string // on the same disk as the database
	EventDir string // pictures, when Pictures
	// Folders says where else the pictures are kept (nil: nowhere).
	Folders *picdir.Folders
	// SiteDir holds the installer's site book; empty or no book adds nothing.
	SiteDir string
	// Secrets returns the vault entries the database needs, by key.
	Secrets func(ctx context.Context) (map[string][]byte, error)
}

// Result of one backup.
type Result struct {
	Path     string   `json:"path"`
	Size     int64    `json:"size"`
	Manifest Manifest `json:"manifest"`
	Removed  []string `json:"removed,omitempty"`
}

// Options of one backup.
type Options struct {
	Folder     string
	Passphrase string
	Keep       int
	Pictures   bool
	// Prefix names the files; default "vnvr-backup-<machine>-".
	Prefix string
	// WorkFactor is scrypt's log2 N; 0 keeps age's default (tests lower it).
	WorkFactor int
}

// FilePrefix is the file name prefix of this computer's backups.
func FilePrefix(machine string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(machine) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	m := strings.Trim(b.String(), "-")
	if m == "" {
		m = "computer"
	}
	if len(m) > 40 {
		m = m[:40]
	}
	return "vnvr-backup-" + m + "-"
}

// Run writes one backup into o.Folder.
func Run(ctx context.Context, src Source, o Options, now time.Time) (Result, error) {
	if o.Passphrase == "" {
		return Result{}, errors.New("no passphrase")
	}
	if fi, err := os.Stat(o.Folder); err != nil || !fi.IsDir() {
		return Result{}, fmt.Errorf("%w: %s", ErrFolder, o.Folder)
	}
	if o.Prefix == "" {
		o.Prefix = FilePrefix(src.Machine)
	}
	if err := os.MkdirAll(src.TempDir, 0o700); err != nil {
		return Result{}, err
	}
	snap := filepath.Join(src.TempDir, fmt.Sprintf("snapshot-%d.db", now.UnixNano()))
	defer os.Remove(snap)
	if _, err := src.DB.ExecContext(ctx, `VACUUM INTO ?`, snap); err != nil {
		return Result{}, fmt.Errorf("snapshot: %w", err)
	}
	fi, err := os.Stat(snap)
	if err != nil {
		return Result{}, err
	}
	m := Manifest{Format: FormatVersion, App: "VNVR", Version: src.Version, Schema: src.Schema, Created: now.UTC(),
		Machine: src.Machine, Pictures: o.Pictures, DBSize: fi.Size()}
	_ = src.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM devices`).Scan(&m.Devices)
	// Read before the secrets: the key is made before the book's first write.
	var site []byte
	if src.SiteDir != "" {
		// The book is only ever replaced by a rename, so a read is whole.
		if site, err = os.ReadFile(filepath.Join(src.SiteDir, filepath.Base(SiteFile))); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Result{}, fmt.Errorf("site book: %w", err)
		}
	}
	var secrets map[string][]byte
	if src.Secrets != nil {
		if secrets, err = src.Secrets(ctx); err != nil {
			return Result{}, fmt.Errorf("secrets: %w", err)
		}
	}
	m.Secrets = len(secrets)
	type pic struct{ rel, path string }
	var pics []pic
	if o.Pictures {
		seen := map[string]bool{}
		for _, dir := range src.Folders.All(src.EventDir) {
			_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || !d.Type().IsRegular() {
					return nil
				}
				if rel, err := filepath.Rel(dir, p); err == nil && !seen[rel] {
					seen[rel] = true
					pics = append(pics, pic{rel, p})
				}
				return nil
			})
		}
	}
	m.Files = len(pics)

	final := filepath.Join(o.Folder, o.Prefix+now.Format("20060102-150405")+Ext)
	part := final + ".partial"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrFolder, err)
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
			os.Remove(part)
		}
	}()
	rcp, err := age.NewScryptRecipient(o.Passphrase)
	if err != nil {
		return Result{}, err
	}
	if o.WorkFactor > 0 {
		rcp.SetWorkFactor(o.WorkFactor)
	}
	enc, err := age.Encrypt(f, rcp)
	if err != nil {
		return Result{}, err
	}
	gz := gzip.NewWriter(enc)
	tw := tar.NewWriter(gz)
	add := func(name string, b []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(b)), ModTime: now}); err != nil {
			return err
		}
		_, err := tw.Write(b)
		return err
	}
	addFile := func(name, path string) error {
		r, err := os.Open(path)
		if err != nil {
			return err
		}
		defer r.Close()
		st, err := r.Stat()
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: st.Size(), ModTime: st.ModTime()}); err != nil {
			return err
		}
		_, err = io.Copy(tw, r)
		return err
	}
	mj, _ := json.MarshalIndent(m, "", "  ")
	if err := add("manifest.json", mj); err != nil {
		return Result{}, err
	}
	if err := addFile("core.db", snap); err != nil {
		return Result{}, err
	}
	enc64 := map[string]string{}
	for k, v := range secrets {
		enc64[k] = base64.StdEncoding.EncodeToString(v)
	}
	sj, _ := json.Marshal(enc64)
	if err := add("secrets.json", sj); err != nil {
		return Result{}, err
	}
	if site != nil {
		if err := add(siteEntry, site); err != nil {
			return Result{}, err
		}
	}
	for _, p := range pics {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if err := addFile("pictures/"+filepath.ToSlash(p.rel), p.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Result{}, err
		}
	}
	if err := tw.Close(); err != nil {
		return Result{}, err
	}
	if err := gz.Close(); err != nil {
		return Result{}, err
	}
	if err := enc.Close(); err != nil {
		return Result{}, err
	}
	if err := f.Sync(); err != nil {
		return Result{}, err
	}
	if err := f.Close(); err != nil {
		return Result{}, err
	}
	if err := os.Rename(part, final); err != nil {
		return Result{}, err
	}
	ok = true
	// Read it back whole: the passphrase opens it and every chunk checks.
	if _, err := Verify(final, o.Passphrase); err != nil {
		os.Remove(final)
		return Result{}, fmt.Errorf("check after writing: %w", err)
	}
	st, _ := os.Stat(final)
	res := Result{Path: final, Size: st.Size(), Manifest: m}
	res.Removed = rotate(o.Folder, o.Prefix, o.Keep, now)
	return res, nil
}

// rotate keeps the newest keep backups of this prefix and removes partial
// files of ours older than a day.
func rotate(dir, prefix string, keep int, now time.Time) []string {
	if keep < 1 {
		keep = 1
	}
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var mine []string
	var removed []string
	for _, e := range es {
		n := e.Name()
		if !strings.HasPrefix(n, prefix) || e.IsDir() {
			continue
		}
		switch {
		case strings.HasSuffix(n, Ext):
			mine = append(mine, n)
		case strings.HasSuffix(n, Ext+".partial"):
			if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > 24*time.Hour {
				if os.Remove(filepath.Join(dir, n)) == nil {
					removed = append(removed, n)
				}
			}
		}
	}
	sort.Strings(mine) // the date in the name sorts in time order
	for len(mine) > keep {
		if os.Remove(filepath.Join(dir, mine[0])) == nil {
			removed = append(removed, mine[0])
		}
		mine = mine[1:]
	}
	return removed
}

// List returns this prefix's backups in dir, newest first.
func List(dir, prefix string) []BackupFile {
	es, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []BackupFile
	for _, e := range es {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, Ext) || (prefix != "" && !strings.HasPrefix(n, prefix)) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, BackupFile{Name: n, Path: filepath.Join(dir, n), Size: fi.Size(), Modified: fi.ModTime().UTC()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name > out[j].Name })
	return out
}

// BackupFile is one backup on disk.
type BackupFile struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// open decrypts a backup and returns its tar reader.
func open(path, passphrase string) (*tar.Reader, io.Closer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	id, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	// A crafted file must not make opening it take gigabytes of memory:
	// accept nothing costlier than what Run writes (age's default).
	id.SetMaxWorkFactor(maxWorkFactor)
	dec, err := age.Decrypt(f, id)
	if err != nil {
		f.Close()
		var nm *age.NoIdentityMatchError
		if errors.As(err, &nm) {
			return nil, nil, ErrPassphrase
		}
		return nil, nil, fmt.Errorf("%w: %v", ErrNotBackup, err)
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		f.Close()
		return nil, nil, ErrNotBackup
	}
	return tar.NewReader(gz), f, nil
}

func readManifest(tr *tar.Reader) (Manifest, error) {
	h, err := tr.Next()
	if err != nil || h.Name != "manifest.json" || h.Size > 1<<20 {
		return Manifest{}, ErrNotBackup
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(tr, 1<<20)).Decode(&m); err != nil || m.App != "VNVR" || m.Format < 1 {
		return Manifest{}, ErrNotBackup
	}
	if m.Format > FormatVersion {
		return m, ErrNewer
	}
	return m, nil
}

// Inspect reads only the manifest (fast: the passphrase is checked first).
func Inspect(path, passphrase string) (Manifest, error) {
	tr, c, err := open(path, passphrase)
	if err != nil {
		return Manifest{}, err
	}
	defer c.Close()
	return readManifest(tr)
}

// Verify reads the whole backup, which checks every encrypted chunk.
func Verify(path, passphrase string) (Manifest, error) {
	tr, c, err := open(path, passphrase)
	if err != nil {
		return Manifest{}, err
	}
	defer c.Close()
	m, err := readManifest(tr)
	if err != nil {
		return m, err
	}
	sawDB := false
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, fmt.Errorf("%w: %v", ErrNotBackup, err)
		}
		if h.Name == "core.db" {
			sawDB = true
		}
		if _, err := io.Copy(io.Discard, tr); err != nil {
			return m, fmt.Errorf("%w: %v", ErrNotBackup, err)
		}
	}
	if !sawDB {
		return m, ErrNotBackup
	}
	return m, nil
}

// Extracted is a backup unpacked for a restore.
type Extracted struct {
	Manifest Manifest
	DBPath   string
	Secrets  map[string][]byte
	Pictures int
	// SitePath is the unpacked site book, "" when the backup has none.
	SitePath string
}

// Extract unpacks a backup: the database to dbPath, pictures under
// eventDir (only when eventDir is set), and returns the secrets.
func Extract(path, passphrase, dbPath, eventDir string) (Extracted, error) {
	tr, c, err := open(path, passphrase)
	if err != nil {
		return Extracted{}, err
	}
	defer c.Close()
	m, err := readManifest(tr)
	if err != nil {
		return Extracted{}, err
	}
	x := Extracted{Manifest: m, Secrets: map[string][]byte{}}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return x, fmt.Errorf("%w: %v", ErrNotBackup, err)
		}
		switch {
		case h.Name == "core.db":
			if err := writeFile(dbPath, tr); err != nil {
				return x, err
			}
			x.DBPath = dbPath
		case h.Name == siteEntry && h.Typeflag == tar.TypeReg:
			p := filepath.Join(filepath.Dir(dbPath), "restored.site")
			if err := writeFile(p, tr); err != nil {
				return x, err
			}
			x.SitePath = p
		case h.Name == "secrets.json":
			var s map[string]string
			if err := json.NewDecoder(io.LimitReader(tr, 4<<20)).Decode(&s); err != nil {
				return x, ErrNotBackup
			}
			for k, v := range s {
				if b, err := base64.StdEncoding.DecodeString(v); err == nil {
					x.Secrets[k] = b
				}
			}
		case strings.HasPrefix(h.Name, "pictures/") && eventDir != "" && h.Typeflag == tar.TypeReg:
			rel := filepath.FromSlash(strings.TrimPrefix(h.Name, "pictures/"))
			dst := filepath.Join(eventDir, rel)
			// No path may leave the pictures folder.
			if r, err := filepath.Rel(eventDir, dst); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
				return x, err
			}
			if err := writeFile(dst, tr); err != nil {
				return x, err
			}
			x.Pictures++
		}
	}
	if x.DBPath == "" {
		return x, ErrNotBackup
	}
	return x, nil
}

func writeFile(path string, r io.Reader) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
