// Package lab is the AI video lab: the user gives
// VNVR a video file or a stream URL and sees what VNVR AI detects, tracks
// and counts in it, without a camera. The video goes through the same
// vnvr-ai sidecar and detector as the cameras. Results live in a temporary
// folder for the session only and never reach ai_objects or ai_counts.
package lab

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// Errors returned by the Manager; the app maps them to RPC codes.
var (
	ErrInvalid  = errors.New("lab: invalid parameters")
	ErrNotFound = errors.New("lab: not found")
	ErrBusy     = errors.New("lab: another video is being analysed")
	ErrNotReady = errors.New("lab: the result is not ready")
)

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// Limits.
const (
	// MaxSeconds is the longest stretch of video one run analyses.
	MaxSeconds = 600
	// DefaultURLSeconds is how long a stream is recorded when no length
	// is given.
	DefaultURLSeconds = 60
	// MinURLSeconds is the shortest stream recording.
	MinURLSeconds = 5
	// MaxFileSize bounds the file given (camera exports are large, but a
	// lab run reads at most MaxSeconds of it).
	MaxFileSize = 64 << 30
	maxURL      = 2048
)

// videoExt lists the file types accepted: the containers cameras, NVRs and
// phones export H.264/H.265 in, which the ffmpeg shipped with VNVR reads.
// Anything else is refused before ffmpeg sees it.
var videoExt = map[string]bool{
	".mp4": true, ".m4v": true, ".mov": true, ".mkv": true, ".ts": true, ".mts": true, ".m2ts": true,
	".3gp": true, ".h264": true, ".264": true, ".h265": true, ".265": true, ".hevc": true,
}

// Source is a checked input: a local file or a stream URL.
type Source struct {
	File string   // absolute, symlinks resolved
	URL  *url.URL // rtsp, rtsps, http or https
}

// IsURL reports whether the source is a stream.
func (s Source) IsURL() bool { return s.URL != nil }

// Label is what the UI shows: the file's name, or the URL without
// credentials or query (which may hold a token).
func (s Source) Label() string {
	if s.URL == nil {
		return filepath.Base(s.File)
	}
	u := *s.URL
	u.User, u.RawQuery, u.ForceQuery, u.Fragment = nil, "", false, ""
	return u.String()
}

// CheckSource checks exactly one of path and rawURL.
func CheckSource(path, rawURL string) (Source, error) {
	path, rawURL = strings.TrimSpace(path), strings.TrimSpace(rawURL)
	switch {
	case path != "" && rawURL != "":
		return Source{}, invalidf("give a file or a URL, not both")
	case path != "":
		p, err := CheckFile(path)
		return Source{File: p}, err
	case rawURL != "":
		u, err := CheckURL(rawURL)
		return Source{URL: u}, err
	}
	return Source{}, invalidf("no video")
}

// CheckFile accepts an absolute path to a regular video file and returns it
// with symlinks resolved. Folders, devices, pipes and other file types are
// refused.
func CheckFile(p string) (string, error) {
	if strings.ContainsRune(p, 0) || !filepath.IsAbs(p) {
		return "", invalidf("the path must be absolute")
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(p))
	if err != nil {
		return "", invalidf("file not found")
	}
	if !videoExt[strings.ToLower(filepath.Ext(real))] {
		return "", invalidf("not a video file")
	}
	fi, err := os.Stat(real)
	if err != nil || !fi.Mode().IsRegular() {
		return "", invalidf("file not found")
	}
	if fi.Size() == 0 || fi.Size() > MaxFileSize {
		return "", invalidf("file size")
	}
	return real, nil
}

// CheckURL accepts rtsp://, rtsps://, http:// and https:// (HLS is http).
// go2rtc sources such as exec: or echo:, file:, and every other scheme are
// refused: ffmpeg would run or open them.
func CheckURL(raw string) (*url.URL, error) {
	if len(raw) > maxURL {
		return nil, invalidf("URL too long")
	}
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return nil, invalidf("URL has spaces")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, invalidf("not a URL")
	}
	switch strings.ToLower(u.Scheme) {
	case "rtsp", "rtsps", "http", "https":
	default:
		return nil, invalidf("only rtsp, rtsps, http and https URLs")
	}
	if u.Opaque != "" || u.Hostname() == "" {
		return nil, invalidf("URL without a host")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	return u, nil
}
