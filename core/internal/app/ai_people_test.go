package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

type fakeEmbedder struct{ e proto.Embedding }

func (f *fakeEmbedder) Embed(context.Context, []byte) (proto.Embedding, error) { return f.e, nil }

func good(v ...float32) proto.Embedding {
	return proto.Embedding{Model: face.ModelName, Faces: 1, Vector: v, Eyes: 60, Turn: 0.1, Sharp: 200, Light: 120, Portrait: []byte("jpeg")}
}

func TestPeople(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	if err := call(c, rpc.MethodAIPeopleList, struct{}{}, nil); err == nil {
		t.Error("without the feature the list must be refused")
	}
	fe := &fakeEmbedder{}
	e.app.SetPeople(&people.Store{DB: e.store.DB(), Vault: e.vault}, fe)

	var con, me people.Person
	if err := call(c, rpc.MethodAIPeopleAdd, rpc.AIPeopleAddParams{Name: "Con gái"}, &con); err == nil {
		t.Error("nobody agreed: must be refused")
	}
	for n, p := range map[string]*people.Person{"Con gái": &con, "Mẹ": &me} {
		if err := call(c, rpc.MethodAIPeopleAdd, rpc.AIPeopleAddParams{Name: n, Agreed: true}, p); err != nil {
			t.Fatal(err)
		}
	}
	add := func(id string, x proto.Embedding) rpc.AIFaceAddResult {
		t.Helper()
		fe.e = x
		var r rpc.AIFaceAddResult
		if err := call(c, rpc.MethodAIPeopleFaceAdd, rpc.AIFaceAddParams{PersonID: id, Data: []byte("picture")}, &r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for want, change := range map[string]func(*proto.Embedding){
		"no_face": func(x *proto.Embedding) { x.Faces = 0 }, "many_faces": func(x *proto.Embedding) { x.Faces = 2 },
		"small": func(x *proto.Embedding) { x.Eyes = 12 }, "turned": func(x *proto.Embedding) { x.Turn = 0.9 },
		"dark": func(x *proto.Embedding) { x.Light = 10 }, "bright": func(x *proto.Embedding) { x.Light = 240 },
		"blurred": func(x *proto.Embedding) { x.Sharp = 5 },
	} {
		x := good(1, 0)
		change(&x)
		if r := add(con.ID, x); r.Reason != want || r.Face != nil {
			t.Errorf("%s: %+v", want, r)
		}
	}
	if r := add(con.ID, good(1, 0)); r.Face == nil || r.Like != "" || r.Unlike {
		t.Errorf("first picture = %+v", r)
	}
	if r := add(me.ID, good(0.8, 0.6)); r.Face == nil || r.Like != "Con gái" {
		t.Errorf("somebody alike = %+v", r)
	}
	if r := add(con.ID, good(0, 1)); r.Face == nil || !r.Unlike {
		t.Errorf("another face for the same person = %+v", r)
	}
	if ps, rev := e.app.People(context.Background()); len(ps) != 2 || rev == 0 {
		t.Errorf("for the cameras: %d people, revision %d", len(ps), rev)
	}

	// Seen for sure, then somebody to confirm; learning adds the picture.
	now := time.Now()
	e.app.RecordPerson(d.ID, 1, proto.Message{Person: con.ID, Confidence: "sure", Score: 0.7, At: now, JPEG: []byte("j")})
	e.app.RecordPerson(d.ID, 1, proto.Message{Person: con.ID, Confidence: "maybe", Score: 0.45, At: now.Add(time.Minute), JPEG: []byte("j")})
	e.app.RecordPerson(d.ID, 1, proto.Message{Person: "removed", Confidence: "sure", At: now})
	var seen rpc.AIPeopleSeen
	if err := call(c, rpc.MethodAIPeopleSeen, rpc.AIPeopleSeenParams{Review: true}, &seen); err != nil || len(seen.Seen) != 1 || seen.Review != 1 {
		t.Fatalf("to confirm = %+v, %v", seen, err)
	}
	x := good(1, 0)
	x.Eyes = 18 // a camera's face: smaller than a portrait, still fine
	fe.e = x
	var r rpc.AIFaceAddResult
	if err := call(c, rpc.MethodAIPeopleReview, rpc.AIPeopleReviewParams{ID: seen.Seen[0].ID, Right: true, Learn: true}, &r); err != nil || r.Face == nil {
		t.Fatalf("confirm and learn = %+v, %v", r, err)
	}
	if err := call(c, rpc.MethodAIPeopleSeen, rpc.AIPeopleSeenParams{}, &seen); err != nil || len(seen.Seen) != 2 || seen.Review != 0 {
		t.Errorf("history = %+v, %v", seen, err)
	}
	// The event of that moment says who it was, also after the user's answer.
	ev, err := e.store.PutEvent(context.Background(), model.Event{DeviceID: d.ID, Channel: 1, Kind: model.EventPerson, Raw: "person", Source: model.SourceAI, Start: now.Add(20 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	var raised []store.Notice
	done := make(chan struct{}, 4)
	e.app.SetNotices(func(n store.Notice) { raised = append(raised, n); done <- struct{}{} })
	act := people.Actions{Notice: true, Message: true, Picture: true, GapMin: 30}
	if err := call(c, rpc.MethodAIPeopleActions, rpc.AIPeopleActionsParams{ID: con.ID, Actions: people.Actions{GapMin: 7}}, nil); err == nil {
		t.Error("a gap that is not offered must be refused")
	}
	if err := call(c, rpc.MethodAIPeopleActions, rpc.AIPeopleActionsParams{ID: con.ID, Actions: act}, nil); err != nil {
		t.Fatal(err)
	}
	for i := range 3 { // three times within the gap: told once
		e.app.RecordPerson(d.ID, 1, proto.Message{Person: con.ID, Confidence: "sure", Score: 0.7, At: now.Add(20*time.Minute + time.Duration(i)*time.Second), JPEG: []byte("j")})
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no notice")
	}
	if len(raised) != 1 || raised[0].Params["name"] != "Con gái" || raised[0].Kind != "person.seen" {
		t.Errorf("notices = %+v", raised)
	}
	var el rpc.EventsListResult
	if err := call(c, rpc.MethodEventsList, rpc.EventsListParams{From: now, To: now.Add(time.Hour)}, &el); err != nil || len(el.Events) != 1 || len(el.Events[0].People) != 1 || el.Events[0].People[0].Name != "Con gái" || el.Events[0].ID != ev.ID {
		t.Fatalf("events = %+v, %v", el, err)
	}
	var sent rpc.AIPeopleActionsTestResult
	if err := call(c, rpc.MethodAIPeopleActionsTest, rpc.AIPeopleActionsParams{ID: con.ID, Actions: act}, &sent); err != nil || len(sent.Sent) != 0 {
		t.Errorf("test with nothing set up = %+v, %v", sent, err)
	}

	// Not recognised: told why, and the user can say who it was.
	pass := proto.Message{Type: proto.TypePasser, Person: con.ID, Score: 0.35, At: now, JPEG: []byte("j"), FaceLooks: 9, FaceFound: 4, FaceEyes: 19, FaceTurn: 0.3}
	e.app.RecordPerson(d.ID, 1, pass)
	old := pass
	old.At = now.Add(-time.Hour)
	e.app.RecordPerson(d.ID, 1, old)
	var rec rpc.AIPeopleRecent
	if err := call(c, rpc.MethodAIPeopleRecent, struct{}{}, &rec); err != nil || len(rec.Recent) != 1 || rec.Recent[0].Why != "near" || rec.Recent[0].LikeID != con.ID {
		t.Fatalf("recent = %+v, %v: want one, a little like her", rec, err)
	}
	if err := call(c, rpc.MethodAIPeopleLearn, rpc.AIPeopleLearnParams{ID: rec.Recent[0].ID, PersonID: me.ID}, &r); err != nil || r.Face == nil {
		t.Fatalf("learn = %+v, %v", r, err)
	}
	if err := call(c, rpc.MethodAIPeopleRecent, struct{}{}, &rec); err != nil || len(rec.Recent) != 0 {
		t.Errorf("after learning = %+v, %v", rec, err)
	}
	if err := call(c, rpc.MethodAIPeopleSeen, rpc.AIPeopleSeenParams{PersonID: me.ID}, &seen); err != nil || len(seen.Seen) != 1 || seen.Seen[0].Status != people.Right {
		t.Errorf("learning also writes the visit down: %+v, %v", seen, err)
	}
	if err := call(c, rpc.MethodAIPeopleRemove, rpc.AIPersonParams{ID: con.ID}, nil); err != nil {
		t.Fatal(err)
	}
	var l rpc.AIPeopleList
	if err := call(c, rpc.MethodAIPeopleList, struct{}{}, &l); err != nil || len(l.People) != 1 || l.People[0].Name != "Mẹ" {
		t.Errorf("after removing = %+v, %v", l, err)
	}
}
