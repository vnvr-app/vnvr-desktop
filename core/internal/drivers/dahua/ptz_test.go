package dahua_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
)

type recorder struct {
	mu   sync.Mutex
	reqs []string
	next http.Handler
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	r.reqs = append(r.reqs, req.Method+" "+req.URL.RequestURI())
	r.mu.Unlock()
	_, _ = io.Copy(io.Discard, req.Body)
	r.next.ServeHTTP(w, req)
}

func TestDahuaPTZ(t *testing.T) {
	ok := authtest.Reply{Body: []byte("OK\r\n")}
	rec := &recorder{next: authtest.Files{"/cgi-bin/ptz.cgi": ok}}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: rec})
	d := dahua.Driver{}
	ctx := context.Background()
	if err := d.PTZMove(ctx, tg, 2, drivers.Move{Pan: -0.5, Tilt: 0.5, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.PTZStop(ctx, tg, 2, drivers.Move{Pan: -0.5, Tilt: 0.5, Zoom: 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.PTZGotoPreset(ctx, tg, 2, 3); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"GET /cgi-bin/ptz.cgi?action=start&arg1=0&arg2=4&arg3=0&channel=2&code=LeftUp",
		"GET /cgi-bin/ptz.cgi?action=start&arg1=0&arg2=0&arg3=0&channel=2&code=ZoomTele",
		"GET /cgi-bin/ptz.cgi?action=stop&arg1=0&arg2=0&arg3=0&channel=2&code=LeftUp",
		"GET /cgi-bin/ptz.cgi?action=stop&arg1=0&arg2=0&arg3=0&channel=2&code=ZoomTele",
		"GET /cgi-bin/ptz.cgi?action=start&arg1=0&arg2=3&arg3=0&channel=2&code=GotoPreset",
	}
	if !reflect.DeepEqual(rec.reqs, want) {
		t.Fatalf("requests:\n%v\nwant\n%v", rec.reqs, want)
	}
}
