package hikvision_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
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
<searchMatchItem><timeSpan><startTime>2026-12-17T03:00:00Z</startTime><endTime>2026-12-17T03:05:00Z</endTime></timeSpan><metadataMatches><metadataDescriptor>recordType.meta.std-cgi.com/motion</metadataDescriptor></metadataMatches></searchMatchItem>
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

// strictRecorder refuses a search that is not written as in the ISAPI guide.
type strictRecorder struct {
	searches int
	refuse   bool // whatever the form
}

func (s *strictRecorder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml")
	if r.URL.Path == "/ISAPI/System/time" {
		_, _ = io.WriteString(w, `<Time><localTime>2026-12-17T18:00:00+07:00</localTime></Time>`)
		return
	}
	s.searches++
	b, _ := io.ReadAll(r.Body)
	guide := regexp.MustCompile(`xmlns="http://www\.isapi\.org/ver20/XMLSchema"><searchID>\{[0-9A-F]{8}(-[0-9A-F]{4}){3}-[0-9A-F]{12}\}</searchID><trackIDList><trackID>101</trackID></trackIDList>`)
	if s.refuse || !guide.Match(b) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `<ResponseStatus><statusCode>6</statusCode><statusString>Invalid Content</statusString><subStatusCode>badXmlContent</subStatusCode></ResponseStatus>`)
		return
	}
	status := "OK"
	if s.searches == 2 {
		status = "MORE" // the next page keeps the form that worked
	}
	_, _ = io.WriteString(w, `<CMSearchResult><responseStatusStrg>`+status+`</responseStatusStrg><matchList><searchMatchItem><timeSpan><startTime>2026-12-17T00:00:00Z</startTime><endTime>2026-12-17T01:00:00Z</endTime></timeSpan></searchMatchItem></matchList></CMSearchResult>`)
}

func TestRecordingsOfAStrictRecorder(t *testing.T) {
	from := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	rec := &strictRecorder{}
	tg := serve(t, &authtest.Handler{User: user, Pass: pass, Next: rec})
	got, err := hikvision.Driver{}.Recordings(context.Background(), tg, 1, from, from.Add(24*time.Hour))
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if rec.searches != 3 {
		t.Fatalf("%d searches, want 3: refused, first page, second page", rec.searches)
	}

	rec = &strictRecorder{refuse: true}
	tg = serve(t, &authtest.Handler{User: user, Pass: pass, Next: rec})
	_, err = hikvision.Driver{}.Recordings(context.Background(), tg, 1, from, from.Add(24*time.Hour))
	if err == nil || !strings.Contains(err.Error(), "400, badXmlContent") || rec.searches != 2 {
		t.Fatalf("after %d searches: %v", rec.searches, err)
	}
}
