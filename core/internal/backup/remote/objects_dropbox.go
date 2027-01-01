package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// dropObjects stores large files in folders under VNVR's app folder.
type dropObjects struct{ d *dropbox }

// dropChunk is a multiple of 4 MiB, as Dropbox asks. A variable for tests.
var dropChunk int64 = 8 << 20

func dropPath(p string) string {
	if p == "" {
		return "/" + RecordingsFolder
	}
	return "/" + RecordingsFolder + "/" + p
}

type dropFile struct {
	Tag            string `json:".tag"`
	ID             string
	Name           string
	PathDisplay    string    `json:"path_display"`
	ServerModified time.Time `json:"server_modified"`
	Size           int64
}

func (f dropFile) object() Object {
	p := strings.TrimPrefix(f.PathDisplay, "/")
	// The folder's name keeps the letter case it was made with.
	if i := strings.IndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	return Object{ID: f.ID, Path: p, Size: f.Size, Modified: f.ServerModified}
}

// call sends one request and also reads the "409" answers, in which Dropbox
// says what is wrong with the call itself.
func (o dropObjects) call(ctx context.Context, address string, arg any, r io.ReaderAt, off, n int64, out any) (conflict string, err error) {
	header := ""
	rpc := strings.HasPrefix(address, dropboxRPC)
	b, err := json.Marshal(arg)
	if err != nil {
		return "", err
	}
	if !rpc {
		header = apiArg(arg)
	}
	res, err := o.d.do(ctx, func() (*http.Request, error) {
		var body io.Reader
		if rpc {
			body = strings.NewReader(string(b))
		} else if n > 0 {
			body = io.NewSectionReader(r, off, n)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, body)
		if err != nil {
			return nil, err
		}
		if rpc {
			req.Header.Set("Content-Type", "application/json")
		} else {
			req.Header.Set("Dropbox-API-Arg", header)
			req.Header.Set("Content-Type", "application/octet-stream")
			req.ContentLength = n
		}
		return req, nil
	}, http.StatusOK, http.StatusConflict)
	if err != nil {
		return "", err
	}
	if res.StatusCode == http.StatusConflict {
		defer res.Body.Close()
		text, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return string(text), nil
	}
	if out == nil {
		drain(res)
		return "", nil
	}
	return "", decode(res, out)
}

func dropError(conflict string) error {
	switch {
	case strings.Contains(conflict, "insufficient_space"):
		return ErrFull
	case strings.Contains(conflict, "not_found"):
		return ErrMissing
	}
	text := strings.Join(strings.Fields(conflict), " ")
	return fmt.Errorf("dropbox: %s", text[:min(len(text), 200)])
}

func (o dropObjects) Put(ctx context.Context, p string, r io.ReaderAt, size int64, state string, keep func(string)) (Object, error) {
	p, err := clean(p)
	if err != nil {
		return Object{}, err
	}
	session, off := state, int64(0)
	start := func() error {
		var s struct {
			SessionID string `json:"session_id"`
		}
		conflict, err := o.call(ctx, dropboxContent+"/files/upload_session/start", map[string]any{"close": false}, nil, 0, 0, &s)
		if err == nil && conflict != "" {
			err = dropError(conflict)
		}
		if err != nil {
			return err
		}
		if s.SessionID == "" {
			return errors.New("no upload session")
		}
		session, off = s.SessionID, 0
		keep(session)
		return nil
	}
	if session == "" {
		if err := start(); err != nil {
			return Object{}, err
		}
	}
	restarted := false // a session that is gone is replaced once
	for fixes := 0; ; {
		cursor := map[string]any{"session_id": session, "offset": off}
		var conflict string
		if off < size {
			n := min(dropChunk, size-off)
			if conflict, err = o.call(ctx, dropboxContent+"/files/upload_session/append_v2", map[string]any{"cursor": cursor}, r, off, n, nil); err != nil {
				return Object{}, err
			}
			if conflict == "" {
				off += n
				continue
			}
		} else {
			var f dropFile
			if conflict, err = o.call(ctx, dropboxContent+"/files/upload_session/finish", map[string]any{"cursor": cursor,
				"commit": map[string]any{"path": dropPath(p), "mode": "overwrite", "mute": true}}, nil, 0, 0, &f); err != nil {
				return Object{}, err
			}
			if conflict == "" {
				return Object{ID: f.ID, Path: p, Size: f.Size, Modified: f.ServerModified}, nil
			}
		}
		// Dropbox says how much it has: after a lost answer, or when going
		// on with an earlier upload.
		var e struct {
			Error struct {
				CorrectOffset *int64 `json:"correct_offset"`
				LookupFailed  struct {
					CorrectOffset *int64 `json:"correct_offset"`
				} `json:"lookup_failed"`
			}
		}
		_ = json.Unmarshal([]byte(conflict), &e)
		at := e.Error.CorrectOffset
		if at == nil {
			at = e.Error.LookupFailed.CorrectOffset
		}
		if fixes++; at != nil && *at <= size && fixes < 5 {
			off = *at
			continue
		}
		if !restarted && (strings.Contains(conflict, "not_found") || strings.Contains(conflict, "closed")) {
			restarted = true
			if got, err := o.Stat(ctx, Object{Path: p}); err == nil && got.Size == size {
				return got, nil
			}
			if err := start(); err != nil {
				return Object{}, err
			}
			continue
		}
		return Object{}, dropError(conflict)
	}
}

func (o dropObjects) Stat(ctx context.Context, x Object) (Object, error) {
	var f dropFile
	conflict, err := o.call(ctx, dropboxRPC+"/files/get_metadata", map[string]any{"path": dropPath(x.Path)}, nil, 0, 0, &f)
	if err == nil && conflict != "" {
		err = dropError(conflict)
	}
	if err != nil {
		return Object{}, err
	}
	return Object{ID: f.ID, Path: x.Path, Size: f.Size, Modified: f.ServerModified}, nil
}

func (o dropObjects) Walk(ctx context.Context, dir string, fn func(Object) error) error {
	address, arg := dropboxRPC+"/files/list_folder", map[string]any{"path": dropPath(dir), "recursive": true, "limit": 2000}
	for {
		var a struct {
			Entries []dropFile
			Cursor  string
			HasMore bool `json:"has_more"`
		}
		conflict, err := o.call(ctx, address, arg, nil, 0, 0, &a)
		if err != nil {
			return err
		}
		if conflict != "" {
			if err := dropError(conflict); !errors.Is(err, ErrMissing) {
				return err
			}
			return nil
		}
		for _, f := range a.Entries {
			if f.Tag == "file" {
				if err := fn(f.object()); err != nil {
					return err
				}
			}
		}
		if !a.HasMore {
			return nil
		}
		address, arg = dropboxRPC+"/files/list_folder/continue", map[string]any{"cursor": a.Cursor}
	}
}

func (o dropObjects) Read(ctx context.Context, x Object, off int64) (io.ReadCloser, error) {
	header := apiArg(map[string]any{"path": dropPath(x.Path)})
	res, err := o.d.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, dropboxContent+"/files/download", nil)
		if err == nil {
			req.Header.Set("Dropbox-API-Arg", header)
			setRange(req, off)
		}
		return req, err
	})
	if err != nil {
		return nil, err
	}
	return skipTo(res, off)
}

// Remove deletes a file; Dropbox keeps deleted files for a while.
func (o dropObjects) Remove(ctx context.Context, x Object) error {
	conflict, err := o.call(ctx, dropboxRPC+"/files/delete_v2", map[string]any{"path": dropPath(x.Path)}, nil, 0, 0, nil)
	if err == nil && conflict != "" {
		err = dropError(conflict)
	}
	return err
}

func (o dropObjects) Space(ctx context.Context) (Space, error) {
	var a struct {
		Used       int64
		Allocation struct{ Allocated int64 }
	}
	// This endpoint takes the word null as its argument.
	conflict, err := o.call(ctx, dropboxRPC+"/users/get_space_usage", nil, nil, 0, 0, &a)
	if err != nil {
		return Space{}, err
	}
	if conflict != "" || a.Allocation.Allocated <= 0 {
		return Space{}, ErrNoSpaceInfo
	}
	return Space{Used: a.Used, Total: a.Allocation.Allocated}, nil
}
