package app

import (
	"errors"
	"strings"
	"testing"
)

func TestNoCredentials(t *testing.T) {
	for _, in := range []string{
		`Put "http://127.0.0.1:1/api/streams?src=rtsp%3A%2F%2Fadmin%3Asecret%40cam": refused`,
		`describe rtsp://admin:secret@192.168.1.2:554/x: 453`,
	} {
		if out := noCredentials(errors.New(in)); strings.Contains(out, "secret") {
			t.Errorf("password left in %q", out)
		}
	}
}
