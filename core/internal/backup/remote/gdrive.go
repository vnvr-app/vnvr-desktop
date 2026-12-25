package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// gdrive keeps the backups in a "VNVR Backups" folder of the user's Drive.
// With the drive.file scope VNVR sees only what it made itself.
type gdrive struct {
	api
	folder string
}

var (
	gdriveAPI    = "https://www.googleapis.com/drive/v3"
	gdriveUpload = "https://www.googleapis.com/upload/drive/v3"
)

// chunk is the size of one upload request: a multiple of 256 KiB (Google)
// and of 320 KiB (Microsoft). A variable for tests.
var chunk int64 = 10 << 20

const folderType = "application/vnd.google-apps.folder"

func (g *gdrive) get(ctx context.Context, address string) (*http.Response, error) {
	return g.do(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	})
}

func (g *gdrive) sendJSON(ctx context.Context, method, address string, body any) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return g.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(b))
		if err == nil {
			req.Header.Set("Content-Type", "application/json; charset=UTF-8")
		}
		return req, err
	})
}

func (g *gdrive) Account(ctx context.Context) (string, error) {
	res, err := g.get(ctx, gdriveAPI+"/about?fields=user(emailAddress)")
	if err != nil {
		return "", err
	}
	var a struct {
		User struct{ EmailAddress string }
	}
	if err := decode(res, &a); err != nil {
		return "", err
	}
	return a.User.EmailAddress, nil
}

type gfile struct {
	ID, Name     string
	Size         string
	ModifiedTime time.Time
}

func (g *gdrive) query(ctx context.Context, q string) ([]gfile, error) {
	var out []gfile
	token := ""
	for page := 0; page < 20; page++ {
		v := url.Values{"q": {q}, "fields": {"nextPageToken,files(id,name,size,modifiedTime)"}, "pageSize": {"1000"}, "orderBy": {"createdTime"}}
		if token != "" {
			v.Set("pageToken", token)
		}
		res, err := g.get(ctx, gdriveAPI+"/files?"+v.Encode())
		if err != nil {
			return nil, err
		}
		var l struct {
			NextPageToken string
			Files         []gfile
		}
		if err := decode(res, &l); err != nil {
			return nil, err
		}
		out = append(out, l.Files...)
		if token = l.NextPageToken; token == "" {
			break
		}
	}
	return out, nil
}

// folderID finds the backup folder, the oldest of that name, or makes it.
func (g *gdrive) folderID(ctx context.Context) (string, error) {
	if g.folder != "" {
		return g.folder, nil
	}
	l, err := g.query(ctx, "name='"+Folder+"' and mimeType='"+folderType+"' and trashed=false")
	if err != nil {
		return "", err
	}
	if len(l) > 0 {
		g.folder = l[0].ID
		return g.folder, nil
	}
	res, err := g.sendJSON(ctx, http.MethodPost, gdriveAPI+"/files?fields=id", map[string]any{"name": Folder, "mimeType": folderType})
	if err != nil {
		return "", err
	}
	var f gfile
	if err := decode(res, &f); err != nil {
		return "", err
	}
	g.folder = f.ID
	return g.folder, nil
}

func (g *gdrive) List(ctx context.Context) ([]File, error) {
	dir, err := g.folderID(ctx)
	if err != nil {
		return nil, err
	}
	l, err := g.query(ctx, "'"+dir+"' in parents and trashed=false")
	if err != nil {
		return nil, err
	}
	var out []File
	for _, f := range l {
		n, _ := strconv.ParseInt(f.Size, 10, 64)
		out = append(out, File{ID: f.ID, Name: f.Name, Size: n, Modified: f.ModifiedTime})
	}
	return out, nil
}

func (g *gdrive) Upload(ctx context.Context, name string, r io.ReaderAt, size int64) error {
	old, err := g.List(ctx)
	if err != nil {
		return err
	}
	meta := map[string]any{"name": name}
	method, address := http.MethodPost, gdriveUpload+"/files?uploadType=resumable"
	for _, f := range old {
		if f.Name == name {
			method, address = http.MethodPatch, gdriveUpload+"/files/"+url.PathEscape(f.ID)+"?uploadType=resumable"
		}
	}
	if method == http.MethodPost {
		meta["parents"] = []string{g.folder}
	}
	res, err := g.sendJSON(ctx, method, address, meta)
	if err != nil {
		return err
	}
	drain(res)
	session := res.Header.Get("Location")
	if session == "" {
		return errors.New("no upload address")
	}
	return uploadChunks(ctx, size, func(off, n int64) (int64, bool, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, session, io.NewSectionReader(r, off, n))
		if err != nil {
			return 0, false, err
		}
		req.ContentLength = n
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, size))
		// 308 is "go on", not a redirect: it has no Location.
		res, err := send(req, http.StatusOK, http.StatusCreated, http.StatusPermanentRedirect)
		if err != nil {
			return 0, false, err
		}
		drain(res)
		if res.StatusCode != http.StatusPermanentRedirect {
			return size, true, nil
		}
		next := int64(0)
		if _, last, ok := strings.Cut(res.Header.Get("Range"), "-"); ok {
			if v, err := strconv.ParseInt(last, 10, 64); err == nil {
				next = v + 1
			}
		}
		return next, false, nil
	})
}

// uploadChunks sends a file in order. put sends n bytes at off and says
// where to go on and whether the service has the whole file.
func uploadChunks(ctx context.Context, size int64, put func(off, n int64) (int64, bool, error)) error {
	off, stuck := int64(0), 0
	for off < size {
		if err := ctx.Err(); err != nil {
			return err
		}
		next, done, err := put(off, min(chunk, size-off))
		if err != nil {
			return err
		}
		if done {
			return nil
		}
		if next <= off {
			if stuck++; stuck > 3 {
				break
			}
		}
		off = next
	}
	return errors.New("the upload did not finish")
}

func (g *gdrive) Download(ctx context.Context, f File, w io.Writer) error {
	res, err := g.get(ctx, gdriveAPI+"/files/"+url.PathEscape(f.ID)+"?alt=media")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(w, res.Body)
	return err
}

// Delete moves a file to Drive's bin, where it can be taken back for 30 days.
func (g *gdrive) Delete(ctx context.Context, f File) error {
	res, err := g.sendJSON(ctx, http.MethodPatch, gdriveAPI+"/files/"+url.PathEscape(f.ID), map[string]any{"trashed": true})
	if err != nil {
		return err
	}
	drain(res)
	return nil
}
