package diag

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

func TestPathPattern(t *testing.T) {
	for in, want := range map[string]string{
		"/ISAPI/Streaming/channels/101/picture":                                         "/ISAPI/Streaming/channels/101/picture",
		"/cgi-bin/magicBox.cgi?action=getSystemInfo":                                    "/cgi-bin/magicBox.cgi?action=getSystemInfo",
		"rtsp://u:p@10.0.0.2:554/cam/realmonitor?channel=1&subtype=0":                   "/cam/realmonitor?channel=1&subtype=0",
		"rtsp://10.0.0.2:554/user=bob_password=zzCanary_channel=1_stream=0.sdp":         "/user=*_password=*_channel=1_stream=0.sdp",
		"rtsp://10.0.0.2/user=bob&password=zzCanary&channel=1&stream=0.sdp?real_stream": "/user=*&password=*&channel=1&stream=0.sdp?real_stream",
		"rtsp://10.0.0.2/live?user=bob&password=a_channel=zzCanary":                     "/live?user=*&password=*",
		"rtsp://10.0.0.2/NhaAnNam/stream1?x=zzCanary":                                   "/*/stream1?*",
		"rtsp://10.0.0.2:554": "/",
	} {
		if got := PathPattern(in); got != want {
			t.Errorf("PathPattern(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOffered(t *testing.T) {
	got := Offered([]string{`Digest realm="basic zzCanary", nonce="n", qop="auth", algorithm=SHA-256`, `Digest realm="r", nonce="n", Basic realm="r"`})
	want := []string{"Digest SHA-256 qop=auth", "Digest", "Basic"}
	if !slices.Equal(got, want) {
		t.Errorf("Offered = %q", got)
	}
}

func TestSanitizeSDP(t *testing.T) {
	in := "v=0\r\no=- 1 1 IN IP4 10.1.2.3\r\ns=zzCanary\r\nc=IN IP4 10.1.2.3\r\na=control:rtsp://10.1.2.3/zzCanary/trackID=1\r\n" +
		"m=video 0 RTP/AVP 96\r\na=rtpmap:96 H265/90000\r\na=fmtp:96 profile-id=1;sprop-vps=zzCanary\r\na=Media_header:zzCanary\r\n"
	got := strings.Join(SanitizeSDP(in), "\n")
	for _, bad := range []string{"zzCanary", "10.1.2.3", "sprop"} {
		if strings.Contains(got, bad) {
			t.Errorf("SDP keeps %q: %s", bad, got)
		}
	}
	for _, keep := range []string{"m=video 0 RTP/AVP 96", "H265/90000", "profile-id=1"} {
		if !strings.Contains(got, keep) {
			t.Errorf("SDP lost %q: %s", keep, got)
		}
	}
}

func TestCodes(t *testing.T) {
	isapi := Codes([]byte(`<ResponseStatus><statusCode>4</statusCode><statusString>Invalid Operation</statusString><subStatusCode>notSupport</subStatusCode></ResponseStatus>`))
	soap := Codes([]byte(`<s:Body><s:Fault><s:Code><s:Value>s:Sender</s:Value><s:Subcode><s:Value>ter:NotAuthorized</s:Value></s:Subcode></s:Code><s:Reason><s:Text>user zzCanary</s:Text></s:Reason></s:Fault></s:Body>`))
	dahua := Codes([]byte("Error\r\nErrorID=268959743, Detail=zzCanary"))
	got := fmt.Sprint(isapi, soap, dahua)
	for _, keep := range []string{"notSupport", "ter:NotAuthorized", "ErrorID 268959743"} {
		if !strings.Contains(got, keep) {
			t.Errorf("lost %q: %s", keep, got)
		}
	}
	if strings.Contains(got, "zzCanary") {
		t.Errorf("free text kept: %s", got)
	}
}

func TestClass(t *testing.T) {
	err := fmt.Errorf("%w: dial tcp 10.0.0.2:80: connection refused", drivers.ErrUnreachable)
	if got := Class(err); got != "not reachable: connection refused" {
		t.Error(got)
	}
	if got := Class(errors.New("boom zzCanary")); got != "other error" {
		t.Error(got)
	}
}

func TestScrub(t *testing.T) {
	var s Scrubber
	s.Hide("Canary Pass#1", "[password]")
	s.Hide("DS-SERIAL123", SerialHash("DS-SERIAL123"))
	in := "Canary Pass#1 canary%20pass%231 ds-serial123 rtsp://cam.example.com:554/x 192.168.1.64 fe80::1%en0 2001:db8::7 " +
		"44:19:B6:aa:bb:cc 4419b6aabbcc nha.ddns.net a@b.vn http://office-nvr/x"
	got := s.Scrub(in)
	for _, bad := range []string{"anary", "SERIAL", "serial123", "example", "192.168", "fe80", "db8", "aa:bb", "aabbcc", "ddns", "@b", "office"} {
		if strings.Contains(got, bad) {
			t.Errorf("kept %q in %q", bad, got)
		}
	}
	keep := "V5.5.0 build 200101 MAC 44:19:b6 2026-12-24T10:00:05Z magicBox.cgi stream=0.sdp 2560x1440"
	if got := s.Scrub(keep); got != keep {
		t.Errorf("damaged: %q", got)
	}
}

func TestScrubKeepsDeviceVersions(t *testing.T) {
	var s Scrubber
	got := s.Scrub("Firmware: 1.0.0.5 build 3\nHardware: 2.1.0.0\nhost 1.0.0.5")
	if got != "Firmware: 1.0.0.5 build 3\nHardware: 2.1.0.0\nhost [ip]" {
		t.Fatalf("got %q", got)
	}
}
