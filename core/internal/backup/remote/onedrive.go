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

// onedrive keeps the backups in VNVR's app folder (Apps/<app name>), the
// only part of OneDrive its permission reaches.
type onedrive struct{ api }

var graphAPI = "https://graph.microsoft.com/v1.0"

func (o *onedrive) get(ctx context.Context, address string, ok ...int) (*http.Response, error) {
	return o.do(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	}, ok...)
}

func (o *onedrive) Account(ctx context.Context) (string, error) {
	res, err := o.get(ctx, graphAPI+"/me?$select=mail,userPrincipalName")
	if err != nil {
		return "", err
	}
	var a struct{ Mail, UserPrincipalName string }
	if err := decode(res, &a); err != nil {
		return "", err
	}
	if a.Mail != "" {
		return a.Mail, nil
	}
	return a.UserPrincipalName, nil
}

func (o *onedrive) List(ctx context.Context) ([]File, error) {
	var out []File
	next := graphAPI + "/me/drive/special/approot/children?$top=200"
	for page := 0; next != "" && page < 50; page++ {
		res, err := o.get(ctx, next)
		if err != nil {
			return nil, err
		}
		var l struct {
			Value []struct {
				ID                   string
				Name                 string
				Size                 int64
				LastModifiedDateTime time.Time
				File                 *struct{}
			}
			Next string `json:"@odata.nextLink"`
		}
		if err := decode(res, &l); err != nil {
			return nil, err
		}
		for _, f := range l.Value {
			if f.File != nil {
				out = append(out, File{ID: f.ID, Name: f.Name, Size: f.Size, Modified: f.LastModifiedDateTime})
			}
		}
		next = l.Next
		// The token only ever goes to the Graph.
		if next != "" && !strings.HasPrefix(next, graphAPI+"/") {
			return nil, errors.New("unexpected next page address")
		}
	}
	return out, nil
}

func (o *onedrive) Upload(ctx context.Context, name string, r io.ReaderAt, size int64) error {
	body, _ := json.Marshal(map[string]any{"item": map[string]any{"@microsoft.graph.conflictBehavior": "replace"}})
	res, err := o.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			graphAPI+"/me/drive/special/approot:/"+url.PathEscape(name)+":/createUploadSession", bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	})
	if err != nil {
		return err
	}
	var s struct{ UploadURL string }
	if err := decode(res, &s); err != nil {
		return err
	}
	if s.UploadURL == "" {
		return errors.New("no upload address")
	}
	return uploadChunks(ctx, size, func(off, n int64) (int64, bool, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.UploadURL, io.NewSectionReader(r, off, n))
		if err != nil {
			return 0, false, err
		}
		req.ContentLength = n
		// The address is its own permission: no token on it.
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", off, off+n-1, size))
		res, err := send(req, http.StatusOK, http.StatusCreated, http.StatusAccepted)
		if err != nil {
			return 0, false, err
		}
		if res.StatusCode != http.StatusAccepted {
			drain(res)
			return size, true, nil
		}
		var a struct{ NextExpectedRanges []string }
		if err := decode(res, &a); err != nil {
			return 0, false, err
		}
		if len(a.NextExpectedRanges) == 0 {
			return off + n, false, nil
		}
		first, _, _ := strings.Cut(a.NextExpectedRanges[0], "-")
		next, err := strconv.ParseInt(first, 10, 64)
		return next, false, err
	})
}

func (o *onedrive) Download(ctx context.Context, f File, w io.Writer) error {
	// Answers with a redirect to a short-lived address; Go drops the token
	// when it leaves the Graph.
	res, err := o.get(ctx, graphAPI+"/me/drive/items/"+url.PathEscape(f.ID)+"/content")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(w, res.Body)
	return err
}

// Delete moves a file to OneDrive's recycle bin.
func (o *onedrive) Delete(ctx context.Context, f File) error {
	res, err := o.do(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodDelete, graphAPI+"/me/drive/items/"+url.PathEscape(f.ID), nil)
	})
	if err != nil {
		return err
	}
	drain(res)
	return nil
}
