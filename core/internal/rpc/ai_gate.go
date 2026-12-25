package rpc

import (
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/gate"
)

// The vehicle log of gates and car parks. Only
// on this computer for now: a Hub user limited to some cameras must not see
// every gate.
const (
	MethodAIGatesList      = "ai.gates.list"
	MethodAIGatesSet       = "ai.gates.set"
	MethodAIGatesDelete    = "ai.gates.delete"
	MethodAIGatesRollCall  = "ai.gates.rollcall"
	MethodAIVisitsList     = "ai.visits.list"
	MethodAIVisitsUpdate   = "ai.visits.update"
	MethodAIVisitsExport   = "ai.visits.export"
	MethodAIVehiclesList   = "ai.vehicles.list"
	MethodAIVehiclesSet    = "ai.vehicles.set"
	MethodAIVehiclesDel    = "ai.vehicles.delete"
	MethodAIVehiclesExport = "ai.vehicles.export"
	MethodAIVehiclesParse  = "ai.vehicles.parse"
	// MethodAIGatesWebhookTest posts a test event to a webhook.
	MethodAIGatesWebhookTest = "ai.gates.webhook.test"
	// NotifyAIGates says the vehicle log changed (a pass, an edit); the
	// UI reads it again.
	NotifyAIGates = "ai.gates.changed"
)

// AIGatesListParams: UTCOffsetMin places "today" (minutes east of UTC).
type AIGatesListParams struct {
	UTCOffsetMin int `json:"utcOffsetMin"`
}

// AIGateInfo is a gate with its situation and problems.
type AIGateInfo struct {
	gate.Gate
	Status gate.Status `json:"status"`
	// Problems: "plates_off" (a lane does not read plates), "ai_off" (a
	// lane's AI is off), "no_line" (a both-ways lane has no counting line),
	// each with the camera.
	Problems []AIGateProblem `json:"problems"`
	// Webhook is what the last deliveries did (with a webhook only).
	WebhookStatus *gate.WebhookStatus `json:"webhookStatus,omitempty"`
}

// AIGateProblem is one thing that keeps a gate from working fully.
type AIGateProblem struct {
	Code     string `json:"code"`
	DeviceID string `json:"deviceId"`
	Channel  int    `json:"channel"`
}

type AIGatesListResult struct {
	Gates []AIGateInfo `json:"gates"`
	// Paused: AI is paused on this computer (ai.pause).
	Paused bool `json:"paused"`
}

// AIGatesSetParams adds or replaces a gate. TurnOnPlates also turns on AI
// and plate reading on its lane cameras (the UI asks first).
type AIGatesSetParams struct {
	Gate         gate.Gate `json:"gate"`
	TurnOnPlates bool      `json:"turnOnPlates,omitempty"`
}

type AIGateIDParams struct {
	ID string `json:"id"`
}

type AIGatesRollCallParams struct {
	GateID string    `json:"gateId"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
}

type AIGatesRollCallResult struct {
	Vehicles []gate.Roll `json:"vehicles"`
}

// AIVisitsListParams: Pictures adds small plate/vehicle pictures (base64)
// of the entry and the exit.
type AIVisitsListParams struct {
	gate.Query
	Pictures bool `json:"pictures,omitempty"`
}

// AIVisit is a visit with its pictures.
type AIVisit struct {
	gate.Visit
	InPlateJPEG    []byte `json:"inPlateJpeg,omitempty"`
	InVehicleJPEG  []byte `json:"inVehicleJpeg,omitempty"`
	OutPlateJPEG   []byte `json:"outPlateJpeg,omitempty"`
	OutVehicleJPEG []byte `json:"outVehicleJpeg,omitempty"`
}

type AIVisitsListResult struct {
	Visits []AIVisit `json:"visits"`
}

// AIVisitsUpdateParams corrects a plate, or closes a visit inside by hand.
type AIVisitsUpdateParams struct {
	ID    int64  `json:"id"`
	Plate string `json:"plate,omitempty"`
	Close bool   `json:"close,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Export formats.
const (
	FormatCSV  = "csv"
	FormatXLSX = "xlsx"
)

// AIVisitsExportParams: a list query as CSV (default) or an Excel workbook;
// UTCOffsetMin writes local times. Labels, when given, are the column
// headers in the user's language (as many as the columns; the CSV keeps
// its fixed English headers for software that reads it).
type AIVisitsExportParams struct {
	gate.Query
	UTCOffsetMin int      `json:"utcOffsetMin"`
	Format       string   `json:"format,omitempty"`
	Labels       []string `json:"labels,omitempty"`
	// Words writes the class and state codes ("car", "inside") in the
	// user's language in the Excel file.
	Words map[string]string `json:"words,omitempty"`
}

type AIVisitsExportResult struct {
	Filename string `json:"filename"`
	// CSV is UTF-8 with a BOM, so Excel shows Vietnamese right.
	CSV string `json:"csv,omitempty"`
	// XLSX is the workbook, base64.
	XLSX string `json:"xlsx,omitempty"`
	Rows int    `json:"rows"`
}

// AIVehiclesExportParams: the vehicle list, or with Template only the
// header and two example rows, as a file to fill in and import.
type AIVehiclesExportParams struct {
	Format   string   `json:"format,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	Template bool     `json:"template,omitempty"`
}

// AIVehiclesParseParams: a CSV or Excel file the user picked, base64. The
// core only reads it; the UI shows the rows to check before ai.vehicles.set.
type AIVehiclesParseParams struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// ParsedVehicle is one row read from a file; Line is its row in the file.
type ParsedVehicle struct {
	Line  int    `json:"line"`
	Plate string `json:"plate"`
	Name  string `json:"name,omitempty"`
	Group string `json:"group,omitempty"`
	Note  string `json:"note,omitempty"`
}

type AIVehiclesParseResult struct {
	Rows []ParsedVehicle `json:"rows"`
	// Bad lists the rows with no usable plate (1-based, as in the file).
	Bad []int `json:"bad,omitempty"`
	// Header: the first row was read as column names.
	Header bool `json:"header,omitempty"`
}

type AIVehiclesListParams struct {
	Query string `json:"query,omitempty"`
}

type AIVehiclesListResult struct {
	Vehicles []gate.Vehicle `json:"vehicles"`
}

// AIVehiclesSetParams adds vehicles or updates those whose plate is known
// (one vehicle from the form, many pasted from a spreadsheet).
type AIVehiclesSetParams struct {
	Vehicles []gate.Vehicle `json:"vehicles"`
}

type AIVehiclesSetResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
}

type AIVehicleIDParams struct {
	ID int64 `json:"id"`
}

// AIGatesWebhookTestParams: a webhook to try, for a saved gate or not.
type AIGatesWebhookTestParams struct {
	GateID  string       `json:"gateId,omitempty"`
	Webhook gate.Webhook `json:"webhook"`
}

// What happens when a vehicle goes in or out, for the whole computer.
const (
	MethodAIVisitAlertsGet = "ai.visits.alerts.get"
	MethodAIVisitAlertsSet = "ai.visits.alerts.set"
)

// AIVisitAlerts chooses which passes are told about and how. All false (the
// start): nothing.
type AIVisitAlerts struct {
	In       bool `json:"in"`
	Out      bool `json:"out"`
	Unknown  bool `json:"unknown"`
	Overstay bool `json:"overstay"`
	// Notice shows it in the notification centre, Message sends it to every
	// provider that is on, with the vehicle's picture when Picture.
	Notice  bool `json:"notice"`
	Message bool `json:"message"`
	Picture bool `json:"picture"`
	// Schedule is "" (always) or 168 cells of 'a' or '-'.
	Schedule string `json:"schedule,omitempty"`
}
