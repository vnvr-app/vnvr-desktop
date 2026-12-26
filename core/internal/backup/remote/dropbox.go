package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// dropbox keeps the backups in VNVR's app folder (Apps/<app name>).
type dropbox struct{ api }

var (
	dropboxRPC     = "https://api.dropboxapi.com/2"
	dropboxContent = "https://content.dropboxapi.com/2"
)

// rpc calls an endpoint that takes and answers JSON.
func (d *dropbox) rpc(ctx context.Context, path string, arg, out any) error {
	b, err := json.Marshal(arg)
	if err != nil {
		return err
	}
	res, err := d.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, dropboxRPC+path, bytes.NewReader(b))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	})
	if err != nil {
		return err
	}
	if out == nil {
		drain(res)
		return nil
	}
	return decode(res, out)
}

// apiArg is JSON safe in a header: only ASCII.
func apiArg(v any) string {
	b, _ := json.Marshal(v)
	var s strings.Builder
	for _, r := range string(b) {
		switch {
		case r < 0x7f:
			s.WriteRune(r)
		case r < 0x10000:
			fmt.Fprintf(&s, "\\u%04x", r)
		default:
			r -= 0x10000
			fmt.Fprintf(&s, "\\u%04x\\u%04x", 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		}
	}
	return s.String()
}

// content calls an endpoint whose argument is in a header.
func (d *dropbox) content(ctx context.Context, path string, arg any, body func() io.Reader, n int64) (*http.Response, error) {
	header := apiArg(arg)
	return d.do(ctx, func() (*http.Request, error) {
		var r io.Reader
		if body != nil {
			r = body()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, dropboxContent+path, r)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Dropbox-API-Arg", header)
		if body != nil {
			req.ContentLength = n
			req.Header.Set("Content-Type", "application/octet-stream")
		}
		return req, nil
	})
}

func (d *dropbox) Account(ctx context.Context) (string, error) {
	var a struct{ Email string }
	// This endpoint takes the word null as its argument.
	err := d.rpc(ctx, "/users/get_current_account", nil, &a)
	return a.Email, err
}

func (d *dropbox) List(ctx context.Context) ([]File, error) {
	type answer struct {
		Entries []struct {
			Tag            string `json:".tag"`
			Name           string
			PathLower      string    `json:"path_lower"`
			ServerModified time.Time `json:"server_modified"`
			Size           int64
		}
		Cursor  string
		HasMore bool `json:"has_more"`
	}
	var out []File
	var a answer
	// "" is the root of the app folder.
	if err := d.rpc(ctx, "/files/list_folder", map[string]any{"path": ""}, &a); err != nil {
		return nil, err
	}
	for page := 0; page < 50; page++ {
		for _, e := range a.Entries {
			if e.Tag == "file" {
				out = append(out, File{ID: e.PathLower, Name: e.Name, Size: e.Size, Modified: e.ServerModified})
			}
		}
		if !a.HasMore {
			break
		}
		cursor := a.Cursor
		a = answer{}
		if err := d.rpc(ctx, "/files/list_folder/continue", map[string]any{"cursor": cursor}, &a); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *dropbox) Upload(ctx context.Context, name string, r io.ReaderAt, size int64) error {
	part := func(off, n int64) func() io.Reader {
		return func() io.Reader { return io.NewSectionReader(r, off, n) }
	}
	n := min(chunk, size)
	res, err := d.content(ctx, "/files/upload_session/start", map[string]any{"close": false}, part(0, n), n)
	if err != nil {
		return err
	}
	var s struct {
		SessionID string `json:"session_id"`
	}
	if err := decode(res, &s); err != nil {
		return err
	}
	off := n
	for off < size {
		n = min(chunk, size-off)
		res, err := d.content(ctx, "/files/upload_session/append_v2",
			map[string]any{"cursor": map[string]any{"session_id": s.SessionID, "offset": off}}, part(off, n), n)
		if err != nil {
			return err
		}
		drain(res)
		off += n
	}
	res, err = d.content(ctx, "/files/upload_session/finish", map[string]any{
		"cursor": map[string]any{"session_id": s.SessionID, "offset": off},
		"commit": map[string]any{"path": "/" + name, "mode": "overwrite", "mute": true},
	}, part(off, 0), 0)
	if err != nil {
		return err
	}
	drain(res)
	return nil
}

func (d *dropbox) Download(ctx context.Context, f File, w io.Writer) error {
	res, err := d.content(ctx, "/files/download", map[string]any{"path": f.ID}, nil, 0)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(w, res.Body)
	return err
}

// Delete removes a file; Dropbox keeps deleted files for a while.
func (d *dropbox) Delete(ctx context.Context, f File) error {
	return d.rpc(ctx, "/files/delete_v2", map[string]any{"path": f.ID}, nil)
}
