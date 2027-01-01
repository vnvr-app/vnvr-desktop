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
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// oneObjects stores large files in folders under VNVR's app folder.
type oneObjects struct {
	o    *onedrive
	mu   sync.Mutex
	made map[string]bool
}

// oneItem is the address of a path in the app folder.
func oneItem(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return graphAPI + "/me/drive/special/approot:/" + strings.Join(parts, "/")
}

func (d *oneObjects) post(ctx context.Context, address string, body any, ok ...int) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return d.o.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(b))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	}, ok...)
}

func (d *oneObjects) folder(ctx context.Context, dir string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.made == nil {
		d.made = map[string]bool{}
	}
	full := path.Join(RecordingsFolder, dir)
	if d.made[full] {
		return nil
	}
	at := ""
	for _, s := range strings.Split(full, "/") {
		parent := graphAPI + "/me/drive/special/approot/children"
		if at != "" {
			parent = oneItem(at) + ":/children"
		}
		at = path.Join(at, s)
		if d.made[at] {
			continue
		}
		res, err := d.post(ctx, parent, map[string]any{"name": s, "folder": map[string]any{}, "@microsoft.graph.conflictBehavior": "fail"},
			http.StatusOK, http.StatusCreated, http.StatusConflict)
		if err != nil {
			return err
		}
		drain(res)
		d.made[at] = true
	}
	return nil
}

type oneFile struct {
	ID                   string
	Name                 string
	Size                 int64
	LastModifiedDateTime time.Time
	File                 *struct{}
	Folder               *struct{}
}

func (f oneFile) object(p string) Object {
	return Object{ID: f.ID, Path: p, Size: f.Size, Modified: f.LastModifiedDateTime}
}

func (d *oneObjects) Put(ctx context.Context, p string, r io.ReaderAt, size int64, state string, keep func(string)) (Object, error) {
	p, err := clean(p)
	if err != nil {
		return Object{}, err
	}
	session, off := state, int64(0)
	if session != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, session, nil)
		if err != nil {
			return Object{}, err
		}
		res, err := send(req)
		switch {
		case errors.Is(err, ErrMissing):
			// Finished with the answer lost, or expired.
			if got, err := d.at(ctx, p); err == nil && got.Size == size {
				return got, nil
			}
			session = ""
		case err != nil:
			return Object{}, err
		default:
			if off, err = nextRange(res, 0); err != nil {
				return Object{}, err
			}
		}
	}
	if session == "" {
		for again := false; ; again = true {
			if err := d.folder(ctx, path.Dir(p)); err != nil {
				return Object{}, err
			}
			res, err := d.post(ctx, oneItem(RecordingsFolder+"/"+p)+":/createUploadSession",
				map[string]any{"item": map[string]any{"@microsoft.graph.conflictBehavior": "replace"}})
			if errors.Is(err, ErrMissing) && !again {
				d.mu.Lock()
				d.made = nil
				d.mu.Unlock()
				continue
			}
			if err != nil {
				return Object{}, err
			}
			var s struct{ UploadURL string }
			if err := decode(res, &s); err != nil {
				return Object{}, err
			}
			if session = s.UploadURL; session == "" {
				return Object{}, errors.New("no upload address")
			}
			break
		}
		keep(session)
	}
	for stuck := 0; stuck < 4; {
		n := min(chunk, size-off)
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, session, io.NewSectionReader(r, off, n))
		if err != nil {
			return Object{}, err
		}
		req.ContentLength = n
		// The address is its own permission: no token on it.
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, size))
		res, err := send(req, http.StatusOK, http.StatusCreated, http.StatusAccepted)
		if err != nil {
			return Object{}, err
		}
		if res.StatusCode != http.StatusAccepted {
			var f oneFile
			if err := decode(res, &f); err != nil {
				return Object{}, err
			}
			return f.object(p), nil
		}
		next, err := nextRange(res, off+n)
		if err != nil {
			return Object{}, err
		}
		if next <= off {
			stuck++
		}
		off = next
	}
	return Object{}, errors.New("the upload did not finish")
}

// nextRange reads where an upload session goes on.
func nextRange(res *http.Response, or int64) (int64, error) {
	var a struct{ NextExpectedRanges []string }
	if err := decode(res, &a); err != nil {
		return 0, err
	}
	if len(a.NextExpectedRanges) == 0 {
		return or, nil
	}
	first, _, _ := strings.Cut(a.NextExpectedRanges[0], "-")
	return strconv.ParseInt(first, 10, 64)
}

func (d *oneObjects) at(ctx context.Context, p string) (Object, error) {
	res, err := d.o.get(ctx, oneItem(RecordingsFolder+"/"+p))
	if err != nil {
		return Object{}, err
	}
	var f oneFile
	if err := decode(res, &f); err != nil {
		return Object{}, err
	}
	return f.object(p), nil
}

func (d *oneObjects) Stat(ctx context.Context, x Object) (Object, error) { return d.at(ctx, x.Path) }

func (d *oneObjects) Walk(ctx context.Context, dir string, fn func(Object) error) error {
	next := oneItem(path.Join(RecordingsFolder, dir)) + ":/children?$top=200"
	for next != "" {
		res, err := d.o.get(ctx, next)
		if errors.Is(err, ErrMissing) {
			return nil
		}
		if err != nil {
			return err
		}
		var l struct {
			Value []oneFile
			Next  string `json:"@odata.nextLink"`
		}
		if err := decode(res, &l); err != nil {
			return err
		}
		for _, f := range l.Value {
			p := path.Join(dir, f.Name)
			if f.Folder != nil {
				err = d.Walk(ctx, p, fn)
			} else {
				err = fn(f.object(p))
			}
			if err != nil {
				return err
			}
		}
		next = l.Next
		// The token only ever goes to the Graph.
		if next != "" && !strings.HasPrefix(next, graphAPI+"/") {
			return errors.New("unexpected next page address")
		}
	}
	return nil
}

func (d *oneObjects) Read(ctx context.Context, x Object, off int64) (io.ReadCloser, error) {
	res, err := d.o.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, graphAPI+"/me/drive/items/"+url.PathEscape(x.ID)+"/content", nil)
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

// Remove deletes for good where the account allows it, else it moves the
// file to the recycle bin.
func (d *oneObjects) Remove(ctx context.Context, x Object) error {
	item := graphAPI + "/me/drive/items/" + url.PathEscape(x.ID)
	res, err := d.post(ctx, item+"/permanentDelete", struct{}{})
	if err == nil {
		drain(res)
		return nil
	}
	if errors.Is(err, ErrMissing) {
		if _, serr := d.Stat(ctx, x); errors.Is(serr, ErrMissing) {
			return err
		}
	}
	if errors.Is(err, ErrBusy) || errors.Is(err, ErrReconnect) || ctx.Err() != nil {
		return err
	}
	return d.o.Delete(ctx, File{ID: x.ID})
}

func (d *oneObjects) Space(ctx context.Context) (Space, error) {
	res, err := d.o.get(ctx, graphAPI+"/me/drive?$select=quota")
	if err != nil {
		if errors.Is(err, ErrReconnect) || ctx.Err() != nil {
			return Space{}, err
		}
		// The app folder's permission may not reach this.
		return Space{}, ErrNoSpaceInfo
	}
	var a struct {
		Quota struct{ Total, Used int64 }
	}
	if err := decode(res, &a); err != nil || a.Quota.Total <= 0 {
		return Space{}, ErrNoSpaceInfo
	}
	return Space{Used: a.Quota.Used, Total: a.Quota.Total}, nil
}
