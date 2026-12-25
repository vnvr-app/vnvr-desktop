package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/installer"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

func siteApp(t *testing.T) *App {
	t.Helper()
	v, err := vault.OpenFileVault(vault.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return &App{d: Deps{Vault: v, SiteDir: t.TempDir(), MediaDir: t.TempDir()}}
}

// siteRun calls a handler and decodes its answer, which never holds the camera
// password.
func siteRun(t *testing.T, h func(context.Context, *rpc.Session, json.RawMessage) (any, error), params any) (map[string]any, error) {
	t.Helper()
	raw, _ := json.Marshal(params)
	out, err := h(context.Background(), nil, raw)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "hunter22") {
		t.Fatalf("answered the password: %s", b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m, nil
}

// siteFill adds a customer, a project and one camera; it returns the project.
func siteFill(t *testing.T, a *App) string {
	t.Helper()
	save := func(method, params string) map[string]any {
		out, err := a.siteCall(method, json.RawMessage(params))
		if err != nil {
			t.Fatal(err)
		}
		return out.(map[string]any)
	}
	cust := save(installer.MethodCustomerSave, `{"name":"Anh Nam"}`)["id"].(string)
	project := save(installer.MethodProjectSave, `{"name":"Nhà anh Nam","customerId":"`+cust+`"}`)["id"].(string)
	save(installer.MethodDeviceSave, `{"projectId":"`+project+`","name":"Cổng","link":"address","vendor":"onvif","host":"192.0.2.10","user":"admin","password":"hunter22"}`)
	return project
}

func TestSitePackageOpensWithReceiveCode(t *testing.T) {
	a := siteApp(t)
	project := siteFill(t, a)

	// The customer's side: a receive code made on their device.
	var customer installer.Service
	code, err := customer.Call(installer.MethodReceiveCode, `{"deviceName":"Customer phone"}`)
	if err != nil {
		t.Fatal(err)
	}
	var receive struct{ Link, Secret, Fingerprint string }
	if err := json.Unmarshal([]byte(code), &receive); err != nil {
		t.Fatal(err)
	}

	params, _ := json.Marshal(map[string]any{
		"projectIds": []string{project}, "receiveLink": receive.Link, "receiverFingerprint": receive.Fingerprint,
		"withPassword": true, "installer": map[string]string{"name": "Thợ Tú"},
	})
	built, err := a.siteCall(installer.MethodBuild, params)
	if err != nil {
		t.Fatal(err)
	}
	packet := built.(map[string]any)["packet"].(string)

	open, _ := json.Marshal(map[string]string{"packet": packet, "secret": receive.Secret})
	opened, err := customer.Call(installer.MethodHandoverOpen, string(open))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(opened, `"password":"hunter22"`) || !strings.Contains(opened, "Nhà anh Nam") {
		t.Fatalf("opened: %s", opened)
	}

	saved, err := siteRun(t, a.siteSaveFile, map[string]string{"name": "../Anh: Nam", "packet": packet})
	if err != nil {
		t.Fatal(err)
	}
	path := saved["path"].(string)
	if filepath.Dir(path) != filepath.Join(a.d.MediaDir, siteFolder) || filepath.Base(path) != "Anh Nam.vnvrh" {
		t.Fatalf("saved at %s", path)
	}
	if b, _ := os.ReadFile(path); string(b) != packet {
		t.Fatal("file differs from the package")
	}
	again, _ := siteRun(t, a.siteSaveFile, map[string]string{"name": "Anh Nam", "packet": packet})
	if again["path"] == path {
		t.Fatal("replaced the first file")
	}
	if _, err := siteRun(t, a.siteSaveFile, map[string]string{"name": "x", "packet": "not a package"}); err == nil {
		t.Fatal("wrote something that is not a package")
	}
}

func TestSiteBackupMovesTheBook(t *testing.T) {
	const password = "cổng nhà Nam 27"
	a := siteApp(t)
	siteFill(t, a)

	if _, err := siteRun(t, a.siteBackup, map[string]string{"password": "12345678"}); err == nil {
		t.Fatal("took a trivial password")
	}
	if es, _ := os.ReadDir(filepath.Join(a.d.MediaDir, siteFolder)); len(es) != 0 {
		t.Fatalf("a refused backup left a file: %v", es)
	}
	made, err := siteRun(t, a.siteBackup, map[string]string{"password": password})
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(made["path"].(string))
	if err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(file)

	b := siteApp(t)
	info, err := siteRun(t, b.siteInspectBackup, map[string]string{"data": data, "password": password})
	if err != nil || info["projects"] != 1.0 || info["devices"] != 1.0 {
		t.Fatalf("inspect: %v %v", info, err)
	}
	if _, err := siteRun(t, b.siteInspectBackup, map[string]string{"data": data, "password": "wrong password"}); err == nil || !strings.Contains(err.Error(), installer.ErrBackupPassword.Error()) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := siteRun(t, b.siteRestore, map[string]string{"data": data, "password": password, "mode": "merge"}); err != nil {
		t.Fatal(err)
	}
	snap, err := b.siteCall(installer.MethodSnapshot, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := json.Marshal(snap)
	if !strings.Contains(string(s), "Nhà anh Nam") || !strings.Contains(string(s), `"hasPassword":true`) {
		t.Fatalf("restored: %s", s)
	}
	if left, _ := filepath.Glob(filepath.Join(b.d.SiteDir, ".upload-*")); len(left) != 0 {
		t.Fatalf("upload left behind: %v", left)
	}
}
