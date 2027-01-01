package remote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// driveObjects stores large files in folders of the user's Google Drive.
// Each file costs few requests (no listing): all installations of VNVR share
// one quota.
type driveObjects struct {
	g  *gdrive
	mu sync.Mutex
	// dirs are the ids of folders, by path ("" is RecordingsFolder).
	dirs map[string]string
}

func driveQuote(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `'`, `\'`) + "'"
}

// folder finds or makes dir.
func (d *driveObjects) folder(ctx context.Context, dir string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dirs == nil {
		d.dirs = map[string]string{}
	}
	parent, at := "", ""
	steps := []string{""}
	if dir != "." && dir != "" {
		for _, s := range strings.Split(dir, "/") {
			at = path.Join(at, s)
			steps = append(steps, at)
		}
	}
	for _, s := range steps {
		if id := d.dirs[s]; id != "" {
			parent = id
			continue
		}
		name := RecordingsFolder
		if s != "" {
			name = path.Base(s)
		}
		q := "name=" + driveQuote(name) + " and mimeType='" + folderType + "' and trashed=false"
		if s != "" {
			q += " and '" + parent + "' in parents"
		}
		l, err := d.g.query(ctx, q)
		if err != nil {
			return "", err
		}
		if len(l) > 0 {
			d.dirs[s] = l[0].ID
			parent = l[0].ID
			continue
		}
		meta := map[string]any{"name": name, "mimeType": folderType}
		if parent != "" {
			meta["parents"] = []string{parent}
		}
		res, err := d.g.sendJSON(ctx, http.MethodPost, gdriveAPI+"/files?fields=id", meta)
		if err != nil {
			return "", err
		}
		var f gfile
		if err := decode(res, &f); err != nil {
			return "", err
		}
		if f.ID == "" {
			return "", errors.New("no folder id")
		}
		d.dirs[s] = f.ID
		parent = f.ID
	}
	return parent, nil
}

func (d *driveObjects) object(p string, f gfile) Object {
	n, _ := strconv.ParseInt(f.Size, 10, 64)
	return Object{ID: f.ID, Path: p, Size: n, Modified: f.ModifiedTime}
}

func (d *driveObjects) Put(ctx context.Context, p string, r io.ReaderAt, size int64, state string, keep func(string)) (Object, error) {
	p, err := clean(p)
	if err != nil {
		return Object{}, err
	}
	session, off := state, int64(0)
	if session != "" && !strings.HasPrefix(session, gdriveUpload+"/") {
		session = ""
	}
	if session != "" {
		f, next, done, err := d.chunk(ctx, session, nil, 0, 0, size)
		switch {
		case done:
			return d.object(p, f), nil
		case errors.Is(err, ErrMissing):
			session = "" // expired
		case err != nil:
			return Object{}, err
		default:
			off = next
		}
	}
	if session == "" {
		for again := false; ; again = true {
			dir, err := d.folder(ctx, path.Dir(p))
			if err != nil {
				return Object{}, err
			}
			res, err := d.g.sendJSON(ctx, http.MethodPost, gdriveUpload+"/files?uploadType=resumable&fields=id,name,size,modifiedTime",
				map[string]any{"name": path.Base(p), "parents": []string{dir}})
			if errors.Is(err, ErrMissing) && !again {
				// The user removed the folder.
				d.mu.Lock()
				d.dirs = nil
				d.mu.Unlock()
				continue
			}
			if err != nil {
				return Object{}, err
			}
			drain(res)
			if session = res.Header.Get("Location"); session == "" {
				return Object{}, errors.New("no upload address")
			}
			break
		}
		keep(session)
	}
	for stuck := 0; stuck < 4; {
		f, next, done, err := d.chunk(ctx, session, r, off, min(chunk, size-off), size)
		if err != nil {
			return Object{}, err
		}
		if done {
			return d.object(p, f), nil
		}
		if next <= off {
			stuck++
		}
		off = next
	}
	return Object{}, errors.New("the upload did not finish")
}

// chunk sends n bytes at off; n 0 asks how far the upload is.
func (d *driveObjects) chunk(ctx context.Context, session string, r io.ReaderAt, off, n, size int64) (f gfile, next int64, done bool, err error) {
	var body io.Reader = http.NoBody
	span := fmt.Sprintf("bytes */%d", size)
	if n > 0 {
		body = io.NewSectionReader(r, off, n)
		span = fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, size)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, session, body)
	if err != nil {
		return f, 0, false, err
	}
	req.ContentLength = n
	req.Header.Set("Content-Range", span)
	res, err := send(req, http.StatusOK, http.StatusCreated, http.StatusPermanentRedirect, http.StatusGone)
	if err != nil {
		return f, 0, false, err
	}
	switch res.StatusCode {
	case http.StatusGone:
		drain(res)
		return f, 0, false, ErrMissing
	case http.StatusPermanentRedirect: // "go on"
		drain(res)
		if _, last, ok := strings.Cut(res.Header.Get("Range"), "-"); ok {
			if v, err := strconv.ParseInt(last, 10, 64); err == nil {
				next = v + 1
			}
		}
		return f, next, false, nil
	}
	if err := decode(res, &f); err != nil {
		return f, 0, false, err
	}
	return f, size, f.ID != "", nil
}

func (d *driveObjects) Stat(ctx context.Context, x Object) (Object, error) {
	res, err := d.g.get(ctx, gdriveAPI+"/files/"+url.PathEscape(x.ID)+"?fields=id,name,size,modifiedTime,trashed")
	if err != nil {
		return Object{}, err
	}
	var f struct {
		gfile
		Trashed bool
	}
	if err := decode(res, &f); err != nil {
		return Object{}, err
	}
	if f.Trashed {
		return Object{}, ErrMissing
	}
	return d.object(x.Path, f.gfile), nil
}

// Walk reads everything VNVR made in the Drive once and puts the folders
// together here: one request for each folder would be thousands.
func (d *driveObjects) Walk(ctx context.Context, dir string, fn func(Object) error) error {
	type item struct {
		ID, Name, Size, MimeType string
		ModifiedTime             time.Time
		Parents                  []string
	}
	folders := map[string]item{}
	var files []item
	token := ""
	for {
		v := url.Values{"q": {"trashed=false"}, "fields": {"nextPageToken,files(id,name,size,modifiedTime,mimeType,parents)"}, "pageSize": {"1000"}}
		if token != "" {
			v.Set("pageToken", token)
		}
		res, err := d.g.get(ctx, gdriveAPI+"/files?"+v.Encode())
		if err != nil {
			return err
		}
		var l struct {
			NextPageToken string
			Files         []item
		}
		if err := decode(res, &l); err != nil {
			return err
		}
		for _, f := range l.Files {
			if f.MimeType == folderType {
				folders[f.ID] = f
			} else {
				files = append(files, f)
			}
		}
		if l.NextPageToken == "" || l.NextPageToken == token {
			break
		}
		token = l.NextPageToken
	}
	for _, f := range files {
		p, at, found := f.Name, f, false
		for depth := 0; depth < 20 && len(at.Parents) > 0; depth++ {
			up, ok := folders[at.Parents[0]]
			if !ok {
				break
			}
			if up.Name == RecordingsFolder {
				found = true
				break
			}
			p, at = up.Name+"/"+p, up
		}
		if !found || dir != "" && !strings.HasPrefix(p, dir+"/") {
			continue
		}
		if err := fn(d.object(p, gfile{ID: f.ID, Name: f.Name, Size: f.Size, ModifiedTime: f.ModifiedTime})); err != nil {
			return err
		}
	}
	return nil
}

func (d *driveObjects) Read(ctx context.Context, x Object, off int64) (io.ReadCloser, error) {
	res, err := d.g.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, gdriveAPI+"/files/"+url.PathEscape(x.ID)+"?alt=media", nil)
		if err == nil {
			setRange(req, off)
		}
		return req, err
	})
	if err != nil {
		return nil, err
	}
	return skipTo(res, off)
}

// Remove deletes for good: what is in Drive's bin still counts as used.
func (d *driveObjects) Remove(ctx context.Context, x Object) error {
	res, err := d.g.do(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodDelete, gdriveAPI+"/files/"+url.PathEscape(x.ID), nil)
	})
	if err != nil {
		return err
	}
	drain(res)
	return nil
}

func (d *driveObjects) keepOne(ctx context.Context, x Object) error {
	dir, err := d.folder(ctx, path.Dir(x.Path))
	if err != nil {
		return err
	}
	l, err := d.g.query(ctx, "name="+driveQuote(path.Base(x.Path))+" and '"+dir+"' in parents and trashed=false")
	if err != nil {
		return err
	}
	for _, f := range l {
		if f.ID != x.ID {
			if err := d.Remove(ctx, d.object(x.Path, f)); err != nil && !errors.Is(err, ErrMissing) {
				return err
			}
		}
	}
	return nil
}

func (d *driveObjects) Space(ctx context.Context) (Space, error) {
	res, err := d.g.get(ctx, gdriveAPI+"/about?fields=storageQuota")
	if err != nil {
		return Space{}, err
	}
	var a struct {
		StorageQuota struct{ Limit, Usage string }
	}
	if err := decode(res, &a); err != nil {
		return Space{}, err
	}
	used, err := strconv.ParseInt(a.StorageQuota.Usage, 10, 64)
	if err != nil {
		return Space{}, ErrNoSpaceInfo
	}
	total, _ := strconv.ParseInt(a.StorageQuota.Limit, 10, 64)
	return Space{Used: used, Total: total}, nil
}
