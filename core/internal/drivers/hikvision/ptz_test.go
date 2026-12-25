package hikvision_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
)

type bodyRecorder struct {
	mu   sync.Mutex
	reqs []string
	next http.Handler
}

func (r *bodyRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	b, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.reqs = append(r.reqs, req.Method+" "+req.URL.Path+" "+string(b))
	r.mu.Unlock()
	r.next.ServeHTTP(w, req)
}

func TestHikvisionPTZ(t *testing.T) {
	ok := authtest.Reply{ContentType: "application/xml", Body: []byte(`<ResponseStatus><statusCode>1</statusCode></ResponseStatus>`)}
	rec := &bodyRecorder{next: authtest.Files{
		"PUT /ISAPI/PTZCtrl/channels/1/continuous":     ok,
		"PUT /ISAPI/PTZCtrl/channels/1/presets/2/goto": ok,
	}}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: rec})
	d := hikvision.Driver{}
	ctx := context.Background()
	if err := d.PTZMove(ctx, tg, 1, drivers.Move{Pan: 0.5, Tilt: -1, Zoom: 0}); err != nil {
		t.Fatal(err)
	}
	if err := d.PTZStop(ctx, tg, 1, drivers.Move{}); err != nil {
		t.Fatal(err)
	}
	if err := d.PTZGotoPreset(ctx, tg, 1, 2); err != nil {
		t.Fatal(err)
	}
	// Digest: each request is first sent without credentials; keep the last of each.
	var got []string
	for i, r := range rec.reqs {
		if i+1 < len(rec.reqs) && rec.reqs[i+1] == r {
			continue
		}
		got = append(got, r)
	}
	all := strings.Join(got, "\n")
	for _, want := range []string{
		"<pan>50</pan><tilt>-100</tilt><zoom>0</zoom>",
		"<pan>0</pan><tilt>0</tilt><zoom>0</zoom>",
		"PUT /ISAPI/PTZCtrl/channels/1/presets/2/goto",
	} {
		if !strings.Contains(all, want) {
			t.Fatalf("missing %q in\n%s", want, all)
		}
	}
}
