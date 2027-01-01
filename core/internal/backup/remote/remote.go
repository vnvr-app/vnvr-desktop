// Package remote uploads backup files straight from this computer to the
// user's own storage: Google Drive, OneDrive, Dropbox, a WebDAV folder or
// an S3-compatible bucket. No VNVR server is involved. A file is already
// encrypted when it gets here.
//
// What a connection needs (a refresh token or the user's keys) is kept in
// the vault, under one entry per service, and is not part of a backup.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Kind names a storage service.
type Kind string

// The services.
const (
	GoogleDrive Kind = "google-drive"
	OneDrive    Kind = "onedrive"
	Dropbox     Kind = "dropbox"
	WebDAV      Kind = "webdav"
	S3          Kind = "s3"
)

// Kinds lists the services in the order the app shows them.
var Kinds = []Kind{GoogleDrive, OneDrive, Dropbox, WebDAV, S3}

// Folder holds the backups on a drive.
const Folder = "VNVR Backups"

// App registrations, set at build time (-ldflags -X). A build without them
// does not offer that drive, so a fork registers its own applications.
// Google gives a desktop client a "secret" that is not one: it ships in
// every copy of the app, and PKCE is what protects the sign-in.
var (
	GoogleClientID     string
	GoogleClientSecret string
	OneDriveClientID   string
	DropboxAppKey      string
)

// Errors the UI explains.
var (
	// ErrReconnect: the service no longer accepts the saved sign-in.
	ErrReconnect = errors.New("sign in to the drive again")
	ErrLogin     = errors.New("the server refused the user name or key")
	ErrAddress   = errors.New("address not allowed")
	ErrFull      = errors.New("no space left")
	ErrMissing   = errors.New("not found")
	ErrNotSetUp  = errors.New("not set up in this build")
)

// File is one backup in the storage.
type File struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// Target is a connected storage.
type Target interface {
	// Account names the connection for the user: an e-mail address, a folder
	// address or a bucket.
	Account(ctx context.Context) (string, error)
	// List returns the files in the backup folder.
	List(ctx context.Context) ([]File, error)
	// Upload puts size bytes of r in the backup folder under name,
	// replacing a file of that name.
	Upload(ctx context.Context, name string, r io.ReaderAt, size int64) error
	Download(ctx context.Context, f File, w io.Writer) error
	Delete(ctx context.Context, f File) error
}

// Params is what the user types for a connection without a sign-in page.
type Params struct {
	URL      string `json:"url,omitempty"`      // WebDAV folder, or S3 endpoint
	User     string `json:"user,omitempty"`     // WebDAV user, or S3 access key
	Password string `json:"password,omitempty"` // WebDAV password, or S3 secret key
	Region   string `json:"region,omitempty"`
	Bucket   string `json:"bucket,omitempty"`
}

// Saved is the vault entry of a connection.
type Saved struct {
	Params
	RefreshToken string `json:"refreshToken,omitempty"`
	Account      string `json:"account,omitempty"`
}

// VaultKey is where a connection is kept.
func VaultKey(k Kind) string { return "backup/remote/" + string(k) }

// Load returns a saved connection.
func Load(v vault.Vault, k Kind) (Saved, bool) {
	var s Saved
	b, err := v.Get(VaultKey(k))
	if err != nil || json.Unmarshal(b, &s) != nil {
		return Saved{}, false
	}
	return s, true
}

// Store saves a connection.
func Store(v vault.Vault, k Kind, s Saved) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return v.Put(VaultKey(k), b)
}

// SignsIn says whether a service is connected on its own sign-in page.
func SignsIn(k Kind) bool { return k == GoogleDrive || k == OneDrive || k == Dropbox }

// Available says whether this build can connect a service.
func Available(k Kind) bool {
	if !SignsIn(k) {
		return k == WebDAV || k == S3
	}
	p, ok := Provider(k)
	return ok && p.ClientID != ""
}

// Open returns the target of a saved connection. save is called when the
// service hands out a new refresh token.
func Open(k Kind, s Saved, save func(Saved) error) (Target, error) {
	switch k {
	case WebDAV:
		return newWebDAV(s.Params)
	case S3:
		return newS3(s.Params)
	}
	p, ok := Provider(k)
	if !ok || p.ClientID == "" {
		return nil, ErrNotSetUp
	}
	tok := &tokens{p: p, saved: s, save: save}
	switch k {
	case GoogleDrive:
		return &gdrive{api: api{tok: tok}}, nil
	case OneDrive:
		return &onedrive{api: api{tok: tok}}, nil
	default:
		return &dropbox{api: api{tok: tok}}, nil
	}
}

// client has no overall timeout (an upload may take an hour on a slow
// line); the caller's context bounds it, and a silent server is dropped.
var client = &http.Client{
	Transport: func() http.RoundTripper {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.ResponseHeaderTimeout = 5 * time.Minute
		return t
	}(),
	CheckRedirect: redirect,
}

// redirect follows only downloads. Following a redirected upload would turn
// it into a GET that "succeeds" without sending anything, and a step down
// from https would show a password on the wire.
func redirect(req *http.Request, via []*http.Request) error {
	first := via[0]
	if first.Method != http.MethodGet || len(via) > 5 || (first.URL.Scheme == "https" && req.URL.Scheme != "https") {
		return http.ErrUseLastResponse
	}
	return nil
}

// quiet drops the address from a network error: upload addresses carry the
// permission to write in their path and query.
func quiet(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		host := "server"
		if p, perr := url.Parse(u.URL); perr == nil && p.Host != "" {
			host = p.Host
		}
		return fmt.Errorf("%s: %w", host, u.Err)
	}
	return err
}

// checkURL accepts https anywhere, and plain http only for this computer or
// the local network (a NAS), since the password goes with every request.
func checkURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, ErrAddress
	}
	switch u.Scheme {
	case "https":
		return u, nil
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); ip != nil {
			if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
				return u, nil
			}
		} else if host == "localhost" || strings.HasSuffix(host, ".local") || !strings.Contains(host, ".") {
			return u, nil
		}
	}
	return nil, ErrAddress
}

// statusError turns a failed answer into an error worth showing. It reads
// and closes the body.
func statusError(res *http.Response) error {
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 600))
	text := strings.Join(strings.Fields(string(b)), " ")
	switch {
	case res.StatusCode == http.StatusTooManyRequests, res.StatusCode == http.StatusServiceUnavailable,
		strings.Contains(text, "ateLimitExceeded"):
		return &BusyError{After: retryAfter(res), text: res.Request.URL.Host + ": " + res.Status}
	case res.StatusCode == http.StatusUnauthorized:
		return ErrLogin
	case res.StatusCode == http.StatusNotFound:
		return ErrMissing
	case res.StatusCode == http.StatusInsufficientStorage,
		strings.Contains(text, "storageQuotaExceeded"), strings.Contains(text, "quotaLimitReached"), strings.Contains(text, "insufficient_space"),
		strings.Contains(text, "QuotaExceeded"), strings.Contains(text, "cap exceeded"), strings.Contains(text, "StorageFull"):
		return ErrFull
	}
	if len(text) > 200 {
		text = text[:200]
	}
	return fmt.Errorf("%s: %s %s", res.Request.URL.Host, res.Status, text)
}

// send runs a request and returns the answer if its status is in ok
// (any 2xx when ok is empty).
func send(req *http.Request, ok ...int) (*http.Response, error) {
	res, err := client.Do(req)
	if err != nil {
		return nil, quiet(err)
	}
	if len(ok) == 0 && res.StatusCode/100 == 2 {
		return res, nil
	}
	for _, c := range ok {
		if res.StatusCode == c {
			return res, nil
		}
	}
	return nil, statusError(res)
}

func decode(res *http.Response, v any) error {
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(v)
}

func drain(res *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<20))
	res.Body.Close()
}
