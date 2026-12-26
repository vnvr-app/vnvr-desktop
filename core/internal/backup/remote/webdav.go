package remote

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// webdav keeps the backups in the folder the user names: a NAS, Nextcloud
// or a hosting account.
type webdav struct {
	dir            *url.URL // ends with "/"
	user, password string
}

func newWebDAV(p Params) (*webdav, error) {
	u, err := checkURL(p.URL)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(u.Path, "/") {
		u.Path += "/"
		u.RawPath = ""
	}
	return &webdav{dir: u, user: p.User, password: p.Password}, nil
}

func (w *webdav) Account(context.Context) (string, error) { return w.dir.String(), nil }

func (w *webdav) request(ctx context.Context, method, name string, body io.Reader) (*http.Request, error) {
	u := *w.dir
	if name != "" {
		u.Path += name
		u.RawPath = ""
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	if w.user != "" || w.password != "" {
		req.SetBasicAuth(w.user, w.password)
	}
	return req, nil
}

const propfind = `<?xml version="1.0" encoding="utf-8"?>
<propfind xmlns="DAV:"><prop><getcontentlength/><getlastmodified/><resourcetype/></prop></propfind>`

type davList struct {
	Responses []struct {
		Href     string `xml:"DAV: href"`
		Propstat []struct {
			Prop struct {
				Length   int64  `xml:"DAV: getcontentlength"`
				Modified string `xml:"DAV: getlastmodified"`
				Type     struct {
					Collection *struct{} `xml:"DAV: collection"`
				} `xml:"DAV: resourcetype"`
			} `xml:"DAV: prop"`
		} `xml:"DAV: propstat"`
	} `xml:"DAV: response"`
}

func (w *webdav) List(ctx context.Context) ([]File, error) {
	for made := false; ; made = true {
		req, err := w.request(ctx, "PROPFIND", "", strings.NewReader(propfind))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Depth", "1")
		req.Header.Set("Content-Type", "application/xml")
		res, err := send(req, http.StatusMultiStatus)
		if errors.Is(err, ErrMissing) && !made {
			// The last part of the address may not exist yet.
			if err := w.makeFolder(ctx); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		var l davList
		err = xml.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		var out []File
		for _, r := range l.Responses {
			href, err := url.Parse(r.Href)
			if err != nil {
				continue
			}
			f := File{Name: path.Base(href.Path)}
			dir := false
			for _, p := range r.Propstat {
				if p.Prop.Type.Collection != nil {
					dir = true
				}
				if p.Prop.Length > 0 {
					f.Size = p.Prop.Length
				}
				if t, err := http.ParseTime(p.Prop.Modified); err == nil {
					f.Modified = t
				}
			}
			if !dir {
				f.ID = f.Name
				out = append(out, f)
			}
		}
		return out, nil
	}
}

func (w *webdav) makeFolder(ctx context.Context) error {
	req, err := w.request(ctx, "MKCOL", "", nil)
	if err != nil {
		return err
	}
	res, err := send(req)
	if err != nil {
		return err
	}
	drain(res)
	return nil
}

// Upload writes beside the final name and renames, so that a dropped
// connection never leaves a half file that looks like a backup.
func (w *webdav) Upload(ctx context.Context, name string, r io.ReaderAt, size int64) error {
	part := name + ".partial"
	put := func() (*http.Response, error) {
		req, err := w.request(ctx, http.MethodPut, part, io.NewSectionReader(r, 0, size))
		if err != nil {
			return nil, err
		}
		req.ContentLength = size
		return send(req, http.StatusOK, http.StatusCreated, http.StatusNoContent, http.StatusNotFound, http.StatusConflict)
	}
	res, err := put()
	if err == nil && (res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict) {
		// The folder was removed since the connection was made.
		drain(res)
		if err := w.makeFolder(ctx); err != nil {
			return err
		}
		if res, err = put(); err == nil && res.StatusCode >= 300 {
			return statusError(res)
		}
	}
	if err != nil {
		w.discard(part)
		return err
	}
	drain(res)
	req, err := w.request(ctx, "MOVE", part, nil)
	if err != nil {
		return err
	}
	to := *w.dir
	to.Path += name
	to.RawPath = ""
	req.Header.Set("Destination", to.String())
	req.Header.Set("Overwrite", "T")
	if res, err = send(req); err != nil {
		w.discard(part)
		return err
	}
	drain(res)
	return nil
}

// discard removes a half upload, even when the upload was cancelled.
func (w *webdav) discard(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = w.Delete(ctx, File{Name: name})
}

func (w *webdav) Download(ctx context.Context, f File, out io.Writer) error {
	req, err := w.request(ctx, http.MethodGet, f.Name, nil)
	if err != nil {
		return err
	}
	res, err := send(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(out, res.Body)
	return err
}

func (w *webdav) Delete(ctx context.Context, f File) error {
	req, err := w.request(ctx, http.MethodDelete, f.Name, nil)
	if err != nil {
		return err
	}
	res, err := send(req)
	if err != nil {
		return err
	}
	drain(res)
	return nil
}
