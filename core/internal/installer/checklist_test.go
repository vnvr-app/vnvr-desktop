package installer

import (
	"slices"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
)

func TestChecklists(t *testing.T) {
	s := &Service{}
	open := toJSON(map[string]any{"dir": t.TempDir(), "key": proto.B64(make([]byte, 32))})
	call := func(method, params string) error {
		_, err := s.Call(method, params)
		return err
	}
	if err := call(MethodOpen, open); err != nil {
		t.Fatal(err)
	}
	if err := call(MethodListSave, `{"name":"Shop","items":[" Cable "," ","Cable","Power"]}`); err != nil {
		t.Fatal(err)
	}
	if err := call(MethodListSave, `{"name":"Home","items":["Night"]}`); err != nil {
		t.Fatal(err)
	}
	first := s.state.Checklists[0]
	if !slices.Equal(first.Items, []string{"Cable", "Power"}) {
		t.Fatalf("items = %q", first.Items)
	}
	if err := call(MethodListSave, `{"id":"`+first.ID+`","name":"Shop 2","items":["Disk"]}`); err != nil {
		t.Fatal(err)
	}
	if got := s.snapshot().Checklists; len(got) != 2 || got[1].Name != "Shop 2" {
		t.Fatalf("the list saved last goes last: %+v", got)
	}
	for _, bad := range []string{`{"name":"","items":["a"]}`, `{"name":"x","items":[" "]}`, `{"id":"nope","name":"x","items":["a"]}`} {
		if call(MethodListSave, bad) == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if err := call(MethodListDel, `{"id":"`+first.ID+`"}`); err != nil || len(s.state.Checklists) != 1 {
		t.Fatalf("delete: %v", err)
	}
}
