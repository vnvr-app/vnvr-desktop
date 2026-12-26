package app

// The vehicle log of gates and car parks, the
// overview of AI features, and the AI pause switch.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/gate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/plate"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/violations"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/xlsx"
)

// writeFileAtomic writes dir/name through a temporary file.
func writeFileAtomic(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// SetGates attaches the vehicle log (nil: none on this core).
func (a *App) SetGates(s *gate.Store) { a.gates.Store(s) }

// gateHooks delivers the gates' webhooks.
var gateHooks = &gate.Sender{}

// sendGateHook queues event ev of visit v to g's webhook, if it wants it.
func (a *App) sendGateHook(ctx context.Context, g gate.Gate, v gate.Visit, ev string) {
	if !g.Webhook.Wants(ev) {
		return
	}
	body, id, err := a.gateHookBody(ctx, g, &v, ev)
	if err != nil {
		return
	}
	gateHooks.Enqueue(gate.Delivery{GateID: g.ID, ID: id, Event: ev, URL: g.Webhook.URL, Secret: g.Webhook.Secret, Body: body})
}

func (a *App) gateHookBody(ctx context.Context, g gate.Gate, v *gate.Visit, ev string) ([]byte, string, error) {
	id := gate.NewSecret()
	p := gate.Payload{Event: ev, Delivery: id, SentAt: time.Now().UTC(), Gate: gate.PayloadGate{ID: g.ID, Name: g.Name, Kind: g.Kind, Capacity: g.Capacity}}
	if v != nil {
		disp := ""
		if v.Plate != "" {
			disp = plate.Display(v.Plate, v.Class == "motorcycle")
		}
		p.Visit = gate.VisitPayload(*v, disp, func(deviceID string, channel int) string { return a.cameraName(ctx, deviceID, channel) })
		if g.Webhook.Pictures {
			if ps := a.plates.Load(); ps != nil {
				pid := v.InPlateID
				if ev == gate.EventOut && v.OutPlateID != 0 {
					pid = v.OutPlateID
				}
				if jpg, _ := ps.Pictures(ctx, pid); len(jpg) > 0 {
					p.Visit.PlateJPEG = base64.StdEncoding.EncodeToString(jpg)
				}
			}
		}
	}
	if gs := a.gates.Load(); gs != nil {
		if st, err := gs.Status(ctx, g, time.Now()); err == nil {
			ps := &gate.PayloadStatus{Inside: st.Inside}
			if g.Capacity > 0 {
				free := max(0, g.Capacity-st.Inside)
				ps.Free = &free
			}
			p.Status = ps
		}
	}
	b, err := json.Marshal(p)
	return b, id, err
}

// cameraName is a channel's name, else "CH<n>".
func (a *App) cameraName(ctx context.Context, deviceID string, channel int) string {
	if deviceID == "" {
		return ""
	}
	if d, _, _, err := a.loadDevice(ctx, deviceID); err == nil {
		if c, err := findChannel(d, channel); err == nil && c.Name != "" {
			return c.Name
		}
	}
	return fmt.Sprintf("CH%d", channel)
}

var errNoGates = rpc.NewError(rpc.CodeUnsupported, "The vehicle log is not available")

// RuleUnknownVehicle is the violation a gate raises for a vehicle that is
// not on the list (its rule id is "gate:<gate id>").
const RuleUnknownVehicle = "unknown_vehicle"

// recordGatePass hands a plate a lane camera read to the vehicle log, and
// raises an alert for an unknown vehicle where the gate asks for one.
func (a *App) recordGatePass(ctx context.Context, deviceID string, channel int, msg proto.Message, plateID int64) {
	gs := a.gates.Load()
	if gs == nil || ai.IsOff(ctx, a.d.Store, ai.ModuleVisits) {
		return
	}
	p := gate.Pass{DeviceID: deviceID, Channel: channel, Dir: msg.Dir, Plate: msg.Plate, Confidence: msg.PlateConfidence,
		Class: msg.Class, At: msg.Start, PlateID: plateID}
	for _, alt := range msg.PlateAlts {
		p.Alts = append(p.Alts, alt.Text)
	}
	outs, err := gs.Record(ctx, p)
	if err != nil {
		a.log.Warn("ai: gate pass not stored", "device", deviceID, "channel", channel, "err", err)
		return
	}
	changed := false
	for _, o := range outs {
		if o.Ignored {
			continue
		}
		changed = true
		if ev := gate.EventOf(o); ev != "" {
			a.sendGateHook(ctx, o.Gate, o.Visit, ev)
			a.visitAlert(ctx, o.Gate, o.Visit, ev, o.Unknown, deviceID, channel, msg.JPEG)
		}
		if o.Unknown && o.Gate.AlertUnknown {
			a.unknownVehicle(ctx, deviceID, channel, o, msg)
		}
	}
	if changed {
		a.notify(rpc.NotifyAIGates, struct{}{})
	}
}

// unknownVehicle stores an event and a violation, which alert rules and the
// violations list treat like any rule's.
func (a *App) unknownVehicle(ctx context.Context, deviceID string, channel int, o gate.Outcome, msg proto.Message) {
	if ai.IsOff(ctx, a.d.Store, ai.ModuleRules) {
		return
	}
	e := model.Event{DeviceID: deviceID, Channel: channel, Kind: model.EventViolation, Start: o.Visit.InAt, End: o.Visit.InAt,
		Raw: RuleUnknownVehicle, Source: model.SourceAI}
	stored, err := a.d.Store.PutEvent(ctx, e)
	if err != nil {
		a.log.Warn("ai: unknown vehicle event not stored", "err", err)
		return
	}
	if len(msg.JPEG) > 0 && a.saveEventPicture(ctx, stored.ID, msg.JPEG) {
		stored.Snapshot = true
	}
	if vs := a.violations.Load(); vs != nil {
		v := violations.Violation{DeviceID: deviceID, Channel: channel, EventID: stored.ID, RuleID: "gate:" + o.Gate.ID,
			RuleType: RuleUnknownVehicle, RuleName: o.Gate.Name, Class: msg.Class, Start: o.Visit.InAt, At: o.Visit.InAt,
			Detail: map[string]any{"plate": o.Visit.Plate, "gate": o.Gate.ID, "visit": o.Visit.ID}}
		if _, err := vs.Record(ctx, v, msg.JPEG); err != nil {
			a.log.Warn("ai: unknown vehicle not stored", "err", err)
		}
	}
	a.publishEvent(stored)
}

// saveEventPicture writes an event's picture as the AI manager does.
func (a *App) saveEventPicture(ctx context.Context, id int64, jpg []byte) bool {
	if a.d.EventDir == "" || id <= 0 || len(jpg) < 3 || jpg[0] != 0xFF || jpg[1] != 0xD8 {
		return false
	}
	if err := writeFileAtomic(a.d.EventDir, fmt.Sprintf("%d.jpg", id), jpg); err != nil {
		return false
	}
	return a.d.Store.SetEventSnapshot(ctx, id) == nil
}

func (a *App) registerGates(s *rpc.Server) {
	s.Handle(rpc.MethodAIGatesList, a.aiGatesList)
	s.Handle(rpc.MethodAIGatesSet, a.aiGatesSet)
	s.Handle(rpc.MethodAIGatesDelete, a.aiGatesDelete)
	s.Handle(rpc.MethodAIGatesRollCall, a.aiGatesRollCall)
	s.Handle(rpc.MethodAIVisitsList, a.aiVisitsList)
	s.Handle(rpc.MethodAIVisitsUpdate, a.aiVisitsUpdate)
	s.Handle(rpc.MethodAIVisitsExport, a.aiVisitsExport)
	s.Handle(rpc.MethodAIVehiclesList, a.aiVehiclesList)
	s.Handle(rpc.MethodAIVehiclesSet, a.aiVehiclesSet)
	s.Handle(rpc.MethodAIVehiclesDel, a.aiVehiclesDelete)
	s.Handle(rpc.MethodAIVehiclesExport, a.aiVehiclesExport)
	s.Handle(rpc.MethodAIVehiclesParse, a.aiVehiclesParse)
	s.Handle(rpc.MethodAIPause, a.aiPause)
	s.Handle(rpc.MethodAIVisitAlertsGet, a.aiVisitAlertsGet)
	s.Handle(rpc.MethodAIVisitAlertsSet, a.aiVisitAlertsSet)
	s.Handle(rpc.MethodAIModulesSet, a.aiModulesSet)
	s.Handle(rpc.MethodAIBackgroundSet, a.aiBackgroundSet)
	s.Handle(rpc.MethodAIGatesWebhookTest, a.aiGatesWebhookTest)
}

func gateErr(err error) error {
	switch {
	case errors.Is(err, gate.ErrInvalid):
		return invalid("Invalid parameters")
	case errors.Is(err, gate.ErrNotFound):
		return rpc.NewError(rpc.CodeNotFound, "Not found")
	}
	return mapErr(err)
}

func actorName(x *rpc.Session) string {
	if x != nil {
		if ac := x.Actor(); ac.Kind == rpc.ActorRemote && ac.Name != "" {
			return ac.Name
		}
	}
	return "local"
}

// gateProblems lists what keeps a gate's lanes from working: AI off, plate
// reading off, or a both-ways lane without a counting line.
func (a *App) gateProblems(ctx context.Context, g gate.Gate) []rpc.AIGateProblem {
	out := []rpc.AIGateProblem{}
	for _, l := range g.Lanes {
		cs, err := ai.GetSettings(ctx, a.d.Store, l.DeviceID, l.Channel)
		code := ""
		switch {
		case err != nil || !cs.Enabled:
			code = "ai_off"
		case !cs.Plates:
			code = "plates_off"
		case l.Role == gate.RoleBoth && !hasLine(cs):
			code = "no_line"
		}
		if code != "" {
			out = append(out, rpc.AIGateProblem{Code: code, DeviceID: l.DeviceID, Channel: l.Channel})
		}
	}
	return out
}

func hasLine(cs ai.ChannelSettings) bool {
	for _, z := range cs.Zones {
		if z.IsLine() {
			return true
		}
	}
	return false
}

func dayStart(now time.Time, offsetMin int) time.Time {
	loc := time.FixedZone("", offsetMin*60)
	l := now.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}

func (a *App) aiGatesList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIGatesListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.UTCOffsetMin < -14*60 || p.UTCOffsetMin > 14*60 {
		return nil, invalid("Invalid parameters")
	}
	list, err := gs.Gates(ctx)
	if err != nil {
		return nil, mapErr(err)
	}
	res := rpc.AIGatesListResult{Gates: []rpc.AIGateInfo{}, Paused: ai.Paused(ctx, a.d.Store)}
	day := dayStart(time.Now(), p.UTCOffsetMin)
	for _, g := range list {
		st, err := gs.Status(ctx, g, day)
		if err != nil {
			return nil, mapErr(err)
		}
		info := rpc.AIGateInfo{Gate: g.Redacted(), Status: st, Problems: a.gateProblems(ctx, g)}
		if g.Webhook != nil {
			ws := gateHooks.Status(g.ID)
			info.WebhookStatus = &ws
		}
		res.Gates = append(res.Gates, info)
	}
	return res, nil
}

func (a *App) aiGatesSet(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIGatesSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	ok := func(deviceID string, channel int) bool { return a.aiChannel(ctx, deviceID, channel) == nil }
	if err := p.Gate.Check(ok); err != nil {
		return nil, gateErr(err)
	}
	if w := p.Gate.Webhook; w != nil && w.Enabled && w.URL != "" {
		// Passes and plate pictures would go to an address not used before.
		old, err := gs.Gate(ctx, p.Gate.ID)
		if err != nil || old.Webhook == nil || !old.Webhook.Enabled || old.Webhook.URL != w.URL {
			if err := x.Confirm(rpc.MethodAIGatesSet); err != nil {
				return nil, err
			}
		}
	}
	if p.TurnOnPlates {
		for _, l := range p.Gate.Lanes {
			cs, err := ai.GetSettings(ctx, a.d.Store, l.DeviceID, l.Channel)
			if err != nil {
				return nil, mapErr(err)
			}
			if cs.Enabled && cs.Plates {
				continue
			}
			cs.Enabled, cs.Plates = true, true
			if err := ai.PutSettings(ctx, a.d.Store, l.DeviceID, l.Channel, cs); err != nil {
				return nil, invalid("Invalid parameters")
			}
		}
		if a.ai != nil {
			a.ai.Changed()
		}
	}
	g, err := gs.PutGate(ctx, p.Gate)
	if err != nil {
		return nil, gateErr(err)
	}
	a.notify(rpc.NotifyAIGates, struct{}{})
	return rpc.AIGateInfo{Gate: g.Redacted(), Problems: a.gateProblems(ctx, g)}, nil
}

// aiGatesWebhookTest posts a test event with the settings given (saved or
// not); an empty secret uses the gate's stored one.
func (a *App) aiGatesWebhookTest(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIGatesWebhookTestParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	w := p.Webhook
	w.Enabled = true
	if err := w.Check(); err != nil || w.URL == "" {
		return nil, invalid("Invalid parameters")
	}
	g := gate.Gate{ID: "test", Name: "Test", Kind: gate.KindDepot}
	if p.GateID != "" {
		old, err := gs.Gate(ctx, p.GateID)
		if err != nil {
			return nil, gateErr(err)
		}
		g = old
		if w.Secret == "" && old.Webhook != nil {
			w.Secret = old.Webhook.Secret
		}
	}
	g.Webhook = &w
	body, id, err := a.gateHookBody(ctx, g, nil, gate.EventTest)
	if err != nil {
		return nil, mapErr(err)
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return gateHooks.Post(tctx, gate.Delivery{GateID: g.ID, ID: id, Event: gate.EventTest, URL: w.URL, Secret: w.Secret, Body: body}), nil
}

func (a *App) aiGatesDelete(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIGateIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := gs.DeleteGate(ctx, p.ID); err != nil {
		return nil, gateErr(err)
	}
	a.notify(rpc.NotifyAIGates, struct{}{})
	return struct{}{}, nil
}

func (a *App) aiGatesRollCall(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIGatesRollCallParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !p.To.After(p.From) || p.To.Sub(p.From) > 32*24*time.Hour {
		return nil, invalid("Invalid parameters")
	}
	if _, err := gs.Gate(ctx, p.GateID); err != nil {
		return nil, gateErr(err)
	}
	rolls, err := gs.RollCall(ctx, p.GateID, p.From, p.To)
	if err != nil {
		return nil, mapErr(err)
	}
	return rpc.AIGatesRollCallResult{Vehicles: rolls}, nil
}

func (a *App) aiVisitsList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIVisitsListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := p.Query.Check(500); err != nil {
		return nil, gateErr(err)
	}
	if _, err := gs.Gate(ctx, p.GateID); err != nil {
		return nil, gateErr(err)
	}
	vs, err := gs.List(ctx, p.Query)
	if err != nil {
		return nil, mapErr(err)
	}
	res := rpc.AIVisitsListResult{Visits: make([]rpc.AIVisit, 0, len(vs))}
	ps := a.plates.Load()
	for _, v := range vs {
		x := rpc.AIVisit{Visit: v}
		if p.Pictures && ps != nil {
			x.InPlateJPEG, x.InVehicleJPEG = ps.Pictures(ctx, v.InPlateID)
			x.OutPlateJPEG, x.OutVehicleJPEG = ps.Pictures(ctx, v.OutPlateID)
		}
		res.Visits = append(res.Visits, x)
	}
	return res, nil
}

func (a *App) aiVisitsUpdate(ctx context.Context, x *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIVisitsUpdateParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	var v gate.Visit
	var err error
	switch {
	case p.Close && p.Plate == "":
		v, err = gs.Close(ctx, p.ID, p.Note, actorName(x))
		if err == nil {
			if g, gerr := gs.Gate(ctx, v.GateID); gerr == nil {
				a.sendGateHook(ctx, g, v, gate.EventClosed)
			}
		}
	case !p.Close && p.Plate != "":
		v, err = gs.SetPlate(ctx, p.ID, p.Plate)
	default:
		return nil, invalid("Invalid parameters")
	}
	if err != nil {
		return nil, gateErr(err)
	}
	a.notify(rpc.NotifyAIGates, struct{}{})
	return v, nil
}

// maxExport is the most rows one CSV holds.
const maxExport = 50000

func (a *App) aiVisitsExport(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIVisitsExportParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Limit == 0 {
		p.Limit = maxExport
	}
	if err := p.Query.Check(maxExport); err != nil || p.UTCOffsetMin < -14*60 || p.UTCOffsetMin > 14*60 || !exportFormat(p.Format) {
		return nil, invalid("Invalid parameters")
	}
	g, err := gs.Gate(ctx, p.GateID)
	if err != nil {
		return nil, gateErr(err)
	}
	vs, err := gs.List(ctx, p.Query)
	if err != nil {
		return nil, mapErr(err)
	}
	loc := time.FixedZone("", p.UTCOffsetMin*60)
	names := map[string]string{}
	camName := func(id string, ch int) string {
		if id == "" {
			return ""
		}
		k := id + ":" + strconv.Itoa(ch)
		if n, ok := names[k]; ok {
			return n
		}
		n := fmt.Sprintf("CH%d", ch)
		if d, _, _, err := a.loadDevice(ctx, id); err == nil {
			if c, err := findChannel(d, ch); err == nil && c.Name != "" {
				n = c.Name
			}
		}
		names[k] = n
		return n
	}
	at := func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.In(loc).Format("2006-01-02 15:04:05")
	}
	header := []string{"id", "plate", "vehicle", "group", "class", "in", "in_camera", "out", "out_camera", "minutes", "state", "match", "note"}
	name := fmt.Sprintf("vnvr-%s-%s", g.ID, time.Now().In(loc).Format("20060102-1504"))
	if p.Format == rpc.FormatXLSX {
		rows := [][]xlsx.Cell{labelRow(header, p.Labels)}
		word := func(s string) string {
			if w := strings.TrimSpace(p.Words[s]); w != "" && len(w) <= 80 {
				return w
			}
			return s
		}
		for _, v := range vs {
			disp := ""
			if v.Plate != "" {
				disp = plate.Display(v.Plate, v.Class == "motorcycle")
			}
			row := []xlsx.Cell{xlsx.N(float64(v.ID)), xlsx.T(disp), xlsx.T(v.VehicleName), xlsx.T(v.Group), xlsx.T(word(v.Class)),
				xlsx.T(at(v.InAt)), xlsx.T(camName(v.InDevice, v.InChannel)), xlsx.T(at(v.OutAt)), xlsx.T(camName(v.OutDevice, v.OutChannel)), {},
				xlsx.T(word(v.State)), xlsx.N(v.Match), xlsx.T(v.Note)}
			if !v.InAt.IsZero() && !v.OutAt.IsZero() {
				row[9] = xlsx.N(float64(int(v.OutAt.Sub(v.InAt).Minutes())))
			}
			rows = append(rows, row)
		}
		b, err := workbook(g.Name, rows)
		if err != nil {
			return nil, err
		}
		return rpc.AIVisitsExportResult{Filename: name + ".xlsx", XLSX: b, Rows: len(vs)}, nil
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	_ = w.Write(header)
	for _, v := range vs {
		mins := ""
		if !v.InAt.IsZero() && !v.OutAt.IsZero() {
			mins = strconv.Itoa(int(v.OutAt.Sub(v.InAt).Minutes()))
		}
		disp := ""
		if v.Plate != "" {
			disp = plate.Display(v.Plate, v.Class == "motorcycle")
		}
		_ = w.Write([]string{strconv.FormatInt(v.ID, 10), csvSafe(disp), csvSafe(v.VehicleName), csvSafe(v.Group), v.Class,
			at(v.InAt), csvSafe(camName(v.InDevice, v.InChannel)), at(v.OutAt), csvSafe(camName(v.OutDevice, v.OutChannel)),
			mins, v.State, strconv.FormatFloat(v.Match, 'f', -1, 64), csvSafe(v.Note)})
	}
	w.Flush()
	return rpc.AIVisitsExportResult{Filename: name + ".csv", CSV: buf.String(), Rows: len(vs)}, nil
}

func exportFormat(f string) bool { return f == "" || f == rpc.FormatCSV || f == rpc.FormatXLSX }

// labelRow is the header row: the user's labels when there is one for every
// column, else the fixed English names.
func labelRow(keys, labels []string) []xlsx.Cell {
	row := make([]xlsx.Cell, len(keys))
	for i, k := range keys {
		row[i] = xlsx.T(k)
		if len(labels) == len(keys) {
			if l := strings.TrimSpace(labels[i]); l != "" && len(l) <= 80 {
				row[i] = xlsx.T(l)
			}
		}
	}
	return row
}

// workbook writes rows as an .xlsx file, base64.
func workbook(sheet string, rows [][]xlsx.Cell) (string, error) {
	var buf bytes.Buffer
	if err := xlsx.Write(&buf, sheet, rows); err != nil {
		return "", fmt.Errorf("workbook: %w", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// csvSafe keeps a spreadsheet from running a cell as a formula.
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (a *App) aiVehiclesList(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIVehiclesListParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	vs, err := gs.Vehicles(ctx, p.Query)
	if err != nil {
		return nil, mapErr(err)
	}
	return rpc.AIVehiclesListResult{Vehicles: vs}, nil
}

func (a *App) aiVehiclesSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIVehiclesSetParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	added, updated, err := gs.PutVehicles(ctx, p.Vehicles)
	if err != nil {
		return nil, gateErr(err)
	}
	return rpc.AIVehiclesSetResult{Added: added, Updated: updated}, nil
}

// vehicleCols are the columns of the vehicle list file, in order.
var vehicleCols = []string{"plate", "name", "group", "note"}

func (a *App) aiVehiclesExport(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIVehiclesExportParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !exportFormat(p.Format) {
		return nil, invalid("Invalid parameters")
	}
	var vs []gate.Vehicle
	if p.Template {
		vs = []gate.Vehicle{{Plate: "51F12345", Name: "Xe 05", Group: "Tải nặng"}, {Plate: "59X312345", Name: "Xe máy 01", Group: "Giao hàng", Note: "Ca sáng"}}
	} else {
		var err error
		if vs, err = gs.Vehicles(ctx, ""); err != nil {
			return nil, mapErr(err)
		}
	}
	base := "vnvr-vehicles-" + time.Now().Format("20060102")
	if p.Template {
		base = "vnvr-vehicles-template"
	}
	if p.Format == rpc.FormatXLSX {
		rows := [][]xlsx.Cell{labelRow(vehicleCols, p.Labels)}
		for _, v := range vs {
			rows = append(rows, []xlsx.Cell{xlsx.T(plate.Display(v.Plate, false)), xlsx.T(v.Name), xlsx.T(v.Group), xlsx.T(v.Note)})
		}
		b, err := workbook("Vehicles", rows)
		if err != nil {
			return nil, err
		}
		return rpc.AIVisitsExportResult{Filename: base + ".xlsx", XLSX: b, Rows: len(vs)}, nil
	}
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	hdr := labelRow(vehicleCols, p.Labels)
	_ = w.Write([]string{hdr[0].Text, hdr[1].Text, hdr[2].Text, hdr[3].Text})
	for _, v := range vs {
		_ = w.Write([]string{plate.Display(v.Plate, false), csvSafe(v.Name), csvSafe(v.Group), csvSafe(v.Note)})
	}
	w.Flush()
	return rpc.AIVisitsExportResult{Filename: base + ".csv", CSV: buf.String(), Rows: len(vs)}, nil
}

// errOldExcel: an .xls file, which VNVR does not read.
var errOldExcel = invalid("Save the file as .xlsx or .csv in your spreadsheet, then pick it again")

func (a *App) aiVehiclesParse(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIVehiclesParseParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(p.Data)
	if err != nil || len(data) == 0 || len(data) > xlsx.MaxFile {
		return nil, invalid("Invalid parameters")
	}
	var cells [][]string
	switch strings.ToLower(filepath.Ext(p.Name)) {
	case ".xlsx":
		if cells, err = xlsx.Read(data); err != nil {
			return nil, invalid("The file could not be read as a spreadsheet")
		}
	case ".xls":
		return nil, errOldExcel
	default: // .csv, .txt, .tsv
		if cells, err = readDelimited(data); err != nil {
			return nil, invalid("The file could not be read as a spreadsheet")
		}
	}
	return parseVehicleRows(cells), nil
}

// readDelimited reads CSV or tab-separated text, sniffing the separator
// from the first line (Excel in Vietnamese saves CSV with ";").
func readDelimited(b []byte) ([][]string, error) {
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	first := string(b)
	if i := strings.IndexAny(first, "\r\n"); i >= 0 {
		first = first[:i]
	}
	r := csv.NewReader(bytes.NewReader(b))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	switch {
	case strings.Contains(first, "\t"):
		r.Comma = '\t'
	case strings.Count(first, ";") > strings.Count(first, ","):
		r.Comma = ';'
	}
	var out [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(out) >= xlsx.MaxRows {
			break
		}
		out = append(out, rec)
	}
	return out, nil
}

// parseVehicleRows reads plate, name, group, note. A first row that is not a
// plate is a header; its words pick the columns (in English or Vietnamese),
// so a sheet with its own column order still imports.
func parseVehicleRows(cells [][]string) rpc.AIVehiclesParseResult {
	col := map[string]int{"plate": 0, "name": 1, "group": 2, "note": 3}
	res := rpc.AIVehiclesParseResult{Rows: []rpc.ParsedVehicle{}}
	start := 0
	for start < len(cells) && blankRow(cells[start]) {
		start++
	}
	if start < len(cells) && !plateLike(cellAt(cells[start], 0)) {
		res.Header = true
		if m := headerCols(cells[start]); m != nil {
			col = m
		}
		start++
	}
	seen := map[string]int{}
	for i := start; i < len(cells); i++ {
		row := cells[i]
		if blankRow(row) {
			continue
		}
		pl := plate.Normalize(cellAt(row, col["plate"]))
		if !plateLike(pl) {
			res.Bad = append(res.Bad, i+1)
			continue
		}
		v := rpc.ParsedVehicle{Line: i + 1, Plate: pl, Name: clipRunes(cellAt(row, col["name"]), gate.MaxName),
			Group: clipRunes(cellAt(row, col["group"]), gate.MaxName), Note: clipRunes(cellAt(row, col["note"]), 200)}
		if at, ok := seen[pl]; ok {
			res.Rows[at] = v
			continue
		}
		if len(res.Rows) >= gate.MaxVehicles {
			res.Bad = append(res.Bad, i+1)
			continue
		}
		seen[pl] = len(res.Rows)
		res.Rows = append(res.Rows, v)
	}
	return res
}

func plateLike(s string) bool {
	p := plate.Normalize(s)
	return len(p) >= 4 && len(p) <= 12 && strings.ContainsAny(p, "0123456789")
}

func cellAt(row []string, i int) string {
	if i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(row[i], "'"))
}

func blankRow(row []string) bool {
	for _, c := range row {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// headerCols maps header words to columns; nil when no plate column is named.
func headerCols(row []string) map[string]int {
	words := map[string][]string{
		"plate": {"plate", "biển", "bien", "bks", "số xe", "license", "licence"},
		"name":  {"name", "tên", "ten", "vehicle", "xe"},
		"group": {"group", "nhóm", "nhom", "loại", "loai", "đội", "doi"},
		"note":  {"note", "ghi chú", "ghi chu", "notes", "mô tả"},
	}
	m := map[string]int{"plate": -1, "name": -1, "group": -1, "note": -1}
	for _, k := range []string{"plate", "group", "note", "name"} {
		for i, c := range row {
			h := strings.ToLower(strings.TrimSpace(c))
			if h == "" {
				continue
			}
			taken := false
			for _, j := range m {
				if j == i {
					taken = true
				}
			}
			if taken {
				continue
			}
			for _, w := range words[k] {
				if strings.Contains(h, w) {
					m[k] = i
					break
				}
			}
			if m[k] >= 0 {
				break
			}
		}
	}
	if m["plate"] < 0 {
		return nil
	}
	return m
}

func (a *App) aiVehiclesDelete(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	gs := a.gates.Load()
	if gs == nil {
		return nil, errNoGates
	}
	var p rpc.AIVehicleIDParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if err := gs.DeleteVehicle(ctx, p.ID); err != nil {
		return nil, gateErr(err)
	}
	return struct{}{}, nil
}

// ---- pause and features ----

func (a *App) aiPause(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIPauseParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	v := "0"
	if p.Paused {
		v = "1"
	}
	if err := a.d.Store.SetSetting(ctx, ai.PausedKey, v); err != nil {
		return nil, mapErr(err)
	}
	if a.ai != nil {
		a.ai.Changed()
	}
	a.NotifyAIStatus()
	return a.aiStatusNow(ctx)
}

// aiModulesSet switches one kind of monitoring on or off for every camera.
func (a *App) aiModulesSet(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.AIModuleParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if !slices.Contains(ai.Modules, p.Module) {
		return nil, invalid("Invalid parameters")
	}
	if err := ai.SetModule(ctx, a.d.Store, p.Module, p.On); err != nil {
		return nil, mapErr(err)
	}
	if a.ai != nil {
		a.ai.Changed()
	}
	a.NotifyAIStatus()
	return a.aiStatusNow(ctx)
}

// aiFeatures sums what the channels' settings turn on, and the gates.
func (a *App) aiFeatures(ctx context.Context, chans []rpc.AIChannelState) []rpc.AIFeature {
	f := map[string]*rpc.AIFeature{}
	order := []string{"detect", "count", "rules", "plates", "gates", "people"}
	for _, id := range order {
		f[id] = &rpc.AIFeature{ID: id}
	}
	add := func(id string, c rpc.AIChannelState) {
		f[id].Cameras++
		if c.Running {
			f[id].Running++
		} else if c.Error != "" {
			f[id].Problems++
		}
	}
	for _, c := range chans {
		add("detect", c)
		if c.Lines > 0 {
			add("count", c)
		}
		if c.Rules > 0 {
			add("rules", c)
		}
		if c.ReadPlates {
			add("plates", c)
		}
		if c.KnownPeople {
			add("people", c)
		}
	}
	if gs := a.gates.Load(); gs != nil {
		if list, err := gs.Gates(ctx); err == nil {
			running := map[string]bool{}
			for _, c := range chans {
				if c.Running {
					running[c.DeviceID+":"+strconv.Itoa(c.Channel)] = true
				}
			}
			for _, g := range list {
				if !g.Enabled {
					continue
				}
				f["gates"].Cameras++
				ok := len(a.gateProblems(ctx, g)) == 0
				for _, l := range g.Lanes {
					ok = ok && running[l.DeviceID+":"+strconv.Itoa(l.Channel)]
				}
				if ok {
					f["gates"].Running++
				} else {
					f["gates"].Problems++
				}
			}
		}
	}
	out := make([]rpc.AIFeature, 0, len(order))
	for _, id := range order {
		out = append(out, *f[id])
	}
	return out
}
