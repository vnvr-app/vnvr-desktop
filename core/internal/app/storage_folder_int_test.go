package app

import (
	"encoding/json"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/fakes"
	"github.com/vnvr-app/vnvr-desktop/core/internal/recorder"
)

// A login is only ever offered to the server it was given for.
func TestPicturesLoginServer(t *testing.T) {
	v := fakes.NewMemVault()
	b, _ := json.Marshal(folderLogin{Dir: `\\NAS\cam`, Login: recorder.Login{Username: "u", Password: "p"}})
	_ = v.Put(PicturesLoginKey, b)
	get := PicturesLogin(v)
	if l := get(`\\nas\other\x`); l == nil || l.Username != "u" || l.Password != "p" {
		t.Fatalf("%+v", l)
	}
	for _, d := range []string{`\\nas2\cam`, `D:\x`, "/mnt/nas", `\\`} {
		if get(d) != nil {
			t.Fatalf("offered to %s", d)
		}
	}
}
