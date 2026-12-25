// Package people is the memory of enrolled people ("Người thân") and the log of when each was seen. Vectors
// and pictures are sealed with a key that only the vault holds, so a copy
// of the database alone shows nobody's face. Nothing about people who are
// not enrolled is stored.
package people

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// Limits.
const (
	MaxPeople = 20 // a household; more people also means more mix-ups
	MaxFaces  = 15 // pictures per person
	MaxName   = 40
	// GoodFaces is how many pictures the app asks for.
	GoodFaces = 5
	// KeepDays is how long the log is kept.
	KeepDays = 30
	// MaxReview is how many sightings wait for an answer per person: at a
	// busy place only the most alike are worth asking about.
	MaxReview = 8
	// ReviewDays is how long one waits.
	ReviewDays = 7
	// MaxWrong faces that are not the person are kept (for KeepDays).
	MaxWrong = 30
	// Merge: the same person on the same camera within this is one sighting.
	Merge = 10 * time.Minute
)

// VaultKey is where the sealing key lives; backups carry it (sealed again
// with the user's backup password), or a restored memory could not be read.
const VaultKey = "people/key"

// Errors.
var (
	ErrInvalid  = errors.New("invalid")
	ErrNotFound = errors.New("not found")
	ErrFull     = errors.New("limit reached")
)

// Status of a sighting.
const (
	Sure   = "sure"   // recognised
	Review = "review" // looks like the person: the user decides
	Right  = "right"  // the user said it is them
	Wrong  = "wrong"  // the user said it is not
)

// Person is somebody enrolled.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// ConsentBy is who agreed, for people added before 22/12/2026; later
	// ones have only the date (Created).
	ConsentBy string    `json:"consentBy,omitempty"`
	Created   time.Time `json:"created"`
	Faces     []Face    `json:"faces"`
	Actions   Actions   `json:"actions"`
	// LastSeen is the last sure or confirmed sighting.
	LastSeen *Seen `json:"lastSeen,omitempty"`
}

// Face is one enrolled picture.
type Face struct {
	ID      int64     `json:"id"`
	Created time.Time `json:"created"`
	Picture []byte    `json:"picture,omitempty"` // JPEG
	// Stale: made with another face model, not used until added again.
	Stale bool `json:"stale,omitempty"`
}

// Seen is one sighting.
type Seen struct {
	ID       int64     `json:"id"`
	PersonID string    `json:"personId"`
	Name     string    `json:"name"`
	DeviceID string    `json:"deviceId"`
	Channel  int       `json:"channel"`
	At       time.Time `json:"at"`
	Last     time.Time `json:"last"`
	Status   string    `json:"status"`
	Score    float64   `json:"score"`
	Picture  []byte    `json:"picture,omitempty"`
}

// Store keeps people. Safe for concurrent use.
type Store struct {
	DB    *sql.DB
	Vault vault.Vault
	Now   func() time.Time // nil: time.Now

	mu     sync.Mutex
	aead   cipher.AEAD
	rev    uint64
	pruned time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Rev changes whenever the enrolled people or their pictures do.
func (s *Store) Rev() uint64 { s.mu.Lock(); defer s.mu.Unlock(); return s.rev }

func (s *Store) bump() { s.mu.Lock(); s.rev++; s.mu.Unlock() }

// box returns the cipher. create makes the key when there is none yet;
// without it a missing key is an error, never a new key over old data.
func (s *Store) box(create bool) (cipher.AEAD, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.aead != nil {
		return s.aead, nil
	}
	k, err := s.Vault.Get(VaultKey)
	if errors.Is(err, vault.ErrNotFound) && create {
		k = make([]byte, 32)
		if _, err := rand.Read(k); err != nil {
			return nil, err
		}
		err = s.Vault.Put(VaultKey, k)
	}
	if err != nil {
		return nil, fmt.Errorf("people: key: %w", err)
	}
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	s.aead, err = cipher.NewGCM(b)
	return s.aead, err
}

// seal and open bind the data to what it is (tag), so a row's blob cannot
// be moved to another person or column.
func (s *Store) seal(tag string, b []byte) ([]byte, error) {
	var n int
	if err := s.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM ai_faces) + (SELECT COUNT(*) FROM ai_person_seen WHERE picture IS NOT NULL)`).Scan(&n); err != nil {
		return nil, err
	}
	a, err := s.box(n == 0)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, b, []byte(tag)), nil
}

func (s *Store) open(tag string, b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	a, err := s.box(false)
	if err != nil {
		return nil, err
	}
	if len(b) < a.NonceSize() {
		return nil, errors.New("people: damaged data")
	}
	return a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], []byte(tag))
}

func cleanName(n string) (string, error) {
	n = strings.Join(strings.Fields(n), " ")
	if n == "" || utf8.RuneCountInString(n) > MaxName {
		return "", fmt.Errorf("%w: name", ErrInvalid)
	}
	return n, nil
}

// Add enrols somebody, without pictures yet. agreed: the user confirmed
// that the person, or a child's parent, agreed; Created is when.
func (s *Store) Add(ctx context.Context, name string, agreed bool) (Person, error) {
	name, err := cleanName(name)
	if err != nil {
		return Person{}, err
	}
	if !agreed {
		return Person{}, fmt.Errorf("%w: consent", ErrInvalid)
	}
	var n, same int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(CASE WHEN name = ? THEN 1 END) FROM ai_people`, name).Scan(&n, &same); err != nil {
		return Person{}, err
	}
	if n >= MaxPeople {
		return Person{}, ErrFull
	}
	if same > 0 {
		return Person{}, fmt.Errorf("%w: name in use", ErrInvalid)
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Person{}, err
	}
	p := Person{ID: hex.EncodeToString(b[:]), Name: name, Created: s.now(), Faces: []Face{}}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO ai_people (id, name, consent_by, created_at) VALUES (?, ?, ?, ?)`, p.ID, p.Name, p.ConsentBy, p.Created.UnixMilli())
	return p, err
}

// Rename changes a person's name.
func (s *Store) Rename(ctx context.Context, id, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	var same int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_people WHERE name = ? AND id != ?`, name, id).Scan(&same); err != nil {
		return err
	}
	if same > 0 {
		return fmt.Errorf("%w: name in use", ErrInvalid)
	}
	return one(s.DB.ExecContext(ctx, `UPDATE ai_people SET name = ? WHERE id = ?`, name, id))
}

// Remove forgets a person: pictures, vectors and log.
func (s *Store) Remove(ctx context.Context, id string) error {
	defer s.bump()
	return one(s.DB.ExecContext(ctx, `DELETE FROM ai_people WHERE id = ?`, id))
}

func one(r sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddFace stores a picture's vector (made by model) and the picture.
func (s *Store) AddFace(ctx context.Context, personID, model string, vector []float32, picture []byte) (Face, error) {
	return s.addFace(ctx, personID, model, vector, picture, false)
}

// AddWrong remembers a face the user said is not this person, so that who
// it belongs to is not asked about again and again. It is never shown.
func (s *Store) AddWrong(ctx context.Context, personID, model string, vector []float32) error {
	if _, err := s.addFace(ctx, personID, model, vector, []byte{0}, true); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM ai_faces WHERE person_id = ? AND wrong = 1 AND id NOT IN
		(SELECT id FROM ai_faces WHERE person_id = ? AND wrong = 1 ORDER BY id DESC LIMIT ?)`, personID, personID, MaxWrong)
	return err
}

func (s *Store) addFace(ctx context.Context, personID, model string, vector []float32, picture []byte, wrong bool) (Face, error) {
	if model == "" || len(vector) == 0 || len(picture) == 0 {
		return Face{}, ErrInvalid
	}
	var have, faces int
	if err := s.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM ai_people WHERE id = ?), (SELECT COUNT(*) FROM ai_faces WHERE person_id = ? AND wrong = 0)`, personID, personID).Scan(&have, &faces); err != nil {
		return Face{}, err
	}
	if have == 0 {
		return Face{}, ErrNotFound
	}
	if faces >= MaxFaces && !wrong {
		return Face{}, ErrFull
	}
	raw := make([]byte, 0, 4*len(vector))
	for _, v := range vector {
		raw = binary.LittleEndian.AppendUint32(raw, math.Float32bits(v))
	}
	vec, err := s.seal("vector/"+personID, raw)
	if err != nil {
		return Face{}, err
	}
	pic, err := s.seal("face/"+personID, picture)
	if err != nil {
		return Face{}, err
	}
	f := Face{Created: s.now(), Picture: picture}
	r, err := s.DB.ExecContext(ctx, `INSERT INTO ai_faces (person_id, model, vector, picture, created_at, wrong) VALUES (?, ?, ?, ?, ?, ?)`, personID, model, vec, pic, f.Created.UnixMilli(), wrong)
	if err != nil {
		return Face{}, err
	}
	f.ID, err = r.LastInsertId()
	s.bump()
	return f, err
}

// RemoveFace deletes one enrolled picture.
func (s *Store) RemoveFace(ctx context.Context, id int64) error {
	defer s.bump()
	return one(s.DB.ExecContext(ctx, `DELETE FROM ai_faces WHERE id = ?`, id))
}

// List returns everybody, with their pictures. model is the face model in
// use ("" when unknown): other models' pictures are marked stale.
func (s *Store) List(ctx context.Context, model string) ([]Person, error) {
	s.prune(ctx)
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, consent_by, created_at, actions FROM ai_people ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	at := map[string]int{}
	for rows.Next() {
		p := Person{Faces: []Face{}}
		var ms int64
		var act string
		if err := rows.Scan(&p.ID, &p.Name, &p.ConsentBy, &ms, &act); err != nil {
			return nil, err
		}
		p.Actions = readActions(act)
		p.Created = time.UnixMilli(ms)
		at[p.ID] = len(out)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	fr, err := s.DB.QueryContext(ctx, `SELECT id, person_id, model, picture, created_at FROM ai_faces WHERE wrong = 0 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	type sealed struct {
		pid string
		pic []byte
		f   Face
	}
	var fs []sealed
	for fr.Next() {
		var x sealed
		var m string
		var ms int64
		if err := fr.Scan(&x.f.ID, &x.pid, &m, &x.pic, &ms); err != nil {
			fr.Close()
			return nil, err
		}
		x.f.Created, x.f.Stale = time.UnixMilli(ms), model != "" && m != model
		fs = append(fs, x)
	}
	fr.Close()
	if err := fr.Err(); err != nil {
		return nil, err
	}
	for _, x := range fs {
		if x.f.Picture, err = s.open("face/"+x.pid, x.pic); err != nil {
			return nil, err
		}
		if i, ok := at[x.pid]; ok {
			out[i].Faces = append(out[i].Faces, x.f)
		}
	}
	for i := range out {
		l, err := s.Seen(ctx, Query{PersonID: out[i].ID, Statuses: []string{Sure, Right}, Limit: 1})
		if err != nil {
			return nil, err
		}
		if len(l) > 0 {
			l[0].Picture = nil
			out[i].LastSeen = &l[0]
		}
	}
	return out, nil
}

// Vectors returns everybody's vectors made by model ("": any one model's
// newest), by person id.
func (s *Store) Vectors(ctx context.Context, model string) (map[string][][]float32, error) {
	return s.vectors(ctx, model, false)
}

// Wrong is Vectors for the faces that are not the person.
func (s *Store) Wrong(ctx context.Context, model string) (map[string][][]float32, error) {
	return s.vectors(ctx, model, true)
}

func (s *Store) vectors(ctx context.Context, model string, wrong bool) (map[string][][]float32, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT person_id, vector FROM ai_faces WHERE model = ? AND wrong = ? ORDER BY id`, model, wrong)
	if err != nil {
		return nil, err
	}
	type row struct {
		pid string
		b   []byte
	}
	var rs []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.pid, &r.b); err != nil {
			rows.Close()
			return nil, err
		}
		rs = append(rs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string][][]float32{}
	for _, r := range rs {
		raw, err := s.open("vector/"+r.pid, r.b)
		if err != nil {
			return nil, err
		}
		v := make([]float32, len(raw)/4)
		for i := range v {
			v[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[4*i:]))
		}
		out[r.pid] = append(out[r.pid], v)
	}
	return out, nil
}

// Record logs a sighting. fresh is false when it only extended the last
// one (same person, camera and status within Merge).
func (s *Store) Record(ctx context.Context, x Seen) (seen Seen, fresh bool, err error) {
	if x.PersonID == "" || x.DeviceID == "" || x.Channel < 1 || x.At.IsZero() || (x.Status != Sure && x.Status != Review) {
		return x, false, ErrInvalid
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT name FROM ai_people WHERE id = ?`, x.PersonID).Scan(&x.Name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound // removed while the camera still had them
		}
		return x, false, err
	}
	x.Last = x.At
	at := x.At.UnixMilli()
	var id, first int64
	err = s.DB.QueryRowContext(ctx, `SELECT id, at FROM ai_person_seen WHERE person_id = ? AND device_id = ? AND channel = ? AND status = ?
		AND last BETWEEN ? AND ? ORDER BY last DESC LIMIT 1`, x.PersonID, x.DeviceID, x.Channel, x.Status, at-Merge.Milliseconds(), at+Merge.Milliseconds()).Scan(&id, &first)
	if err == nil {
		x.ID, x.At = id, time.UnixMilli(first)
		_, err = s.DB.ExecContext(ctx, `UPDATE ai_person_seen SET last = MAX(last, ?) WHERE id = ?`, at, id)
		return x, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return x, false, err
	}
	var pic []byte
	if len(x.Picture) > 0 {
		if pic, err = s.seal("seen/"+x.PersonID, x.Picture); err != nil {
			return x, false, err
		}
	}
	r, err := s.DB.ExecContext(ctx, `INSERT INTO ai_person_seen (person_id, device_id, channel, at, last, status, score, picture) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		x.PersonID, x.DeviceID, x.Channel, at, at, x.Status, x.Score, pic)
	if err != nil {
		return x, false, err
	}
	if x.ID, err = r.LastInsertId(); err != nil {
		return x, false, err
	}
	if x.Status == Review {
		// Only the most alike wait for an answer; the rest are forgotten.
		_, err = s.DB.ExecContext(ctx, `DELETE FROM ai_person_seen WHERE person_id = ? AND status = ? AND id NOT IN
			(SELECT id FROM ai_person_seen WHERE person_id = ? AND status = ? ORDER BY score DESC, id DESC LIMIT ?)`,
			x.PersonID, Review, x.PersonID, Review, MaxReview)
	}
	return x, true, err
}

// Query filters the log, newest first.
type Query struct {
	ID       int64
	PersonID string
	Statuses []string
	Before   int64 // id of the oldest already shown
	Limit    int
	// Likest puts the most alike first instead of the newest.
	Likest bool
}

// Seen lists sightings with their pictures.
func (s *Store) Seen(ctx context.Context, q Query) ([]Seen, error) {
	w, args := []string{"1 = 1"}, []any{}
	if q.ID > 0 {
		w, args = append(w, "s.id = ?"), append(args, q.ID)
	}
	if q.PersonID != "" {
		w, args = append(w, "s.person_id = ?"), append(args, q.PersonID)
	}
	if q.Before > 0 {
		w, args = append(w, "s.id < ?"), append(args, q.Before)
	}
	if len(q.Statuses) > 0 {
		w = append(w, "s.status IN (?"+strings.Repeat(", ?", len(q.Statuses)-1)+")")
		for _, x := range q.Statuses {
			args = append(args, x)
		}
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 40
	}
	order := "s.id DESC"
	if q.Likest {
		order = "s.score DESC, s.id DESC"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT s.id, s.person_id, p.name, s.device_id, s.channel, s.at, s.last, s.status, s.score, s.picture
		FROM ai_person_seen s JOIN ai_people p ON p.id = s.person_id WHERE `+strings.Join(w, " AND ")+` ORDER BY `+order+` LIMIT ?`, append(args, q.Limit)...)
	if err != nil {
		return nil, err
	}
	out := []Seen{}
	for rows.Next() {
		var x Seen
		var at, last int64
		if err := rows.Scan(&x.ID, &x.PersonID, &x.Name, &x.DeviceID, &x.Channel, &at, &last, &x.Status, &x.Score, &x.Picture); err != nil {
			rows.Close()
			return nil, err
		}
		x.At, x.Last = time.UnixMilli(at), time.UnixMilli(last)
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Picture, err = s.open("seen/"+out[i].PersonID, out[i].Picture); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ToReview counts sightings waiting for the user.
func (s *Store) ToReview(ctx context.Context) (n int, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_person_seen WHERE status = ?`, Review).Scan(&n)
	return n, err
}

// Answer records what the user said about a sighting.
func (s *Store) Answer(ctx context.Context, id int64, right bool) error {
	st := Wrong
	if right {
		st = Right
	}
	return one(s.DB.ExecContext(ctx, `UPDATE ai_person_seen SET status = ? WHERE id = ?`, st, id))
}

// prune drops old sightings, at most once an hour.
func (s *Store) prune(ctx context.Context) {
	now := s.now()
	s.mu.Lock()
	due := now.Sub(s.pruned) > time.Hour
	if due {
		s.pruned = now
	}
	s.mu.Unlock()
	if due {
		old := now.AddDate(0, 0, -KeepDays).UnixMilli()
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM ai_person_seen WHERE last < ? OR (status = ? AND last < ?)`, old, Review, now.AddDate(0, 0, -ReviewDays).UnixMilli())
		_, _ = s.DB.ExecContext(ctx, `DELETE FROM ai_faces WHERE wrong = 1 AND created_at < ?`, old)
	}
}
