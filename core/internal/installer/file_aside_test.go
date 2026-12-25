package installer

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSetAside(t *testing.T) {
	dir := t.TempDir()
	mine, lost := strings.Repeat("A", 43), strings.Repeat("B", 42)+"A"
	s := &Service{}
	open := func(key string) map[string]any { return map[string]any{"dir": dir, "key": key} }
	mustCall(t, s, MethodOpen, open(lost))
	mustCall(t, s, MethodCustomerSave, map[string]any{"name": "Nam"})
	mustCall(t, s, MethodCustomerSave, map[string]any{"name": "Ha"})

	if _, err := s.Call(MethodSetAside, `{"dir":"`+dir+`","key":"`+lost+`"}`); err == nil {
		t.Fatal("a readable store was set aside")
	}
	if _, err := s.Call(MethodOpen, `{"dir":"`+dir+`","key":"`+mine+`"}`); err == nil {
		t.Fatal("opened with the wrong key")
	}
	mustCall(t, s, MethodSetAside, open(mine))
	if len(s.state.Customers) != 0 {
		t.Fatal("not empty")
	}
	aside, _ := filepath.Glob(filepath.Join(dir, "*.unreadable-*"))
	if len(aside) != 2 {
		t.Fatalf("kept %v", aside)
	}
	mustCall(t, s, MethodCustomerSave, map[string]any{"name": "New"})
}
