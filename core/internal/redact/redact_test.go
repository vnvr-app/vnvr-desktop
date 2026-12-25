package redact

import (
	"strings"
	"testing"
)

func TestSecrets(t *testing.T) {
	for _, in := range []string{
		"rtsp://admin:Canary9@10.0.0.2:554/stream",
		"http://10.0.0.2/snap.cgi?user=admin&password=Canary9&channel=1",
		"rtsp://10.0.0.2:554/user=admin&password=Canary9&channel=1&stream=0.sdp?real_stream",
		"rtsp://10.0.0.2:554/user=admin_password=Canary9_channel=1_stream=0.sdp",
		`[streams] error="dial rtsp://10.0.0.2/x?pwd=Canary9" stream=d1`,
		"GET /tmpfs/auto.jpg?usr=admin&pwd=Canary9",
		"/cgi-bin/x.cgi?loginuse=admin&loginpas=Canary9",
		"password=Canary9",
		"Authorization: Basic Canary9",
		`Digest username="a", nonce="Canary9", response="Canary9"`,
	} {
		if out := Secrets(in); strings.Contains(out, "Canary9") {
			t.Errorf("Secrets(%q) = %q", in, out)
		}
	}
	for _, keep := range []string{"bypass=true", "channel=1&stream=0", "compass=3", "password="} {
		if out := Secrets(keep); out != keep {
			t.Errorf("Secrets(%q) = %q", keep, out)
		}
	}
}
