package mdns

import (
	"net"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

var hubSvc = Service{ID: "gr2q7gf5lh6pzfdn", Name: "Nhà Tôi", Port: 41234, Headscale: true,
	IPs: []net.IP{net.IPv4(192, 168, 1, 10)}}

func TestQueryAnswerParse(t *testing.T) {
	q, err := Query(0x1234)
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{50000, Port} {
		r, ok, err := Answer(q, port, hubSvc)
		if err != nil || !ok {
			t.Fatalf("port %d: answer %v %v", port, ok, err)
		}
		if r.Unicast != (port != Port) {
			t.Fatalf("port %d: unicast %v", port, r.Unicast)
		}
		var p dnsmessage.Parser
		h, _ := p.Start(r.Msg)
		if port != Port && h.ID != 0x1234 {
			t.Fatalf("legacy answer id %x", h.ID)
		}
		got, err := Parse(r.Msg)
		if err != nil || len(got) != 1 {
			t.Fatalf("port %d: parse %v %+v", port, err, got)
		}
		f := got[0]
		if f.ID != hubSvc.ID || f.Name != "Nhà Tôi" || f.Port != 41234 || !f.Headscale ||
			len(f.IPs) != 1 || !f.IPs[0].Equal(hubSvc.IPs[0]) {
			t.Fatalf("port %d: %+v", port, f)
		}
	}
}

func TestAnswerIgnoresOtherQuestions(t *testing.T) {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	_ = b.StartQuestions()
	_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName("_http._tcp.local."), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET})
	q, _ := b.Finish()
	if _, ok, err := Answer(q, Port, hubSvc); ok || err != nil {
		t.Fatalf("answered %v %v", ok, err)
	}
	// Responses are never answered.
	a, _ := Announcement(hubSvc, false)
	if _, ok, _ := Answer(a, Port, hubSvc); ok {
		t.Fatal("answered a response")
	}
}

func TestAnnouncementAndGoodbye(t *testing.T) {
	a, err := Announcement(hubSvc, false)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Parse(a); err != nil || len(got) != 1 || got[0].ID != hubSvc.ID {
		t.Fatalf("announcement: %v %+v", err, got)
	}
	g, err := Announcement(hubSvc, true)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Parse(g); err != nil || len(got) != 0 {
		t.Fatalf("goodbye listed: %v %+v", err, got)
	}
}

func TestInstance(t *testing.T) {
	if got := Instance("a.b\\c", "abcdefgh"); got != "a b c (abcdef)" {
		t.Fatalf("%q", got)
	}
	long := strings.Repeat("ồ", 40)
	got := Instance(long, "abcdefgh")
	if len(got) > 63 || !strings.HasSuffix(got, " (abcdef)") {
		t.Fatalf("%q (%d)", got, len(got))
	}
	if got := Instance("  ", "abcdefgh"); got != "VNVR Hub (abcdef)" {
		t.Fatalf("%q", got)
	}
}
