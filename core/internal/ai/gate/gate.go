// Package gate keeps the vehicle log of gates and car parks: each plate an entry camera reads opens a visit,
// each plate an exit camera reads closes the visit whose plate is nearest,
// and the vehicles a fleet owns are named on their visits; one that is not
// on the list may raise an alert.
package gate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
)

// ErrInvalid wraps every validation error; ErrNotFound a missing row.
var (
	ErrInvalid  = errors.New("gate: invalid")
	ErrNotFound = errors.New("gate: not found")
)

// Gate kinds.
const (
	KindDepot   = "depot"   // a fleet's yard: roll call, unknown vehicles
	KindParking = "parking" // a car park: occupancy against capacity
)

// Lane roles.
const (
	RoleIn   = "in"   // every vehicle this camera reads is coming in
	RoleOut  = "out"  // every vehicle is going out
	RoleBoth = "both" // the camera's counting line says which
)

// Visit states.
const (
	StateInside     = "inside"
	StateOut        = "out"
	StateExitOnly   = "exit_only"   // seen going out, never seen coming in
	StateMissedExit = "missed_exit" // came in again while inside: the exit was missed
	StateClosed     = "closed"      // closed by hand
)

// Limits.
const (
	MaxLanes     = 8
	MaxGates     = 32
	MaxName      = 60
	MaxVehicles  = 5000
	maxNote      = 200
	retention    = 400 * 24 * time.Hour
	debounce     = 2 * time.Minute
	reenterDist  = 0.31 // only look-alike characters differ
	exitMaxDist  = 1.0
	vehicleMatch = 0.31
)

// Lane is one camera of a gate.
type Lane struct {
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
	Role     string `json:"role"`
}

// Gate is one entrance or car park.
type Gate struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Capacity is the number of places; 0: not set.
	Capacity int    `json:"capacity,omitempty"`
	Lanes    []Lane `json:"lanes"`
	// AlertUnknown raises a violation for a vehicle not on the list.
	AlertUnknown bool `json:"alertUnknown,omitempty"`
	// OverstayHours marks visits inside longer than this; 0: never.
	OverstayHours int `json:"overstayHours,omitempty"`
	// Webhook sends each pass to another program (optional).
	Webhook *Webhook  `json:"webhook,omitempty"`
	Enabled bool      `json:"enabled"`
	Created time.Time `json:"created,omitzero"`
	Updated time.Time `json:"updated,omitzero"`
}

var (
	idRe   = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
	kindRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// Check validates and cleans g; channelOK says whether a camera exists.
func (g *Gate) Check(channelOK func(deviceID string, channel int) bool) error {
	g.Name = strings.TrimSpace(g.Name)
	g.Webhook.normalise()
	if err := g.Webhook.Check(); err != nil {
		return err
	}
	if !idRe.MatchString(g.ID) {
		return fmt.Errorf("%w: id", ErrInvalid)
	}
	if g.Name == "" || utf8.RuneCountInString(g.Name) > MaxName {
		return fmt.Errorf("%w: name", ErrInvalid)
	}
	// A kind this build does not know (one a newer VNVR added) is kept as
	// it is; it behaves like a depot here.
	if !kindRe.MatchString(g.Kind) {
		return fmt.Errorf("%w: kind", ErrInvalid)
	}
	if g.Capacity < 0 || g.Capacity > 100000 || g.OverstayHours < 0 || g.OverstayHours > 24*90 {
		return fmt.Errorf("%w: capacity or overstay", ErrInvalid)
	}
	if len(g.Lanes) == 0 || len(g.Lanes) > MaxLanes {
		return fmt.Errorf("%w: lanes", ErrInvalid)
	}
	seen := map[[2]any]bool{}
	for _, l := range g.Lanes {
		if l.Role != RoleIn && l.Role != RoleOut && l.Role != RoleBoth {
			return fmt.Errorf("%w: lane role", ErrInvalid)
		}
		k := [2]any{l.DeviceID, l.Channel}
		if l.DeviceID == "" || l.Channel < 1 || seen[k] {
			return fmt.Errorf("%w: lane camera", ErrInvalid)
		}
		if channelOK != nil && !channelOK(l.DeviceID, l.Channel) {
			return fmt.Errorf("%w: lane camera not found", ErrNotFound)
		}
		seen[k] = true
	}
	return nil
}

// Vehicle is one vehicle of the fleet's list.
type Vehicle struct {
	ID      int64     `json:"id"`
	Plate   string    `json:"plate"`
	Name    string    `json:"name,omitempty"`
	Group   string    `json:"group,omitempty"`
	Note    string    `json:"note,omitempty"`
	Created time.Time `json:"created,omitzero"`
}

func (v *Vehicle) check() error {
	v.Plate = plate.Normalize(v.Plate)
	v.Name, v.Group, v.Note = strings.TrimSpace(v.Name), strings.TrimSpace(v.Group), strings.TrimSpace(v.Note)
	if len(v.Plate) < 4 || len(v.Plate) > 12 {
		return fmt.Errorf("%w: plate", ErrInvalid)
	}
	if utf8.RuneCountInString(v.Name) > MaxName || utf8.RuneCountInString(v.Group) > MaxName || utf8.RuneCountInString(v.Note) > maxNote {
		return fmt.Errorf("%w: vehicle text", ErrInvalid)
	}
	return nil
}

// Visit is one stay of a vehicle.
type Visit struct {
	ID          int64     `json:"id"`
	GateID      string    `json:"gateId"`
	Plate       string    `json:"plate"`
	VehicleID   int64     `json:"vehicleId,omitempty"`
	VehicleName string    `json:"vehicleName,omitempty"`
	Group       string    `json:"group,omitempty"`
	Class       string    `json:"class,omitempty"`
	Confidence  string    `json:"confidence,omitempty"`
	InAt        time.Time `json:"inAt,omitzero"`
	InDevice    string    `json:"inDevice,omitempty"`
	InChannel   int       `json:"inChannel,omitempty"`
	InPlateID   int64     `json:"inPlateId,omitempty"`
	OutAt       time.Time `json:"outAt,omitzero"`
	OutDevice   string    `json:"outDevice,omitempty"`
	OutChannel  int       `json:"outChannel,omitempty"`
	OutPlateID  int64     `json:"outPlateId,omitempty"`
	// Match is the plate distance of the exit to the entry (0: same).
	Match    float64 `json:"match,omitempty"`
	State    string  `json:"state"`
	Note     string  `json:"note,omitempty"`
	ClosedBy string  `json:"closedBy,omitempty"`
}

// Pass is one vehicle a lane camera read.
type Pass struct {
	DeviceID   string
	Channel    int
	Dir        string // the counting line's: in, out or pass
	Plate      string
	Alts       []string
	Confidence string
	Class      string
	At         time.Time
	PlateID    int64
}

// Outcome is what one pass did at one gate.
type Outcome struct {
	Gate    Gate
	Visit   Visit
	Dir     string // in or out
	Ignored bool   // a repeat within the debounce
	// Unknown: a vehicle came in that is not on the list (and its plate was read).
	Unknown bool
}

// Store keeps gates, vehicles and visits. Safe for concurrent use.
type Store struct {
	DB  *sql.DB
	Now func() time.Time

	mu       sync.Mutex // serialises passes, so two lanes never open twice
	prunedAt time.Time
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// ---- gates ----

// Gates lists every gate, by name.
func (s *Store) Gates(ctx context.Context) ([]Gate, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, kind, capacity, lanes, alert_unknown, overstay_hours, enabled, created, updated, webhook
		FROM ai_gates ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Gate{}
	for rows.Next() {
		var g Gate
		var lanes, hook string
		var created, updated int64
		if err := rows.Scan(&g.ID, &g.Name, &g.Kind, &g.Capacity, &lanes, &g.AlertUnknown, &g.OverstayHours, &g.Enabled, &created, &updated, &hook); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(lanes), &g.Lanes)
		if hook != "" {
			var w Webhook
			if json.Unmarshal([]byte(hook), &w) == nil {
				g.Webhook = &w
			}
		}
		g.Created, g.Updated = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

// Gate returns one gate.
func (s *Store) Gate(ctx context.Context, id string) (Gate, error) {
	gs, err := s.Gates(ctx)
	if err != nil {
		return Gate{}, err
	}
	for _, g := range gs {
		if g.ID == id {
			return g, nil
		}
	}
	return Gate{}, ErrNotFound
}

// PutGate adds or replaces a gate (checked by the caller with Check).
func (s *Store) PutGate(ctx context.Context, g Gate) (Gate, error) {
	now := s.now().UTC()
	// The stored JSON, to keep the fields this build does not know.
	var oldLanes, oldHook string
	if err := s.DB.QueryRowContext(ctx, `SELECT lanes, webhook FROM ai_gates WHERE id = ?`, g.ID).Scan(&oldLanes, &oldHook); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Gate{}, err
	}
	old, err := s.Gate(ctx, g.ID)
	switch {
	case err == nil:
		g.Created = old.Created
		// An empty secret keeps the stored one (the UI never sees it).
		if g.Webhook != nil && g.Webhook.Secret == "" && old.Webhook != nil {
			g.Webhook.Secret = old.Webhook.Secret
		}
	case errors.Is(err, ErrNotFound):
		gs, err := s.Gates(ctx)
		if err != nil {
			return Gate{}, err
		}
		if len(gs) >= MaxGates {
			return Gate{}, fmt.Errorf("%w: too many gates", ErrInvalid)
		}
		g.Created = now
	default:
		return Gate{}, err
	}
	g.Updated = now
	lanes := keepLanes(oldLanes, g.Lanes)
	if g.Webhook != nil {
		g.Webhook.HasSecret = false
	}
	hook := keepHook(oldHook, g.Webhook)
	_, err = s.DB.ExecContext(ctx, `INSERT INTO ai_gates (id, name, kind, capacity, lanes, alert_unknown, overstay_hours, enabled, created, updated, webhook)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, kind = excluded.kind, capacity = excluded.capacity, lanes = excluded.lanes,
		alert_unknown = excluded.alert_unknown, overstay_hours = excluded.overstay_hours, enabled = excluded.enabled, updated = excluded.updated,
		webhook = excluded.webhook`,
		g.ID, g.Name, g.Kind, g.Capacity, string(lanes), g.AlertUnknown, g.OverstayHours, g.Enabled, g.Created.UnixMilli(), g.Updated.UnixMilli(), hook)
	return g, err
}

// DeleteGate removes a gate and its visits.
func (s *Store) DeleteGate(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM ai_gates WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.DB.ExecContext(ctx, `DELETE FROM ai_visits WHERE gate_id = ?`, id)
	return err
}

// ---- vehicles ----

// Vehicles lists the fleet, by plate; q filters by plate, name or group.
func (s *Store) Vehicles(ctx context.Context, q string) ([]Vehicle, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, plate, name, grp, note, created FROM ai_vehicles ORDER BY grp, plate`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Vehicle{}
	nq, lq := plate.Normalize(q), strings.ToLower(strings.TrimSpace(q))
	for rows.Next() {
		var v Vehicle
		var created int64
		if err := rows.Scan(&v.ID, &v.Plate, &v.Name, &v.Group, &v.Note, &created); err != nil {
			return nil, err
		}
		v.Created = time.UnixMilli(created).UTC()
		if lq != "" && !(nq != "" && strings.Contains(v.Plate, nq)) && !strings.Contains(strings.ToLower(v.Name+" "+v.Group), lq) {
			continue
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// PutVehicles adds vehicles or updates those whose plate is known; it
// returns how many were added and updated.
func (s *Store) PutVehicles(ctx context.Context, vs []Vehicle) (added, updated int, err error) {
	if len(vs) == 0 || len(vs) > MaxVehicles {
		return 0, 0, fmt.Errorf("%w: vehicles", ErrInvalid)
	}
	for i := range vs {
		if err := vs[i].check(); err != nil {
			return 0, 0, fmt.Errorf("%w (row %d)", err, i+1)
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ai_vehicles`).Scan(&n); err != nil {
		return 0, 0, err
	}
	now := s.now().UnixMilli()
	for _, v := range vs {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM ai_vehicles WHERE plate = ?`, v.Plate).Scan(&id)
		switch {
		case err == nil:
			if _, err := tx.ExecContext(ctx, `UPDATE ai_vehicles SET name = ?, grp = ?, note = ? WHERE id = ?`, v.Name, v.Group, v.Note, id); err != nil {
				return 0, 0, err
			}
			updated++
		case errors.Is(err, sql.ErrNoRows):
			if n+added >= MaxVehicles {
				return 0, 0, fmt.Errorf("%w: too many vehicles", ErrInvalid)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO ai_vehicles (plate, name, grp, note, created) VALUES (?, ?, ?, ?, ?)`,
				v.Plate, v.Name, v.Group, v.Note, now); err != nil {
				return 0, 0, err
			}
			added++
		default:
			return 0, 0, err
		}
	}
	return added, updated, tx.Commit()
}

// DeleteVehicle removes one vehicle; its visits keep the plate.
func (s *Store) DeleteVehicle(ctx context.Context, id int64) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM ai_vehicles WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE ai_visits SET vehicle_id = NULL WHERE vehicle_id = ?`, id)
	return err
}

// vehicleFor is the listed vehicle a plate is (exactly, or with only
// look-alike characters different), or nil.
func vehicleFor(list []Vehicle, text string, alts []string) *Vehicle {
	if text == "" {
		return nil
	}
	var best *Vehicle
	bestD := vehicleMatch
	for i := range list {
		for _, t := range append([]string{text}, alts...) {
			if t == "" || absInt(len(t)-len(list[i].Plate)) > 0 {
				continue
			}
			if d, _ := plate.Distance(list[i].Plate, t); d < bestD || (d == 0 && best == nil) {
				best, bestD = &list[i], d
			}
		}
	}
	return best
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// ---- passes ----

// Record applies one lane pass to every enabled gate that has the camera as
// a lane, and returns what it did at each.
func (s *Store) Record(ctx context.Context, p Pass) ([]Outcome, error) {
	gs, err := s.Gates(ctx)
	if err != nil {
		return nil, err
	}
	p.Plate = plate.Normalize(p.Plate)
	if p.At.IsZero() {
		p.At = s.now()
	}
	var fleet []Vehicle
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Outcome
	for _, g := range gs {
		if !g.Enabled {
			continue
		}
		dir := ""
		for _, l := range g.Lanes {
			if l.DeviceID != p.DeviceID || l.Channel != p.Channel {
				continue
			}
			switch {
			case l.Role == RoleIn, l.Role == RoleBoth && p.Dir == "in":
				dir = "in"
			case l.Role == RoleOut, l.Role == RoleBoth && p.Dir == "out":
				dir = "out"
			}
		}
		if dir == "" {
			continue
		}
		if fleet == nil {
			if fleet, err = s.Vehicles(ctx, ""); err != nil {
				return out, err
			}
		}
		var o Outcome
		if dir == "in" {
			o, err = s.enter(ctx, g, p, fleet)
		} else {
			o, err = s.exit(ctx, g, p, fleet)
		}
		if err != nil {
			return out, err
		}
		o.Gate, o.Dir = g, dir
		out = append(out, o)
	}
	s.maybePrune(ctx)
	return out, nil
}

func (s *Store) enter(ctx context.Context, g Gate, p Pass, fleet []Vehicle) (Outcome, error) {
	inside, err := s.visits(ctx, `v.gate_id = ? AND v.state = ?`, g.ID, StateInside)
	if err != nil {
		return Outcome{}, err
	}
	if p.Plate != "" {
		for _, v := range inside {
			if v.Plate == p.Plate && p.At.Sub(v.InAt).Abs() < debounce {
				return Outcome{Visit: v, Ignored: true}, nil
			}
		}
		for _, v := range inside {
			if v.Plate == "" || absInt(len(v.Plate)-len(p.Plate)) > 0 {
				continue
			}
			if d, _ := plate.Distance(v.Plate, p.Plate); d <= reenterDist {
				if _, err := s.DB.ExecContext(ctx, `UPDATE ai_visits SET state = ? WHERE id = ?`, StateMissedExit, v.ID); err != nil {
					return Outcome{}, err
				}
			}
		}
	}
	v := Visit{GateID: g.ID, Plate: p.Plate, Class: p.Class, Confidence: p.Confidence, InAt: p.At.UTC(), InDevice: p.DeviceID,
		InChannel: p.Channel, InPlateID: p.PlateID, State: StateInside}
	veh := vehicleFor(fleet, p.Plate, p.Alts)
	if veh != nil {
		v.VehicleID, v.VehicleName, v.Group = veh.ID, veh.Name, veh.Group
	}
	if v.ID, err = s.insert(ctx, v); err != nil {
		return Outcome{}, err
	}
	return Outcome{Visit: v, Unknown: veh == nil && p.Plate != ""}, nil
}

func (s *Store) exit(ctx context.Context, g Gate, p Pass, fleet []Vehicle) (Outcome, error) {
	if p.Plate != "" {
		recent, err := s.visits(ctx, `v.gate_id = ? AND v.out_at >= ? AND v.plate = ?`, g.ID, p.At.Add(-debounce).UnixMilli(), p.Plate)
		if err != nil {
			return Outcome{}, err
		}
		if len(recent) > 0 {
			return Outcome{Visit: recent[0], Ignored: true}, nil
		}
		inside, err := s.visits(ctx, `v.gate_id = ? AND v.state = ?`, g.ID, StateInside)
		if err != nil {
			return Outcome{}, err
		}
		var best *Visit
		bestD := exitMaxDist + 1e-9
		for i := range inside {
			v := &inside[i]
			if v.Plate == "" {
				continue
			}
			for _, t := range append([]string{p.Plate}, p.Alts...) {
				if t == "" {
					continue
				}
				d, _ := plate.Distance(v.Plate, t)
				if d < bestD-1e-9 || (best != nil && d <= bestD+1e-9 && v.InAt.After(best.InAt)) {
					best, bestD = v, d
				}
			}
		}
		if best != nil {
			best.OutAt, best.OutDevice, best.OutChannel, best.OutPlateID = p.At.UTC(), p.DeviceID, p.Channel, p.PlateID
			best.State, best.Match = StateOut, round2(bestD)
			_, err := s.DB.ExecContext(ctx, `UPDATE ai_visits SET out_at = ?, out_device = ?, out_channel = ?, out_plate_id = ?, state = ?, match = ? WHERE id = ?`,
				best.OutAt.UnixMilli(), best.OutDevice, best.OutChannel, nullID(best.OutPlateID), best.State, best.Match, best.ID)
			return Outcome{Visit: *best}, err
		}
	}
	v := Visit{GateID: g.ID, Plate: p.Plate, Class: p.Class, Confidence: p.Confidence, OutAt: p.At.UTC(), OutDevice: p.DeviceID,
		OutChannel: p.Channel, OutPlateID: p.PlateID, State: StateExitOnly}
	if veh := vehicleFor(fleet, p.Plate, p.Alts); veh != nil {
		v.VehicleID, v.VehicleName, v.Group = veh.ID, veh.Name, veh.Group
	}
	var err error
	v.ID, err = s.insert(ctx, v)
	return Outcome{Visit: v}, err
}

func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }

func nullID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

func ms(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

func (s *Store) insert(ctx context.Context, v Visit) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO ai_visits (gate_id, plate, vehicle_id, class, confidence, in_at, in_device, in_channel, in_plate_id,
		out_at, out_device, out_channel, out_plate_id, match, state, note, closed_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.GateID, v.Plate, nullID(v.VehicleID), v.Class, v.Confidence, ms(v.InAt), v.InDevice, v.InChannel, nullID(v.InPlateID),
		ms(v.OutAt), v.OutDevice, v.OutChannel, nullID(v.OutPlateID), v.Match, v.State, v.Note, v.ClosedBy)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const visitCols = `v.id, v.gate_id, v.plate, COALESCE(v.vehicle_id, 0), COALESCE(f.name, ''), COALESCE(f.grp, ''), v.class, v.confidence,
	COALESCE(v.in_at, 0), v.in_device, v.in_channel, COALESCE(v.in_plate_id, 0), COALESCE(v.out_at, 0), v.out_device, v.out_channel,
	COALESCE(v.out_plate_id, 0), v.match, v.state, v.note, v.closed_by`

func scanVisit(r interface{ Scan(...any) error }) (Visit, error) {
	var v Visit
	var in, out int64
	err := r.Scan(&v.ID, &v.GateID, &v.Plate, &v.VehicleID, &v.VehicleName, &v.Group, &v.Class, &v.Confidence, &in, &v.InDevice, &v.InChannel,
		&v.InPlateID, &out, &v.OutDevice, &v.OutChannel, &v.OutPlateID, &v.Match, &v.State, &v.Note, &v.ClosedBy)
	if in > 0 {
		v.InAt = time.UnixMilli(in).UTC()
	}
	if out > 0 {
		v.OutAt = time.UnixMilli(out).UTC()
	}
	return v, err
}

// visits runs a filtered query, newest activity first.
func (s *Store) visits(ctx context.Context, where string, args ...any) ([]Visit, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+visitCols+` FROM ai_visits v LEFT JOIN ai_vehicles f ON f.id = v.vehicle_id
		WHERE `+where+` ORDER BY COALESCE(v.out_at, v.in_at) DESC, v.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Visit
	for rows.Next() {
		v, err := scanVisit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Visit returns one visit.
func (s *Store) Visit(ctx context.Context, id int64) (Visit, error) {
	vs, err := s.visits(ctx, `v.id = ?`, id)
	if err != nil {
		return Visit{}, err
	}
	if len(vs) == 0 {
		return Visit{}, ErrNotFound
	}
	return vs[0], nil
}

// ---- queries ----

// Query filters visits.
type Query struct {
	GateID string    `json:"gateId"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	// Plate is matched loosely (one wrong or look-alike character).
	Plate  string   `json:"plate,omitempty"`
	States []string `json:"states,omitempty"`
	// Unknown keeps visits of vehicles not on the list.
	Unknown bool `json:"unknown,omitempty"`
	// Inside lists every visit inside now, whatever From and To.
	Inside bool `json:"inside,omitempty"`
	Limit  int  `json:"limit,omitempty"`
}

var validStates = map[string]bool{StateInside: true, StateOut: true, StateExitOnly: true, StateMissedExit: true, StateClosed: true}

// Check validates q.
func (q *Query) Check(max int) error {
	if q.GateID == "" {
		return fmt.Errorf("%w: gate", ErrInvalid)
	}
	if !q.Inside && (q.From.IsZero() || !q.To.After(q.From) || q.To.Sub(q.From) > 366*24*time.Hour) {
		return fmt.Errorf("%w: time range", ErrInvalid)
	}
	for _, st := range q.States {
		if !validStates[st] {
			return fmt.Errorf("%w: state", ErrInvalid)
		}
	}
	if q.Limit == 0 {
		q.Limit = 200
	}
	if q.Limit < 1 || q.Limit > max {
		return fmt.Errorf("%w: limit", ErrInvalid)
	}
	return nil
}

// List returns the visits q asks for, newest activity first.
func (s *Store) List(ctx context.Context, q Query) ([]Visit, error) {
	where := []string{`v.gate_id = ?`}
	args := []any{q.GateID}
	if q.Inside {
		where = append(where, `v.state = ?`)
		args = append(args, StateInside)
	} else {
		// A visit is in the range when it came in or went out in it.
		where = append(where, `((v.in_at >= ? AND v.in_at < ?) OR (v.out_at >= ? AND v.out_at < ?))`)
		args = append(args, q.From.UnixMilli(), q.To.UnixMilli(), q.From.UnixMilli(), q.To.UnixMilli())
	}
	if len(q.States) > 0 {
		where = append(where, `v.state IN (`+strings.TrimSuffix(strings.Repeat("?,", len(q.States)), ",")+`)`)
		for _, st := range q.States {
			args = append(args, st)
		}
	}
	if q.Unknown {
		where = append(where, `v.vehicle_id IS NULL AND v.plate <> ''`)
	}
	vs, err := s.visits(ctx, strings.Join(where, " AND "), args...)
	if err != nil {
		return nil, err
	}
	want := plate.Normalize(q.Plate)
	out := make([]Visit, 0, min(len(vs), q.Limit))
	for _, v := range vs {
		if want != "" {
			if v.Plate == "" {
				continue
			}
			if !strings.Contains(v.Plate, want) {
				if d, _ := plate.Distance(want, v.Plate); d > 1 {
					continue
				}
			}
		}
		out = append(out, v)
		if len(out) >= q.Limit {
			break
		}
	}
	return out, nil
}

// Status is a gate's situation now.
type Status struct {
	Inside   int `json:"inside"`
	InToday  int `json:"inToday"`
	OutToday int `json:"outToday"`
	// UnknownInside are vehicles inside not on the list (plate read).
	UnknownInside int `json:"unknownInside"`
	// Unread are visits whose plate could not be read (inside or exit only, today).
	Unread   int       `json:"unread"`
	Overstay int       `json:"overstay"`
	ExitOnly int       `json:"exitOnlyToday"`
	LastPass time.Time `json:"lastPass,omitzero"`
}

// Status counts a gate's visits; dayStart is the local midnight of today.
func (s *Store) Status(ctx context.Context, g Gate, dayStart time.Time) (Status, error) {
	var st Status
	d := dayStart.UnixMilli()
	var last sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(state = 'inside'), 0),
		COALESCE(SUM(in_at >= ?), 0),
		COALESCE(SUM(out_at >= ?), 0),
		COALESCE(SUM(state = 'inside' AND vehicle_id IS NULL AND plate <> ''), 0),
		COALESCE(SUM(plate = '' AND (state = 'inside' OR out_at >= ?)), 0),
		COALESCE(SUM(state = 'inside' AND ? > 0 AND in_at < ?), 0),
		COALESCE(SUM(state = 'exit_only' AND out_at >= ?), 0),
		MAX(MAX(COALESCE(in_at, 0)), MAX(COALESCE(out_at, 0)))
		FROM ai_visits WHERE gate_id = ?`,
		d, d, d, g.OverstayHours, s.now().Add(-time.Duration(g.OverstayHours)*time.Hour).UnixMilli(), d, g.ID).
		Scan(&st.Inside, &st.InToday, &st.OutToday, &st.UnknownInside, &st.Unread, &st.Overstay, &st.ExitOnly, &last)
	if last.Valid && last.Int64 > 0 {
		st.LastPass = time.UnixMilli(last.Int64).UTC()
	}
	return st, err
}

// ---- changes by hand ----

// SetPlate corrects a visit's plate and names its vehicle again.
func (s *Store) SetPlate(ctx context.Context, id int64, text string) (Visit, error) {
	text = plate.Normalize(text)
	if len(text) < 4 || len(text) > 12 {
		return Visit{}, fmt.Errorf("%w: plate", ErrInvalid)
	}
	if _, err := s.Visit(ctx, id); err != nil {
		return Visit{}, err
	}
	fleet, err := s.Vehicles(ctx, "")
	if err != nil {
		return Visit{}, err
	}
	var vid any
	if veh := vehicleFor(fleet, text, nil); veh != nil {
		vid = veh.ID
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE ai_visits SET plate = ?, vehicle_id = ? WHERE id = ?`, text, vid, id); err != nil {
		return Visit{}, err
	}
	return s.Visit(ctx, id)
}

// Close ends a visit by hand (the vehicle left where no camera saw it).
func (s *Store) Close(ctx context.Context, id int64, note, by string) (Visit, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxNote {
		return Visit{}, fmt.Errorf("%w: note", ErrInvalid)
	}
	v, err := s.Visit(ctx, id)
	if err != nil {
		return Visit{}, err
	}
	if v.State != StateInside {
		return Visit{}, fmt.Errorf("%w: only a visit inside can be closed", ErrInvalid)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE ai_visits SET state = ?, out_at = ?, note = ?, closed_by = ? WHERE id = ?`,
		StateClosed, s.now().UnixMilli(), note, by, id); err != nil {
		return Visit{}, err
	}
	return s.Visit(ctx, id)
}

// ---- roll call ----

// Roll is one listed vehicle's day.
type Roll struct {
	Vehicle Vehicle   `json:"vehicle"`
	Inside  bool      `json:"inside"`
	FirstIn time.Time `json:"firstIn,omitzero"`
	LastOut time.Time `json:"lastOut,omitzero"`
	Visits  int       `json:"visits"`
}

// RollCall says, for every listed vehicle, whether it is inside now and
// what it did at the gate between from and to.
func (s *Store) RollCall(ctx context.Context, gateID string, from, to time.Time) ([]Roll, error) {
	fleet, err := s.Vehicles(ctx, "")
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT vehicle_id,
		COALESCE(MAX(state = 'inside'), 0),
		COALESCE(MIN(CASE WHEN in_at >= ? AND in_at < ? THEN in_at END), 0),
		COALESCE(MAX(CASE WHEN out_at >= ? AND out_at < ? THEN out_at END), 0),
		COALESCE(SUM((in_at >= ? AND in_at < ?) OR (out_at >= ? AND out_at < ?)), 0)
		FROM ai_visits WHERE gate_id = ? AND vehicle_id IS NOT NULL GROUP BY vehicle_id`,
		from.UnixMilli(), to.UnixMilli(), from.UnixMilli(), to.UnixMilli(), from.UnixMilli(), to.UnixMilli(), from.UnixMilli(), to.UnixMilli(), gateID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type agg struct {
		inside      bool
		first, last int64
		visits      int
	}
	by := map[int64]agg{}
	for rows.Next() {
		var id int64
		var a agg
		if err := rows.Scan(&id, &a.inside, &a.first, &a.last, &a.visits); err != nil {
			return nil, err
		}
		by[id] = a
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]Roll, 0, len(fleet))
	for _, v := range fleet {
		a := by[v.ID]
		r := Roll{Vehicle: v, Inside: a.inside, Visits: a.visits}
		if a.first > 0 {
			r.FirstIn = time.UnixMilli(a.first).UTC()
		}
		if a.last > 0 {
			r.LastOut = time.UnixMilli(a.last).UTC()
		}
		out = append(out, r)
	}
	return out, nil
}

// ---- pruning ----

func (s *Store) maybePrune(ctx context.Context) {
	now := s.now()
	if now.Sub(s.prunedAt) < time.Hour {
		return
	}
	s.prunedAt = now
	_, _ = s.DB.ExecContext(ctx, `DELETE FROM ai_visits WHERE state <> 'inside' AND COALESCE(out_at, in_at) < ?`, now.Add(-retention).UnixMilli())
}
