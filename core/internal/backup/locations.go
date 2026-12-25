package backup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Location is a folder a backup can go to: one that a cloud drive's own
// app syncs, found on this computer. Detection is best effort; the UI also
// lets the user pick any folder.
type Location struct {
	Kind string `json:"kind"` // google-drive, onedrive, dropbox, icloud
	Name string `json:"name"` // what the user sees, e.g. "Google Drive (an@example.com)"
	Path string `json:"path"` // the folder VNVR suggests: <drive>/VNVR Backups
	Root string `json:"root"` // the synced folder itself
}

// Subfolder is created inside a drive for the backups.
const Subfolder = "VNVR Backups"

// Locations finds the synced folders of this user's cloud drives.
func Locations() []Location {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	env := func(k string) string { return os.Getenv(k) }
	return locationsIn(runtime.GOOS, home, env)
}

func locationsIn(goos, home string, env func(string) string) []Location {
	var out []Location
	seen := map[string]bool{}
	add := func(kind, name, root string) {
		if root == "" {
			return
		}
		if fi, err := os.Stat(root); err != nil || !fi.IsDir() {
			return
		}
		clean := filepath.Clean(root)
		if seen[clean] {
			return
		}
		seen[clean] = true
		out = append(out, Location{Kind: kind, Name: name, Root: clean, Path: filepath.Join(clean, Subfolder)})
	}
	cloud := filepath.Join(home, "Library", "CloudStorage")
	glob := func(pattern string) []string {
		m, _ := filepath.Glob(pattern)
		sort.Strings(m)
		return m
	}
	suffix := func(dir, prefix string) string {
		s := strings.TrimPrefix(filepath.Base(dir), prefix)
		if s == "" {
			return ""
		}
		return " (" + s + ")"
	}

	// Google Drive for desktop.
	if goos == "darwin" {
		for _, d := range glob(filepath.Join(cloud, "GoogleDrive-*")) {
			for _, sub := range []string{"My Drive", "Drive của tôi"} {
				add("google-drive", "Google Drive"+suffix(d, "GoogleDrive-"), filepath.Join(d, sub))
			}
		}
	}
	if goos == "windows" {
		for _, l := range "GHIJKLMNOPQRSTUVWXYZ" {
			add("google-drive", "Google Drive", string(l)+`:\My Drive`)
		}
		add("google-drive", "Google Drive", filepath.Join(home, "My Drive"))
	}

	// OneDrive.
	if goos == "darwin" {
		for _, d := range glob(filepath.Join(cloud, "OneDrive*")) {
			add("onedrive", "OneDrive"+suffix(d, "OneDrive-"), d)
		}
	}
	if goos == "windows" {
		add("onedrive", "OneDrive", env("OneDriveConsumer"))
		add("onedrive", "OneDrive (work)", env("OneDriveCommercial"))
		add("onedrive", "OneDrive", env("OneDrive"))
	}

	// Dropbox: info.json names the folder of each account.
	var infos []string
	if goos == "windows" {
		infos = []string{filepath.Join(env("APPDATA"), "Dropbox", "info.json"), filepath.Join(env("LOCALAPPDATA"), "Dropbox", "info.json")}
	} else {
		infos = []string{filepath.Join(home, ".dropbox", "info.json")}
	}
	for _, p := range infos {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var info map[string]struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(b, &info) != nil {
			continue
		}
		keys := make([]string, 0, len(info))
		for k := range info {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			name := "Dropbox"
			if k == "business" {
				name = "Dropbox (business)"
			}
			add("dropbox", name, info[k].Path)
		}
	}
	if goos == "darwin" {
		for _, d := range glob(filepath.Join(cloud, "Dropbox*")) {
			add("dropbox", "Dropbox", d)
		}
	}

	// iCloud Drive.
	if goos == "darwin" {
		add("icloud", "iCloud Drive", filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs"))
	}
	if goos == "windows" {
		add("icloud", "iCloud Drive", filepath.Join(home, "iCloud Drive"))
		add("icloud", "iCloud Drive", filepath.Join(home, "iCloudDrive"))
	}
	return out
}

// KindOf says which drive a folder is in, from the known locations; "" for
// a plain folder (a NAS, a USB disk).
func KindOf(path string, locs []Location) string {
	p := filepath.Clean(path)
	for _, l := range locs {
		if p == l.Root || strings.HasPrefix(p, l.Root+string(filepath.Separator)) {
			return l.Kind
		}
	}
	return ""
}
