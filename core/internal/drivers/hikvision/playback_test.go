package hikvision_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/hikvision"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth/authtest"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

func TestHikvisionRecordings(t *testing.T) {
	xmlReply := func(s string) authtest.Reply {
		return authtest.Reply{ContentType: "application/xml", Body: []byte(s)}
	}
	rec := &bodyRecorder{next: authtest.Files{
		"GET /ISAPI/System/time": xmlReply(`<Time><timeMode>NTP</timeMode><localTime>2026-12-17T18:00:00+07:00</localTime></Time>`),
		"POST /ISAPI/ContentMgmt/search": xmlReply(`<CMSearchResult><responseStatusStrg>OK</responseStatusStrg><numOfMatches>3</numOfMatches><matchList>
<searchMatchItem><timeSpan><startTime>2026-12-17T00:00:00Z</startTime><endTime>2026-12-17T01:00:00Z</endTime></timeSpan><mediaSegmentDescriptor><metadataDescriptor>recordType.meta.std-cgi.com/timing</metadataDescriptor></mediaSegmentDescriptor></searchMatchItem>
<searchMatchItem><timeSpan><startTime>2026-12-17T01:00:01Z</startTime><endTime>2026-12-17T02:00:00Z</endTime></timeSpan><mediaSegmentDescriptor><metadataDescriptor>recordType.meta.std-cgi.com/timing</metadataDescriptor></mediaSegmentDescriptor></searchMatchItem>
<searchMatchItem><timeSpan><startTime>2026-12-17T03:00:00Z</startTime><endTime>2026-12-17T03:05:00Z</endTime></timeSpan><mediaSegmentDescriptor><metadataDescriptor>recordType.meta.std-cgi.com/motion</metadataDescriptor></mediaSegmentDescriptor></searchMatchItem>
</matchList></CMSearchResult>`),
	}}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: rec})
	d := hikvision.Driver{}
	from := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC) // 00:00 at +07:00
	got, err := d.Recordings(context.Background(), tg, 2, from, from.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Start.Equal(from) || !got[0].End.Equal(from.Add(2*time.Hour)) || got[0].Event || !got[1].Event {
		t.Fatalf("got %+v", got)
	}
	var search string
	for _, r := range rec.reqs {
		if strings.HasPrefix(r, "POST") {
			search = r
		}
	}
	// Device wall clock with Z, track 201 for channel 2.
	if !strings.Contains(search, "<trackID>201</trackID>") || !strings.Contains(search, "<startTime>2026-12-17T00:00:00Z</startTime>") {
		t.Fatalf("search %s", search)
	}

	src, err := d.PlaybackSource(context.Background(), tg, 2, from.Add(3*time.Hour), model.StreamSub)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(src)
	if u.Path != "/Streaming/tracks/201" || !strings.HasPrefix(u.RawQuery, "starttime=20261217T030000Z&endtime=") {
		t.Fatalf("source path %s query %s", u.Path, u.RawQuery)
	}
}
