package remote

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
)

// davObjects stores large files in folders under the user's WebDAV folder.
// WebDAV has no common way to go on with an upload: one that stops starts
// again.
type davObjects struct {
	w  *webdav
	mu sync.Mutex
	// made are folders known to exist.
	made map[string]bool
}

func (d *davObjects) name(p string) string {
	if p == "" {
		return RecordingsFolder + "/"
	}
	return RecordingsFolder + "/" + p
}

// folder makes dir and the folders above it.
func (d *davObjects) folder(ctx context.Context, dir string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.made == nil {
		d.made = map[string]bool{}
	}
	steps := []string{"", RecordingsFolder}
	if dir != "." && dir != "" {
		at := RecordingsFolder
		for _, s := range strings.Split(dir, "/") {
			at += "/" + s
			steps = append(steps, at)
		}
	}
	if d.made[steps[len(steps)-1]] {
		return nil
	}
	for _, s := range steps {
		if d.made[s] {
			continue
		}
		name := s
		if name != "" {
			name += "/"
		}
		req, err := d.w.request(ctx, "MKCOL", name, nil)
		if err != nil {
			return err
		}
		// 405: it exists. The user's own folder may refuse in other ways:
		// whether it works shows in the steps below it.
		res, err := send(req, http.StatusCreated, http.StatusOK, http.StatusMethodNotAllowed, http.StatusNoContent)
		if err != nil {
			if s == "" && !errors.Is(err, ErrLogin) {
				continue
			}
			return err
		}
		drain(res)
		d.made[s] = true
	}
	return nil
}

func (d *davObjects) forget() {
	d.mu.Lock()
	d.made = nil
	d.mu.Unlock()
}

func (d *davObjects) Put(ctx context.Context, p string, r io.ReaderAt, size int64, _ string, _ func(string)) (Object, error) {
	p, err := clean(p)
	if err != nil {
		return Object{}, err
	}
	part := d.name(p) + ".partial"
	for again := false; ; again = true {
		if err := d.folder(ctx, path.Dir(p)); err != nil {
			return Object{}, err
		}
		req, err := d.w.request(ctx, http.MethodPut, part, io.NewSectionReader(r, 0, size))
		if err != nil {
			return Object{}, err
		}
		req.ContentLength = size
		if size == 0 {
			req.Body = http.NoBody
		}
		res, err := send(req, http.StatusOK, http.StatusCreated, http.StatusNoContent, http.StatusNotFound, http.StatusConflict)
		if err != nil {
			d.w.discard(part)
			return Object{}, err
		}
		if res.StatusCode != http.StatusNotFound && res.StatusCode != http.StatusConflict {
			drain(res)
			break
		}
		if again {
			return Object{}, statusError(res)
		}
		// Somebody removed the folder since.
		drain(res)
		d.forget()
	}
	req, err := d.w.request(ctx, "MOVE", part, nil)
	if err != nil {
		return Object{}, err
	}
	to := *d.w.dir
	to.Path += d.name(p)
	to.RawPath = ""
	req.Header.Set("Destination", to.String())
	req.Header.Set("Overwrite", "T")
	res, err := send(req)
	if err != nil {
		d.w.discard(part)
		return Object{}, err
	}
	drain(res)
	return Object{ID: p, Path: p, Size: size}, nil
}

const davProps = `<?xml version="1.0" encoding="utf-8"?>
<propfind xmlns="DAV:"><prop><getcontentlength/><getlastmodified/><resourcetype/></prop></propfind>`

const davQuota = `<?xml version="1.0" encoding="utf-8"?>
<propfind xmlns="DAV:"><prop><quota-available-bytes/><quota-used-bytes/></prop></propfind>`

func (d *davObjects) propfind(ctx context.Context, name, depth, body string, into any) error {
	req, err := d.w.request(ctx, "PROPFIND", name, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Depth", depth)
	req.Header.Set("Content-Type", "application/xml")
	res, err := send(req, http.StatusMultiStatus)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return xml.NewDecoder(io.LimitReader(res.Body, 32<<20)).Decode(into)
}

func (d *davObjects) Stat(ctx context.Context, x Object) (Object, error) {
	var l davList
	if err := d.propfind(ctx, d.name(x.Path), "0", davProps, &l); err != nil {
		return Object{}, err
	}
	for _, r := range l.Responses {
		for _, p := range r.Propstat {
			if p.Prop.Type.Collection == nil && p.Prop.Modified != "" || p.Prop.Length > 0 {
				t, _ := http.ParseTime(p.Prop.Modified)
				return Object{ID: x.Path, Path: x.Path, Size: p.Prop.Length, Modified: t}, nil
			}
		}
	}
	return Object{}, ErrMissing
}

func (d *davObjects) Walk(ctx context.Context, dir string, fn func(Object) error) error {
	var l davList
	name := d.name(dir)
	if !strings.HasSuffix(name, "/") {
		name += "/"
	}
	err := d.propfind(ctx, name, "1", davProps, &l)
	if errors.Is(err, ErrMissing) {
		return nil
	}
	if err != nil {
		return err
	}
	self := path.Clean(d.w.dir.Path + name)
	for _, r := range l.Responses {
		href, err := url.Parse(r.Href)
		if err != nil {
			continue
		}
		full := path.Clean(href.Path)
		base := path.Base(full)
		// The folder lists itself too.
		if full == self || base == "." || base == "/" {
			continue
		}
		o := Object{Path: path.Join(dir, base)}
		o.ID = o.Path
		folder := false
		for _, p := range r.Propstat {
			folder = folder || p.Prop.Type.Collection != nil
			if p.Prop.Length > 0 {
				o.Size = p.Prop.Length
			}
			if t, err := http.ParseTime(p.Prop.Modified); err == nil {
				o.Modified = t
			}
		}
		if folder {
			err = d.Walk(ctx, o.Path, fn)
		} else {
			err = fn(o)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *davObjects) Read(ctx context.Context, x Object, off int64) (io.ReadCloser, error) {
	req, err := d.w.request(ctx, http.MethodGet, d.name(x.Path), nil)
	if err != nil {
		return nil, err
	}
	setRange(req, off)
	res, err := send(req)
	if err != nil {
		return nil, err
	}
	return skipTo(res, off)
}

func (d *davObjects) Remove(ctx context.Context, x Object) error {
	return d.w.Delete(ctx, File{Name: d.name(x.Path)})
}

func (d *davObjects) Space(ctx context.Context) (Space, error) {
	var l struct {
		Responses []struct {
			Propstat []struct {
				Prop struct {
					Free string `xml:"DAV: quota-available-bytes"`
					Used string `xml:"DAV: quota-used-bytes"`
				} `xml:"DAV: prop"`
			} `xml:"DAV: propstat"`
		} `xml:"DAV: response"`
	}
	if err := d.propfind(ctx, "", "0", davQuota, &l); err != nil {
		return Space{}, err
	}
	for _, r := range l.Responses {
		for _, p := range r.Propstat {
			free, err1 := strconv.ParseInt(strings.TrimSpace(p.Prop.Free), 10, 64)
			used, err2 := strconv.ParseInt(strings.TrimSpace(p.Prop.Used), 10, 64)
			// Nextcloud uses negative numbers for "no limit" and "unknown".
			if err1 == nil && err2 == nil && free >= 0 && used >= 0 {
				return Space{Used: used, Total: used + free}, nil
			}
		}
	}
	return Space{}, ErrNoSpaceInfo
}
