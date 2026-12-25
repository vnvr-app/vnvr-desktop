package vnvrmobile

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestFieldCheckAndDiagnose(t *testing.T) {
	host, port, _ := fakeHik(t)
	rtspPort := fakeRTSP(t)
	d, _ := newDirect(t)
	login := map[string]any{"link": "address", "vendor": "hikvision", "host": host, "port": port, "rtspPort": rtspPort,
		"user": camUser, "password": camPass, "offsetSec": 7 * 3600}

	out, err := d.Call(methodCheck, addJSON(login))
	if err != nil {
		t.Fatal(err)
	}
	var c checkResult
	if err := json.Unmarshal([]byte(out), &c); err != nil || !c.Reachable || c.Channels != 1 || c.Online != 1 || c.Searched != 1 {
		t.Fatalf("check: %v %s", err, out)
	}

	out, err = d.Call(methodDiagnose, addJSON(login))
	if err != nil {
		t.Fatal(err)
	}
	var diag diagResult
	if err := json.Unmarshal([]byte(out), &diag); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range diag.Steps {
		got[s.ID] = s.Status
	}
	if len(got) != 11 || got["login"] != stepOK || got["reach"] != stepOK || got["channels"] != stepOK {
		t.Fatalf("diagnose: %s", out)
	}
	for _, secret := range []string{camPass, camUser, host} {
		if strings.Contains(out, secret) {
			t.Fatalf("%q in the diagnostics: %s", secret, out)
		}
	}
	// Nothing is added to the app's devices.
	if d.List() != `{"devices":[]}` {
		t.Fatalf("list: %s", d.List())
	}

	login["password"] = "wrong-password"
	out, err = d.Call(methodCheck, addJSON(login))
	if err != nil || !strings.Contains(out, `"code":"device_auth"`) || strings.Contains(out, "wrong-password") {
		t.Fatalf("wrong password: %v %s", err, out)
	}
	out, err = d.Call(methodDiagnose, addJSON(login))
	if err != nil || !strings.Contains(out, `{"id":"login","status":"fail","data":{"code":"device_auth"}}`) {
		t.Fatalf("wrong password: %v %s", err, out)
	}
}

func TestNetTools(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	out, err := Installer(methodPing, addJSON(map[string]any{"host": "127.0.0.1", "ports": []int{port}}))
	if err != nil || !strings.Contains(out, `"received":4`) {
		t.Fatalf("ping: %v %s", err, out)
	}
	out, err = Installer(methodPorts, addJSON(map[string]any{"host": "127.0.0.1", "ports": []int{port}}))
	if err != nil || !strings.Contains(out, `"open":true`) {
		t.Fatalf("ports: %v %s", err, out)
	}
	if _, err := Installer(methodPing, `{"host":"a b"}`); err == nil {
		t.Fatal("bad host accepted")
	}
}
