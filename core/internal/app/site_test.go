package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

func TestSiteNeverAnswersPasswordsAndKeepsThem(t *testing.T) {
	v, err := vault.OpenFileVault(vault.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	newApp := func() *App { return &App{d: Deps{Vault: v, SiteDir: dir}} }
	a := newApp()
	call := func(method, params string) string {
		t.Helper()
		out, err := a.siteCall(method, json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(out)
		if strings.Contains(string(b), "hunter22") {
			t.Fatalf("%s answered the password: %s", method, b)
		}
		return string(b)
	}
	const dev = `"name":"Gate","link":"address","vendor":"onvif","host":"192.0.2.10","user":"admin"`
	out := call(installer.MethodDeviceSave, `{`+dev+`,"password":"hunter22"}`)
	var saved struct {
		Device struct {
			ID string `json:"id"`
		} `json:"device"`
	}
	if err := json.Unmarshal([]byte(out), &saved); err != nil {
		t.Fatal(err)
	}
	call(installer.MethodDeviceSave, `{"id":"`+saved.Device.ID+`",`+dev+`,"hasPassword":true}`)
	// Another host or user never gets the stored password, however the key is spelled.
	for _, c := range [][2]string{
		{`"host":"192.0.2.10"`, `"host":"192.0.2.99"`},
		{`"host":"192.0.2.10"`, `"Host":"192.0.2.99"`},
		{`"host":"192.0.2.10"`, `"host":"192.0.2.10","port":8080`},
		{`"user":"admin"`, `"user":"other"`},
	} {
		moved := `{"id":"` + saved.Device.ID + `",` + strings.Replace(dev, c[0], c[1], 1) + `,"force":true}`
		if _, err := a.siteCall(installer.MethodDeviceSave, json.RawMessage(moved)); err == nil {
			t.Fatalf("%s kept the password", c[1])
		}
	}
	a = newApp() // the key comes back from the vault
	if got := call(installer.MethodSnapshot, ""); !strings.Contains(got, `"hasPassword":true`) {
		t.Fatalf("password lost: %s", got)
	}
	got := call(installer.MethodDeviceSave, `{"clearPassword":true,"id":"`+saved.Device.ID+`",`+dev+`}`)
	if !strings.Contains(got, `"hasPassword":false`) {
		t.Fatalf("password not cleared: %s", got)
	}
}

func TestSiteIsNotRemote(t *testing.T) {
	for m := range proto.RemoteMethods {
		if strings.HasPrefix(m, sitePrefix) {
			t.Fatalf("%s is open to paired devices", m)
		}
	}
}
