package remote

// Large files in folders: recordings and clips (package offsite). The same
// connections as the backups, but files have a path, an interrupted upload
// goes on where it stopped, and removing a file frees its space at once.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RecordingsFolder holds the recordings on a drive, beside Folder.
const RecordingsFolder = "VNVR Recordings"

// Object is one file under RecordingsFolder.
type Object struct {
	ID       string // what the service calls it
	Path     string // "a/b/c.mp4", relative to RecordingsFolder
	Size     int64
	Modified time.Time
}

// Space is how full a storage is. Total is 0 when it has no limit.
type Space struct {
	Used  int64 `json:"used"`
	Total int64 `json:"total"`
}

// ErrNoSpaceInfo: the storage does not say how full it is.
var ErrNoSpaceInfo = errors.New("the storage does not say how full it is")

// ErrBusy: the service asks for fewer requests. BusyError says how long.
var ErrBusy = errors.New("the storage is busy")

// BusyError is an answer that asks to come back later.
type BusyError struct {
	After time.Duration
	text  string
}

func (e *BusyError) Error() string { return e.text }

// Is makes errors.Is(err, ErrBusy) work.
func (e *BusyError) Is(target error) bool { return target == ErrBusy }

// Objects is a connected storage for large files.
type Objects interface {
	// Put uploads size bytes of r to path and returns the stored file. state
	// is what keep was last given for the same file, "" at first: an upload
	// that stopped goes on from there when the service can do that. The
	// state may carry the permission to write: it is a secret.
	Put(ctx context.Context, path string, r io.ReaderAt, size int64, state string, keep func(string)) (Object, error)
	// Stat reads a file's size anew; ErrMissing when it is gone.
	Stat(ctx context.Context, o Object) (Object, error)
	// Walk calls fn for every file under dir ("" for all).
	Walk(ctx context.Context, dir string, fn func(Object) error) error
	// Read returns the file from off to its end.
	Read(ctx context.Context, o Object, off int64) (io.ReadCloser, error)
	// Remove deletes a file for good where the service allows it: one in a
	// recycle bin would go on using the space.
	Remove(ctx context.Context, o Object) error
	// Space says how full the storage is, or ErrNoSpaceInfo.
	Space(ctx context.Context) (Space, error)
}

// OpenObjects returns the storage of a saved connection. save is called when
// the service hands out a new refresh token.
func OpenObjects(k Kind, s Saved, save func(Saved) error) (Objects, error) {
	t, err := Open(k, s, save)
	if err != nil {
		return nil, err
	}
	switch t := t.(type) {
	case *s3:
		return s3Objects{t}, nil
	case *webdav:
		return &davObjects{w: t}, nil
	case *gdrive:
		return &driveObjects{g: t}, nil
	case *onedrive:
		return &oneObjects{o: t}, nil
	case *dropbox:
		return dropObjects{t}, nil
	}
	return nil, ErrNotSetUp
}

// KeepOne removes the other files of x's path. Only Google Drive has them: it
// never replaces a file.
func KeepOne(ctx context.Context, o Objects, x Object) error {
	if d, ok := o.(*driveObjects); ok {
		return d.keepOne(ctx, x)
	}
	return nil
}

// retryAfter reads a Retry-After header given in seconds.
func retryAfter(res *http.Response) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(res.Header.Get("Retry-After")))
	if err != nil || n < 0 {
		return 0
	}
	return min(time.Duration(n)*time.Second, 6*time.Hour)
}

// clean refuses a path that would leave its folder.
func clean(p string) (string, error) {
	c := path.Clean("/" + p)[1:]
	if c == "" || c != p {
		return "", fmt.Errorf("%w: path", ErrAddress)
	}
	return c, nil
}

// skipTo makes body start at off when the server ignored the Range header.
// Some send the range with status 200: Content-Range tells.
func skipTo(res *http.Response, off int64) (io.ReadCloser, error) {
	ranged := res.StatusCode == http.StatusPartialContent || strings.HasPrefix(res.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(off, 10)+"-")
	if off > 0 && !ranged {
		if _, err := io.CopyN(io.Discard, res.Body, off); err != nil {
			res.Body.Close()
			return nil, err
		}
	}
	return res.Body, nil
}

func setRange(req *http.Request, off int64) {
	if off > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(off, 10)+"-")
	}
}

// Offline reports whether err came from the line and not from the service:
// no answer, or one cut short. A file of this computer that cannot be read is
// neither, though its error looks like a net.Error.
func Offline(err error) bool {
	var local *fs.PathError
	if errors.As(err, &local) {
		return false
	}
	var n net.Error
	return errors.As(err, &n) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}
