package dahua_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/dahua"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
)

func TestDahuaClock(t *testing.T) {
	rec := &recorder{next: authtest.Files{"/cgi-bin/global.cgi": authtest.Reply{Body: []byte("result=2026-12-17 10:05:06\r\n")}}}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: rec})
	d := dahua.Driver{}
	dt, err := d.DeviceTime(context.Background(), tg)
	if err != nil || dt.Wall != time.Date(2026, 12, 17, 10, 5, 6, 0, time.UTC) || dt.HasOffset {
		t.Fatalf("%+v %v", dt, err)
	}
	now := time.Date(2026, 12, 17, 11, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	if err := d.SetDeviceTime(context.Background(), tg, now); err != nil {
		t.Fatal(err)
	}
	last := rec.reqs[len(rec.reqs)-1]
	if !strings.Contains(last, "action=setCurrentTime") || !strings.Contains(last, "time=2026-12-17+11%3A00%3A00") {
		t.Fatalf("request %s", last)
	}
}

func TestPOSIXZone(t *testing.T) {
	if z := drivers.POSIXZone("UTC", 7*3600); z != "UTC-07:00" {
		t.Fatal(z)
	}
	if z := drivers.POSIXZone("UTC", -(5*3600 + 1800)); z != "UTC+05:30" {
		t.Fatal(z)
	}
}
