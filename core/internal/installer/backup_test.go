package installer

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackupRestore(t *testing.T) {
	key := strings.Repeat("A", 43)
	open := func() *Service {
		s := &Service{}
		mustCall(t, s, MethodOpen, map[string]any{"dir": t.TempDir(), "key": key})
		return s
	}
	a := open()
	c := mustCall(t, a, MethodCustomerSave, map[string]any{"name": "Anh Trần Văn Nam"})
	mustCall(t, a, MethodDeviceSave, map[string]any{"id": "d1", "name": "Cổng", "link": "address", "vendor": "onvif", "host": "192.168.1.64", "user": "admin", "password": "secret-pass"})
	a.state.Key = strings.Repeat("B", 42) + "A"
	path := filepath.Join(t.TempDir(), "x.vnvrbak")

	if _, err := a.Call(MethodBackup, toJSON(map[string]any{"path": path, "password": "short"})); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short password: %v", err)
	}
	mustCall(t, a, MethodBackup, map[string]any{"path": path, "password": "long enough"})

	b := open()
	if _, err := b.Call(MethodInspectBackup, toJSON(map[string]any{"path": path, "password": "wrong password"})); !errors.Is(err, ErrBackupPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	// Looking into a backup needs no open store.
	mustCall(t, &Service{}, MethodInspectBackup, map[string]any{"path": path, "password": "long enough"})
	info := mustCall(t, b, MethodInspectBackup, map[string]any{"path": path, "password": "long enough"})
	if info["customers"].(float64) != 1 || info["devices"].(float64) != 1 {
		t.Fatalf("%v", info)
	}
	mustCall(t, b, MethodCustomerSave, map[string]any{"name": "Chị Hà"})
	mustCall(t, b, MethodRestoreBackup, map[string]any{"path": path, "password": "long enough", "mode": "merge"})
	mustCall(t, b, MethodRestoreBackup, map[string]any{"path": path, "password": "long enough", "mode": "merge"})
	if len(b.state.Customers) != 2 || len(b.state.Devices) != 1 || b.state.Key != a.state.Key {
		t.Fatalf("merge: %d %d", len(b.state.Customers), len(b.state.Devices))
	}
	mustCall(t, b, MethodRestoreBackup, map[string]any{"path": path, "password": "long enough", "mode": "replace"})
	if len(b.state.Customers) != 1 || b.state.Customers[0].ID != c["id"] || b.state.Devices[0].Password != "secret-pass" {
		t.Fatal("replace")
	}
}

// The handover key is never swapped or dropped without the caller saying so.
func TestRestoreKeyChoice(t *testing.T) {
	open := func(seed string) *Service {
		s := &Service{}
		mustCall(t, s, MethodOpen, map[string]any{"dir": t.TempDir(), "key": strings.Repeat("A", 43)})
		s.state.Key = seed
		return s
	}
	theirs, mine := strings.Repeat("B", 42)+"A", strings.Repeat("C", 42)+"A"
	path := filepath.Join(t.TempDir(), "x.vnvrbak")
	mustCall(t, open(theirs), MethodBackup, map[string]any{"path": path, "password": "long enough"})

	info := mustCall(t, open(mine), MethodInspectBackup, map[string]any{"path": path, "password": "long enough"})
	if info["fingerprint"] != keyCode(theirs) || info["currentFingerprint"] != keyCode(mine) || info["fingerprint"] == info["currentFingerprint"] {
		t.Fatalf("%v", info)
	}
	for _, c := range []struct{ phone, mode, key, want string }{
		{mine, "merge", "", mine},
		{mine, "merge", "backup", theirs},
		{mine, "replace", "", theirs},
		{mine, "replace", "phone", mine},
		{"", "merge", "phone", theirs},
	} {
		s := open(c.phone)
		mustCall(t, s, MethodRestoreBackup, map[string]any{"path": path, "password": "long enough", "mode": c.mode, "key": c.key})
		if s.state.Key != c.want {
			t.Errorf("%s %q on %q: wrong key kept", c.mode, c.key, c.phone)
		}
	}
}

func TestTrivialBackupPassword(t *testing.T) {
	for _, p := range []string{"12345678", "1234567890", "87654321", "11111111", "abababab", "12341234", "abcdefgh", "Password1", "password123", "qwertyuiop", "matkhau2026", "        "} {
		if !trivialPassword(p) {
			t.Errorf("accepted %q", p)
		}
	}
	for _, p := range []string{"long enough", "secret-pass-91", "nam0903123xyz", "Cổng sau màu xanh"} {
		if trivialPassword(p) {
			t.Errorf("refused %q", p)
		}
	}
}

// toJSON builds call parameters. Paths are never pasted into JSON text: the
// backslashes of a Windows path would have to be escaped.
func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func mustCall(t *testing.T, s *Service, method string, p any) map[string]any {
	t.Helper()
	out, err := s.Call(method, toJSON(p))
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err)
	}
	return m
}
