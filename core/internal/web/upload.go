package web

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	uploadPath = "/api/upload"
	uploadType = "application/octet-stream"
	// uploadsDir, in the first root, holds the backups a browser sent. Only
	// files named with uploadPrefix are ever removed: the folder is inside a
	// media folder that may hold the user's own files.
	uploadsDir   = "VNVR Uploads"
	uploadPrefix = "upload-"
	// keptUploads bounds what a signed-in browser can fill the disk with.
	keptUploads   = 3
	maxUpload     = 4 << 30
	uploadTimeout = 30 * time.Minute
)

// upload takes a backup file from the browser, so that a server can be
// restored from a computer that has no way to copy files onto it. Restoring
// it is a call of its own, which asks for the password.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(strings.ReplaceAll(r.URL.Query().Get("name"), "\\", "/"))
	if len(s.o.Roots) == 0 || len(name) > 200 || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".vnvrbak") {
		writeError(w, http.StatusBadRequest, "Invalid parameters")
		return
	}
	// One at a time, so a session cannot fill the disk with parallel sends.
	if !s.uploading.TryLock() {
		writeError(w, http.StatusConflict, "Another file is being sent. Try again when it is done.")
		return
	}
	defer s.uploading.Unlock()
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadTimeout))
	dir := filepath.Join(s.o.Roots[0], uploadsDir)
	path, err := save(dir, uploadPrefix+name, http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "This file is too large")
			return
		}
		s.log.Warn("web: upload failed", "err", err)
		writeError(w, http.StatusInternalServerError, "The file could not be saved. Check the free space of the server.")
		return
	}
	prune(dir, path)
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

// save writes body as dir/name, readable by the server alone.
func save(dir, name string, body io.Reader) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	return path, os.Rename(f.Name(), path)
}

// prune keeps the newest uploads, keep among them, and touches nothing else.
func prune(dir, keep string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var files []fs.FileInfo
	for _, e := range entries {
		n := e.Name()
		if !strings.HasPrefix(n, uploadPrefix) || !strings.EqualFold(filepath.Ext(n), ".vnvrbak") {
			continue
		}
		if i, err := e.Info(); err == nil && i.Mode().IsRegular() && filepath.Join(dir, n) != keep {
			files = append(files, i)
		}
	}
	slices.SortFunc(files, func(a, b fs.FileInfo) int { return b.ModTime().Compare(a.ModTime()) })
	for i, f := range files {
		if i >= keptUploads-1 {
			_ = os.Remove(filepath.Join(dir, f.Name()))
		}
	}
}
