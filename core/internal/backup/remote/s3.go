package remote

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// s3 keeps the backups under "VNVR Backups/" in a bucket of an
// S3-compatible service (path-style addresses, Signature Version 4).
type s3 struct {
	endpoint                    *url.URL
	region, bucket, key, secret string
	now                         func() time.Time
}

const unsigned = "UNSIGNED-PAYLOAD"

func newS3(p Params) (*s3, error) {
	u, err := checkURL(p.URL)
	if err != nil {
		return nil, err
	}
	bucket := strings.TrimSpace(p.Bucket)
	if bucket == "" || strings.ContainsAny(bucket, "/?#") || p.User == "" || p.Password == "" {
		return nil, ErrAddress
	}
	region := strings.TrimSpace(p.Region)
	if region == "" {
		region = "us-east-1"
	}
	return &s3{endpoint: u, region: region, bucket: bucket, key: strings.TrimSpace(p.User), secret: p.Password, now: time.Now}, nil
}

func (s *s3) Account(context.Context) (string, error) { return s.endpoint.Host + "/" + s.bucket, nil }

// s3Escape is the percent encoding of Signature Version 4.
func s3Escape(v string, slash bool) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && slash:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

func mac(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// request builds a signed request. object is the key in the bucket, "" for
// the bucket itself.
func (s *s3) request(ctx context.Context, method, object string, query map[string]string, body io.Reader) (*http.Request, error) {
	p := strings.TrimSuffix(s.endpoint.Path, "/") + "/" + s.bucket
	if object != "" {
		p += "/" + object
	}
	keys := make([]string, 0, len(query))
	for k := range query {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	q := make([]string, 0, len(keys))
	for _, k := range keys {
		q = append(q, s3Escape(k, false)+"="+s3Escape(query[k], false))
	}
	canonQuery := strings.Join(q, "&")
	canonPath := s3Escape(p, true)
	raw := s.endpoint.Scheme + "://" + s.endpoint.Host + canonPath
	if canonQuery != "" {
		raw += "?" + canonQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, raw, body)
	if err != nil {
		return nil, err
	}
	s.sign(req, canonPath, canonQuery, unsigned)
	return req, nil
}

// sign adds Signature Version 4 headers to req.
func (s *s3) sign(req *http.Request, canonPath, canonQuery, payload string) {
	now := s.now().UTC()
	stamp, day := now.Format("20060102T150405Z"), now.Format("20060102")
	req.Header.Set("x-amz-date", stamp)
	req.Header.Set("x-amz-content-sha256", payload)
	const signed = "host;x-amz-content-sha256;x-amz-date"
	canonical := strings.Join([]string{req.Method, canonPath, canonQuery,
		"host:" + req.URL.Host, "x-amz-content-sha256:" + payload, "x-amz-date:" + stamp, "", signed, payload}, "\n")
	scope := day + "/" + s.region + "/s3/aws4_request"
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	key := mac(mac(mac(mac([]byte("AWS4"+s.secret), day), s.region), "s3"), "aws4_request")
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.key+"/"+scope+
		", SignedHeaders="+signed+", Signature="+hex.EncodeToString(mac(key, toSign)))
}

// sendS3 adds the "access denied" answer of S3 to the refused logins.
func sendS3(req *http.Request) (*http.Response, error) {
	res, err := send(req, http.StatusOK, http.StatusNoContent, http.StatusForbidden)
	if err == nil && res.StatusCode == http.StatusForbidden {
		// Some services refuse a full account the same way as a wrong key.
		if err := statusError(res); errors.Is(err, ErrFull) {
			return nil, err
		}
		return nil, ErrLogin
	}
	return res, err
}

func (s *s3) List(ctx context.Context) ([]File, error) {
	var out []File
	token := ""
	for page := 0; page < 50; page++ {
		q := map[string]string{"list-type": "2", "prefix": Folder + "/"}
		if token != "" {
			q["continuation-token"] = token
		}
		req, err := s.request(ctx, http.MethodGet, "", q, nil)
		if err != nil {
			return nil, err
		}
		res, err := sendS3(req)
		if err != nil {
			return nil, err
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
		err = xml.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&l)
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		for _, c := range l.Contents {
			name := strings.TrimPrefix(c.Key, Folder+"/")
			if name != "" && !strings.Contains(name, "/") {
				out = append(out, File{ID: name, Name: name, Size: c.Size, Modified: c.LastModified})
			}
		}
		if !l.IsTruncated || l.NextContinuationToken == "" {
			break
		}
		token = l.NextContinuationToken
	}
	return out, nil
}

func (s *s3) Upload(ctx context.Context, name string, r io.ReaderAt, size int64) error {
	if size > 5<<30 {
		return errors.New("over 5 GB: too large for one S3 upload; leave event pictures out")
	}
	req, err := s.request(ctx, http.MethodPut, Folder+"/"+name, nil, io.NewSectionReader(r, 0, size))
	if err != nil {
		return err
	}
	req.ContentLength = size
	res, err := sendS3(req)
	if err != nil {
		return err
	}
	drain(res)
	return nil
}

func (s *s3) Download(ctx context.Context, f File, w io.Writer) error {
	req, err := s.request(ctx, http.MethodGet, Folder+"/"+f.Name, nil, nil)
	if err != nil {
		return err
	}
	res, err := sendS3(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, err = io.Copy(w, res.Body)
	return err
}

func (s *s3) Delete(ctx context.Context, f File) error {
	req, err := s.request(ctx, http.MethodDelete, Folder+"/"+f.Name, nil, nil)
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
