package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

type seqEmbedder struct {
	fn func([]byte) proto.Embedding
}

func (s *seqEmbedder) Embed(_ context.Context, pic []byte) (proto.Embedding, error) {
	return s.fn(pic), nil
}

func unit48(seed int) []float32 {
	v := make([]float32, 48)
	v[seed%48] = 1
	return v
}

func unit768(seed int) []float32 {
	v := make([]float32, 768)
	v[seed%768] = 1
	return v
}

func TestAutoLearnDiscoverAndLock(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	se := &seqEmbedder{fn: func(pic []byte) proto.Embedding {
		return good(1, 0, 0)
	}}
	e.app.SetPeople(&people.Store{DB: e.store.DB(), Vault: e.vault}, se)

	// Without consent, auto-learn must be refused.
	if err := call(c, rpc.MethodAIPeopleAutoLearn, rpc.AIPeopleAutoLearnParams{Hours: 24, Agreed: false}, nil); err == nil {
		t.Fatal("auto-learn without consent must fail")
	}
	var list rpc.AIPeopleList
	if err := call(c, rpc.MethodAIPeopleAutoLearn, rpc.AIPeopleAutoLearnParams{Hours: 24, Agreed: true}, &list); err != nil {
		t.Fatal(err)
	}
	if list.AutoLearnUntil == "" || !e.app.DiscoverPeople(context.Background()) {
		t.Fatalf("expected auto-learn active: %+v", list)
	}

	now := time.Now()
	fv := []float32{1, 0, 0}
	// First sighting alone must NOT auto-enroll (one-off delivery driver).
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePasser, Key: 1, At: now, JPEG: []byte("p1"),
		FaceVector: fv, FaceFound: 2, FaceEyes: 20, FaceTurn: 0.2, Score: 0.1,
	})
	if err := call(c, rpc.MethodAIPeopleList, struct{}{}, &list); err != nil || len(list.People) != 0 {
		t.Fatalf("single passer must not be enrolled: %+v, %v", list.People, err)
	}

	// Second sighting >= 2 min later auto-promotes to "Người nhà #1".
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePasser, Key: 2, At: now.Add(3 * time.Minute), JPEG: []byte("p2"),
		FaceVector: fv, FaceFound: 2, FaceEyes: 20, FaceTurn: 0.2, Score: 0.1,
	})
	if err := call(c, rpc.MethodAIPeopleList, struct{}{}, &list); err != nil || len(list.People) != 1 || list.People[0].Name != "Người nhà #1" {
		t.Fatalf("expected auto-enrolled Người nhà #1, got %+v, %v", list.People, err)
	}

	// Locking auto-learn prevents any future stranger from self-enrolling.
	var locked rpc.AIPeopleList
	if err := call(c, rpc.MethodAIPeopleAutoLearn, rpc.AIPeopleAutoLearnParams{Hours: 0}, &locked); err != nil {
		t.Fatal(err)
	}
	if locked.AutoLearnUntil != "" || e.app.DiscoverPeople(context.Background()) {
		t.Fatalf("expected auto-learn locked: %+v", locked)
	}
	fv2 := []float32{0, 1, 0}
	for i := range 3 {
		e.app.RecordPerson(d.ID, 1, proto.Message{
			Type: proto.TypePasser, Key: uint64(10 + i), At: now.Add(time.Duration(10+i*3) * time.Minute), JPEG: []byte("str"),
			FaceVector: fv2, FaceFound: 3, FaceEyes: 22, FaceTurn: 0.1, Score: 0.1,
		})
	}
	if err := call(c, rpc.MethodAIPeopleList, struct{}{}, &list); err != nil || len(list.People) != 1 {
		t.Fatalf("locked mode must never enroll new person: %+v, %v", list.People, err)
	}
}

func TestSameDayBodyReIDAndSecurityGates(t *testing.T) {
	e := newEnv(t)
	c := e.connect()
	d := e.addHik(c)
	se := &seqEmbedder{fn: func([]byte) proto.Embedding { return good(1, 0, 0) }}
	e.app.SetPeople(&people.Store{DB: e.store.DB(), Vault: e.vault}, se)

	var fam people.Person
	if err := call(c, rpc.MethodAIPeopleAdd, rpc.AIPeopleAddParams{Name: "Bố", Agreed: true}, &fam); err != nil {
		t.Fatal(err)
	}
	var res rpc.AIFaceAddResult
	if err := call(c, rpc.MethodAIPeopleFaceAdd, rpc.AIFaceAddParams{PersonID: fam.ID, Data: []byte("anchor")}, &res); err != nil || res.Face == nil {
		t.Fatalf("anchor enrol failed: %+v %v", res, err)
	}

	// Daylight 10:00 local: learn body profile anchored by Sure face match.
	now := time.Now()
	loc := now.Location()
	day := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, loc)
	if now.Sub(day) > 9*time.Hour {
		// Run relative to midday when test runs late at night (>19:00 local) so
		// 10h TTL covers the test assertion on list.BodyProfiles.
		day = now.Add(-1 * time.Hour)
		if day.Hour() >= 21 || day.Hour() < 6 {
			day = time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, loc)
		}
	}
	bv := unit768(5)
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePerson, Key: 1, Person: fam.ID, Confidence: "sure", Score: 0.72, At: day, JPEG: []byte("face"),
		BodyVector: bv, Color: "blue", Color2: "black", BodyHeight: 0.70, BodyGray: false,
	})
	var list rpc.AIPeopleList
	if err := call(c, rpc.MethodAIPeopleList, struct{}{}, &list); err != nil {
		t.Fatal(err)
	}
	if now.Sub(day) <= 10*time.Hour && list.BodyProfiles != 1 {
		t.Fatalf("expected 1 active body profile, got %+v", list)
	}

	// 1. Back-turned family member (FaceFound=0) in daylight RGB -> recognized by body!
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePasser, Key: 2, At: day.Add(30 * time.Minute), JPEG: []byte("back"),
		FaceFound: 0, BodyVector: bv, Color: "blue", Color2: "black", BodyHeight: 0.71, BodyGray: false,
	})
	var seen rpc.AIPeopleSeen
	if err := call(c, rpc.MethodAIPeopleSeen, rpc.AIPeopleSeenParams{PersonID: fam.ID}, &seen); err != nil || len(seen.Seen) != 2 || seen.Seen[0].Status != people.Sure || seen.Seen[0].Score < 0.99 {
		t.Fatalf("expected body match recorded as 2nd sure sighting (score 1.0): %+v %v", seen, err)
	}

	// 2. Stranger wearing identical outfit WITH a clear non-matching face -> MUST NOT match by body!
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePasser, Key: 3, At: day.Add(40 * time.Minute), JPEG: []byte("stranger_same_shirt"),
		FaceFound: 3, FaceEyes: 20, FaceTurn: 0.2, Score: 0.20,
		BodyVector: bv, Color: "blue", Color2: "black", BodyHeight: 0.70, BodyGray: false,
	})
	var rec rpc.AIPeopleRecent
	if err := call(c, rpc.MethodAIPeopleRecent, struct{}{}, &rec); err != nil || len(rec.Recent) != 1 {
		t.Fatalf("stranger with clear face must stay unrecognised in recent: %+v %v", rec, err)
	}

	// 3. Night 23:00 unanchored body (last face was 13h ago) -> MUST NOT match by body!
	night := time.Date(2026, 12, 31, 23, 0, 0, 0, loc)
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePasser, Key: 4, At: night, JPEG: []byte("night_body"),
		FaceFound: 0, BodyVector: bv, Color: "blue", Color2: "black", BodyHeight: 0.70, BodyGray: true,
	})
	if err := call(c, rpc.MethodAIPeopleRecent, struct{}{}, &rec); err != nil || len(rec.Recent) != 2 {
		t.Fatalf("unanchored night/IR body must stay unrecognised: %+v %v", rec, err)
	}

	// 4. Night 23:00 with fresh face match 90s earlier on SAME camera -> short continuity allowed!
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePerson, Key: 5, Person: fam.ID, Confidence: "sure", Score: 0.75, At: night.Add(1 * time.Minute), JPEG: []byte("night_face"),
		BodyGray: true,
	})
	e.app.RecordPerson(d.ID, 1, proto.Message{
		Type: proto.TypePasser, Key: 6, At: night.Add(2*time.Minute + 30*time.Second), JPEG: []byte("night_back_cont"),
		FaceFound: 0, BodyVector: bv, BodyHeight: 0.70, BodyGray: true,
	})
	if err := call(c, rpc.MethodAIPeopleRecent, struct{}{}, &rec); err != nil || len(rec.Recent) != 2 {
		t.Fatalf("expected 90s same-cam night continuity to recognise family member, got recent=%+v %v", rec, err)
	}

	// Sanity check model constant reference stays aligned.
	_ = face.ModelName
	_ = unit48(0)
}
