package web

import (
	"encoding/json"
	"testing"
)

// Handlers that ask for the password must be ones it can be typed for.
func TestScenariosCanBeConfirmed(t *testing.T) {
	for _, m := range []string{"flows.save", "flows.turn", "flows.run", "flows.send", "python.agree", "python.install", "python.try", "python.repo"} {
		if !confirmable(m) {
			t.Error(m)
		}
	}
}

// A browser elsewhere may connect a storage with a key, never one that is
// signed in to with a browser on the computer itself.
func TestStoragesFromTheBrowser(t *testing.T) {
	for _, kind := range []string{"google-drive", "onedrive", "dropbox"} {
		if checkPaths(nil, "backup.connect", json.RawMessage(`{"kind":"`+kind+`"}`)) == nil {
			t.Errorf("%s can be connected from a browser", kind)
		}
	}
	for _, kind := range []string{"s3", "webdav"} {
		if err := checkPaths(nil, "backup.connect", json.RawMessage(`{"kind":"`+kind+`","url":"https://x.example"}`)); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}
