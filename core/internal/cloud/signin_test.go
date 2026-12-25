package cloud

import "testing"

func TestSignInPage(t *testing.T) {
	const api = "https://api.vnvr.app"
	for raw, want := range map[string]bool{
		"https://api.vnvr.app/login?id=a":          true,
		"https://account.vnvr.app/login?id=a":      true,
		"https://account.vnvr.app.evil.io/login?a": false,
		"https://account.evil.io/login?id=a":       false,
		"http://account.vnvr.app/login?id=a":       false,
	} {
		if got := signInPage(api, raw); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}
