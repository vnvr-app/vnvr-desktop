package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// s3Objects stores large files with multipart uploads. Every part but the
// last has the same size (Cloudflare R2 insists), at least 5 MiB, and there
// are at most 10,000 of them.
type s3Objects struct{ s *s3 }

// s3Part is the smallest part used. A variable for tests.
var s3Part int64 = 16 << 20

type s3State struct {
	ID   string `json:"id"`
	Part int64  `json:"part"`
}

func s3Key(p string) string { return RecordingsFolder + "/" + p }

func (o s3Objects) Put(ctx context.Context, p string, r io.ReaderAt, size int64, state string, keep func(string)) (Object, error) {
	p, err := clean(p)
	if err != nil {
		return Object{}, err
	}
	done := Object{ID: p, Path: p, Size: size}
	if size <= s3Part {
		req, err := o.s.request(ctx, http.MethodPut, s3Key(p), nil, io.NewSectionReader(r, 0, size))
		if err != nil {
			return Object{}, err
		}
		req.ContentLength = size
		if size == 0 {
			req.Body = http.NoBody
		}
		res, err := sendS3(req)
		if err != nil {
			return Object{}, err
		}
		drain(res)
		return done, nil
	}
	var st s3State
	parts := map[int]string{}
	if json.Unmarshal([]byte(state), &st) == nil && st.ID != "" && st.Part >= s3Part {
		parts, err = o.parts(ctx, p, st, size)
		if errors.Is(err, ErrMissing) {
			// The upload is unknown: it was finished and the answer lost, or
			// the service dropped it after some days.
			if got, err := o.Stat(ctx, done); err == nil && got.Size == size {
				return got, nil
			}
			st, parts, err = s3State{}, map[int]string{}, nil
		}
		if err != nil {
			return Object{}, err
		}
	} else {
		st = s3State{}
	}
	if st.ID == "" {
		if st.ID, err = o.begin(ctx, p); err != nil {
			return Object{}, err
		}
		st.Part = s3Part
		for size > st.Part*10000 {
			st.Part *= 2
		}
		b, _ := json.Marshal(st)
		keep(string(b))
	}
	count := int((size + st.Part - 1) / st.Part)
	for n := 1; n <= count; n++ {
		if parts[n] != "" {
			continue
		}
		off := int64(n-1) * st.Part
		length := min(st.Part, size-off)
		req, err := o.s.request(ctx, http.MethodPut, s3Key(p), map[string]string{"partNumber": strconv.Itoa(n), "uploadId": st.ID}, io.NewSectionReader(r, off, length))
		if err != nil {
			return Object{}, err
		}
		req.ContentLength = length
		res, err := sendS3(req)
		if err != nil {
			return Object{}, err
		}
		drain(res)
		if parts[n] = res.Header.Get("ETag"); parts[n] == "" {
			return Object{}, errors.New("no ETag for a part")
		}
	}
	return done, o.finish(ctx, p, st.ID, parts, count)
}

func (o s3Objects) begin(ctx context.Context, p string) (string, error) {
	req, err := o.s.request(ctx, http.MethodPost, s3Key(p), map[string]string{"uploads": ""}, nil)
	if err != nil {
		return "", err
	}
	res, err := sendS3(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var a struct{ UploadId string }
	if err := xml.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&a); err != nil {
		return "", err
	}
	if a.UploadId == "" {
		return "", errors.New("no upload id")
	}
	return a.UploadId, nil
}

// parts lists what the service already has of an upload.
func (o s3Objects) parts(ctx context.Context, p string, st s3State, size int64) (map[int]string, error) {
	out := map[int]string{}
	marker := ""
	for page := 0; page < 20; page++ {
		q := map[string]string{"uploadId": st.ID}
		if marker != "" {
			q["part-number-marker"] = marker
		}
		req, err := o.s.request(ctx, http.MethodGet, s3Key(p), q, nil)
		if err != nil {
			return nil, err
		}
		res, err := sendS3(req)
		if err != nil {
			return nil, err
		}
		var l struct {
			Part []struct {
				PartNumber int
				ETag       string
				Size       int64
			}
			IsTruncated          bool
			NextPartNumberMarker string
		}
		err = xml.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		for _, x := range l.Part {
			if x.Size == min(st.Part, size-int64(x.PartNumber-1)*st.Part) {
				out[x.PartNumber] = x.ETag
			}
		}
		if !l.IsTruncated || l.NextPartNumberMarker == "" {
			break
		}
		marker = l.NextPartNumberMarker
	}
	return out, nil
}

func (o s3Objects) finish(ctx context.Context, p, id string, parts map[int]string, count int) error {
	type part struct {
		PartNumber int
		ETag       string
	}
	body := struct {
		XMLName xml.Name `xml:"CompleteMultipartUpload"`
		Part    []part
	}{}
	for n := 1; n <= count; n++ {
		body.Part = append(body.Part, part{n, parts[n]})
	}
	b, err := xml.Marshal(body)
	if err != nil {
		return err
	}
	req, err := o.s.request(ctx, http.MethodPost, s3Key(p), map[string]string{"uploadId": id}, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/xml")
	res, err := sendS3(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	// S3 may say 200 first and fail afterwards, in the body.
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if bytes.Contains(answer, []byte("<Error>")) {
		text := strings.Join(strings.Fields(string(answer)), " ")
		return fmt.Errorf("the upload was not completed: %s", text[:min(len(text), 200)])
	}
	return nil
}

func (o s3Objects) Stat(ctx context.Context, x Object) (Object, error) {
	req, err := o.s.request(ctx, http.MethodHead, s3Key(x.Path), nil, nil)
	if err != nil {
		return Object{}, err
	}
	res, err := sendS3(req)
	if err != nil {
		return Object{}, err
	}
	drain(res)
	t, _ := http.ParseTime(res.Header.Get("Last-Modified"))
	return Object{ID: x.Path, Path: x.Path, Size: res.ContentLength, Modified: t}, nil
}

func (o s3Objects) Walk(ctx context.Context, dir string, fn func(Object) error) error {
	prefix := RecordingsFolder + "/"
	if dir != "" {
		prefix += dir + "/"
	}
	token := ""
	for {
		q := map[string]string{"list-type": "2", "prefix": prefix}
		if token != "" {
			q["continuation-token"] = token
		}
		req, err := o.s.request(ctx, http.MethodGet, "", q, nil)
		if err != nil {
			return err
		}
		res, err := sendS3(req)
		if err != nil {
			return err
		}
		var l struct {
			Contents []struct {
				Key          string
				Size         int64
				LastModified time.Time
			}
			IsTruncated           bool
			NextContinuationToken string
		}
		err = xml.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return err
		}
		for _, c := range l.Contents {
			p, ok := strings.CutPrefix(c.Key, RecordingsFolder+"/")
			if !ok || p == "" || strings.HasSuffix(p, "/") {
				continue
			}
			if err := fn(Object{ID: p, Path: p, Size: c.Size, Modified: c.LastModified}); err != nil {
				return err
			}
		}
		if !l.IsTruncated || l.NextContinuationToken == "" || l.NextContinuationToken == token {
			return nil
		}
		token = l.NextContinuationToken
	}
}

func (o s3Objects) Read(ctx context.Context, x Object, off int64) (io.ReadCloser, error) {
	req, err := o.s.request(ctx, http.MethodGet, s3Key(x.Path), nil, nil)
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

func (o s3Objects) Remove(ctx context.Context, x Object) error {
	req, err := o.s.request(ctx, http.MethodDelete, s3Key(x.Path), nil, nil)
	if err != nil {
		return err
	}
	res, err := sendS3(req)
	if err != nil {
		return err
	}
	drain(res)
	return nil
}

func (o s3Objects) Space(context.Context) (Space, error) { return Space{}, ErrNoSpaceInfo }
