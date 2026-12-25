package installer

import (
	"strings"
	"testing"
)

func TestPricesAndDocuments(t *testing.T) {
	e := newEnv(t)
	s := e.s
	call := func(method, params string, out any) { t.Helper(); e.ok(method, params, out) }
	var price Price
	call(MethodPriceSave, `{"name":"Cat6","unit":"m","price":15000}`, &price)
	var c Customer
	call(MethodCustomerSave, `{"name":"A"}`, &c)
	var p Project
	call(MethodProjectSave, `{"customerId":"`+c.ID+`","name":"Home"}`, &p)

	var quote Document
	call(MethodDocSave, `{"projectId":"`+p.ID+`","kind":"quote","data":{"total":1}}`, &quote)
	for range maxCheckRuns + 3 {
		call(MethodDocSave, `{"projectId":"`+p.ID+`","kind":"check","data":{}}`, nil)
	}
	var list docList
	call(MethodDocList, `{"projectId":"`+p.ID+`"}`, &list)
	if len(list.Documents) != maxCheckRuns+1 {
		t.Fatalf("documents: %d", len(list.Documents))
	}
	for _, bad := range []string{`{"projectId":"` + p.ID + `","kind":"other","data":{}}`, `{"projectId":"nope","kind":"quote","data":{}}`,
		`{"projectId":"` + p.ID + `","kind":"quote","data":"x"}`, `{"projectId":"` + p.ID + `","kind":"quote","data":{"a":"` + strings.Repeat("x", maxDocData) + `"}}`} {
		if _, err := s.Call(MethodDocSave, bad); err == nil {
			t.Fatalf("accepted: %.80s", bad)
		}
	}
	call(MethodProjectDel, `{"id":"`+p.ID+`"}`, nil)
	call(MethodDocList, `{"projectId":"`+p.ID+`"}`, &list)
	if len(list.Documents) != 0 {
		t.Fatalf("documents kept: %d", len(list.Documents))
	}
}
