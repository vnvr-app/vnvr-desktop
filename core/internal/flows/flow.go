// Package flows runs the scenarios a user draws: an event on a camera, then
// checks that branch, then actions. It knows nothing about cameras, bots or
// models: those come in through Deps, events through Engine's methods.
package flows

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vnvr-app/vnvr-desktop/core/internal/speech"

	"github.com/vnvr-app/vnvr-desktop/core/internal/pybox"
)

// Limits.
const (
	MaxFlows = 50
	MaxNodes = 60
	MaxEdges = 120
	MaxCams  = 64
	MaxName  = 60
	MaxText  = 1000
	// How long and how often is the user's choice; these only keep sums sane.
	maxSecs  = 366 * 86400
	maxRetry = 1000
)

// ErrInvalid: the flow is not one the editor can make, and is not stored.
var ErrInvalid = errors.New("invalid scenario")

// Block types.
const (
	Start  = "start"
	See    = "see"
	Behave = "behave"
	Plate  = "plate"
	Device = "device"
	Clock  = "clock"
	Call   = "call"
	Face   = "face"
	Ask    = "ask"
	List   = "list"
	Hours  = "hours"
	Snap   = "snap"
	Zalo   = "zalo"
	Tele   = "tele"
	Notice = "notice"
	Hook   = "hook"
	Mark   = "mark"
	Speak  = "speak"
	Wait   = "wait"
	Once   = "once"
	API    = "http"
	Python = "python"
	Cond   = "cond"
	End    = "end"

	// ZaloChat sends as a personal Zalo account; Zalo is a bot.
	ZaloChat = "zchat"
)

// Outputs of a block. Out is the only one of a block that does not branch.
const (
	Out      = "out"
	Yes      = "yes"
	No       = "no"
	Unsure   = "unsure"
	Known    = "known"
	Stranger = "stranger"
)

// Values of Cfg.Busy.
const (
	BusySkip  = "skip"
	BusyQueue = "queue"
	BusyBoth  = "both"
)

// Values of Cfg.Kind on a Device block.
const (
	DeviceLoss   = "loss"
	DeviceTamper = "tamper"
	DeviceMotion = "motion"
)

// Values of Cfg.Where on a Speak block.
const (
	OnComputer = "computer" // the speakers of the computer VNVR runs on
	OnRemote   = "remote"   // another system, called at Cfg.URL
)

// Cam is one channel of a device.
type Cam struct {
	Device  string `json:"device"`
	Channel int    `json:"channel"`
}

// Cfg is the settings of a block; each type uses its own fields.
type Cfg struct {
	// Start.
	Cams []Cam  `json:"cams,omitempty"`
	Rest int    `json:"rest,omitempty"` // seconds between two runs on one camera
	Busy string `json:"busy,omitempty"`
	// Alarm also tells every linked chat of Identity, an account of Tele, Zalo or
	// ZaloChat, when a block fails.
	Alarm string `json:"alarm,omitempty"`
	// Start (both empty: all day) and Hours: "HH:MM", local time.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// See and Behave. Zone is a zone id of the camera.
	Class string `json:"class,omitempty"`
	Zone  string `json:"zone,omitempty"`
	Hold  int    `json:"hold,omitempty"` // seconds in view
	Rule  string `json:"rule,omitempty"`
	// Device.
	Kind string `json:"kind,omitempty"`
	// Clock: every so many seconds, or, with At ("HH:MM"), at that time on
	// Days (0 is Sunday; empty: every day).
	Every int    `json:"every,omitempty"`
	At    string `json:"at,omitempty"`
	Days  []int  `json:"days,omitempty"`
	// Face: ids of enrolled people (empty: everybody saved), and how long to
	// wait for a clear face, in seconds.
	People []string `json:"people,omitempty"`
	Wait   int      `json:"wait,omitempty"`
	// Ask.
	Service  string `json:"service,omitempty"`
	Question string `json:"question,omitempty"`
	Fail     string `json:"fail,omitempty"`
	// List: a group of the vehicle list (empty: every listed vehicle).
	Group string `json:"group,omitempty"`
	// Snap: nil is the camera of the event. Object cuts to what was seen.
	Cam    *Cam `json:"cam,omitempty"`
	Object bool `json:"object,omitempty"`
	// Zalo, Tele and ZaloChat: the account to send from (Settings,
	// Notifications). Empty: the only bot versions before had, if still there.
	Identity string `json:"identity,omitempty"`
	// Its chat ids. Nobody gets a message unless chosen here. With Alarm, those
	// that are told when a step fails.
	Chats   []string `json:"chats,omitempty"`
	Text    string   `json:"text,omitempty"`
	Picture bool     `json:"picture,omitempty"`
	Loud    bool     `json:"loud,omitempty"`
	URL     string   `json:"url,omitempty"`
	Label   string   `json:"label,omitempty"`
	// Speak: Text is read aloud.
	Where  string `json:"where,omitempty"`
	Volume int    `json:"volume,omitempty"` // percent
	// Voice and Rate (percent of the usual speed) on this computer; empty and
	// 0: as set for the whole app.
	Voice string `json:"voice,omitempty"`
	Rate  int    `json:"rate,omitempty"`
	// Wait: how long, in seconds. Once: goes on as yes once in Gap seconds on
	// each camera, else as no.
	Secs int `json:"secs,omitempty"`
	Gap  int `json:"gap,omitempty"`
	// Blocks that Call: seconds one try may take (0: as long as the service
	// itself allows), and how often a failed one is tried again.
	Limit int `json:"limit,omitempty"`
	Retry int `json:"retry,omitempty"`
	// API: the request. Address, parameters, header values and body may hold
	// tokens. Pick is the part of a JSON answer to keep ("data.0.name").
	Method  string `json:"method,omitempty"`
	Query   []Pair `json:"query,omitempty"`
	Headers []Pair `json:"headers,omitempty"`
	Auth    string `json:"auth,omitempty"`
	User    string `json:"user,omitempty"`
	Secret  string `json:"secret,omitempty"`
	Body    string `json:"body,omitempty"`
	Raw     string `json:"raw,omitempty"`
	Fields  []Pair `json:"fields,omitempty"`
	Pick    string `json:"pick,omitempty"`
	// SelfSigned: an address at home may have a certificate nobody vouches for.
	SelfSigned bool `json:"selfSigned,omitempty"`
	// Call: the secret part of the address others call. Pick as for API.
	Key string `json:"key,omitempty"`
	// Python: Code defines run(data). Data holds Fields and, with Picture, the
	// picture. Key names the folder of the block; Internet lets it out,
	// to Hosts and what is under them, or to any site with "*".
	Code     string   `json:"code,omitempty"`
	Packages []string `json:"packages,omitempty"`
	Internet bool     `json:"internet,omitempty"`
	Hosts    []string `json:"hosts,omitempty"`
	// Repo is a project from GitHub that Code can import from.
	Repo *pybox.Repo `json:"repo,omitempty"`
	// Cond: Left names a token whose value is compared with Value; with reply
	// and data, Pick is the part of it.
	Left  string `json:"left,omitempty"`
	Op    string `json:"op,omitempty"`
	Value string `json:"value,omitempty"`
}

// Node is one block on the canvas.
type Node struct {
	ID   string  `json:"id"`
	Type string  `json:"type"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Cfg  Cfg     `json:"cfg"`
	// Off: the user switched the block off. An event block then starts
	// nothing; any other is passed over, along its main output.
	Off bool `json:"off,omitempty"`
}

// UsesPlate reports whether the block works with the licence plate.
func (n *Node) UsesPlate() bool {
	return n.Type == List || strings.Contains(n.texts(), "{plate}")
}

// Calls reports whether the block asks something outside VNVR, which may be
// slow or fail.
func (n *Node) Calls() bool {
	return oneOf(n.Type, Ask, Snap, Zalo, Tele, ZaloChat, Hook, API, Python) || n.Type == Speak && n.Cfg.Where == OnRemote
}

// Edge joins an output of a block to another block.
type Edge struct {
	ID   string `json:"id"`
	From string `json:"from"`
	Port string `json:"port"`
	To   string `json:"to"`
}

// Flow is one scenario.
type Flow struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Icon    string    `json:"icon,omitempty"`
	On      bool      `json:"on"`
	Nodes   []Node    `json:"nodes"`
	Edges   []Edge    `json:"edges"`
	Updated time.Time `json:"updated,omitzero"`
}

type block struct {
	event, check, action bool
	ports                []string
	main                 string // the output a block switched off goes on from; default the first
}

var blocks = map[string]block{
	Start:  {ports: []string{Out}},
	See:    {event: true, check: true, ports: []string{Yes, No}},
	Behave: {event: true, ports: []string{Yes}},
	Plate:  {event: true, ports: []string{Yes}},
	Device: {event: true, ports: []string{Yes}},
	Clock:  {event: true, ports: []string{Yes}},
	Call:   {event: true, ports: []string{Yes}},
	Face:   {check: true, ports: []string{Known, Stranger, Unsure}, main: Stranger},
	Ask:    {check: true, ports: []string{Yes, No, Unsure}},
	List:   {check: true, ports: []string{Yes, No}, main: No},
	Hours:  {check: true, ports: []string{Yes, No}},
	Snap:   {ports: []string{Out}},
	Zalo:   {action: true, ports: []string{Out}},
	Tele:   {action: true, ports: []string{Out}},
	Notice: {action: true, ports: []string{Out}},
	Hook:   {action: true, ports: []string{Out}},
	Mark:   {action: true, ports: []string{Out}},
	Speak:  {action: true, ports: []string{Out}},
	Wait:   {ports: []string{Out}},
	Once:   {check: true, ports: []string{Yes, No}},
	API:    {check: true, action: true, ports: []string{Yes, No}},
	Python: {check: true, action: true, ports: []string{Yes, No}},
	Cond:   {check: true, ports: []string{Yes, No}},
	End:    {},

	ZaloChat: {action: true, ports: []string{Out}},
}

var idRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

func (f *Flow) node(id string) *Node {
	for i := range f.Nodes {
		if f.Nodes[i].ID == id {
			return &f.Nodes[i]
		}
	}
	return nil
}

func (f *Flow) start() *Node {
	for i := range f.Nodes {
		if f.Nodes[i].Type == Start {
			return &f.Nodes[i]
		}
	}
	return nil
}

// next are the blocks wired to one output, in the order drawn.
func (f *Flow) next(id, port string) []*Node {
	var out []*Node
	for _, e := range f.Edges {
		if e.From == id && e.Port == port {
			out = append(out, f.node(e.To))
		}
	}
	return out
}

func (f *Flow) first(id string) bool {
	s := f.start()
	return slices.ContainsFunc(f.Edges, func(e Edge) bool { return e.From == s.ID && e.To == id })
}

// ports of n where it stands: See right after Start is the event itself.
func (f *Flow) ports(n *Node) []string {
	if n.Type == See && f.first(n.ID) {
		return []string{Yes}
	}
	return blocks[n.Type].ports
}

// main output of n.
func (f *Flow) main(n *Node) string {
	if m := blocks[n.Type].main; m != "" {
		return m
	}
	if ps := f.ports(n); len(ps) > 0 {
		return ps[0]
	}
	return ""
}

func bad(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, a...)...)
}

// Normalize checks what must hold for any stored flow, finished or not:
// known blocks, wires between real outputs, no loops, values in range.
// Whether it can be turned on is Problems.
func (f *Flow) Normalize() error {
	f.Name = strings.TrimSpace(f.Name)
	switch {
	case !idRE.MatchString(f.ID):
		return bad("id")
	case f.Name == "" || utf8.RuneCountInString(f.Name) > MaxName:
		return bad("name")
	case len(f.Icon) > 40:
		return bad("icon")
	case len(f.Nodes) > MaxNodes || len(f.Edges) > MaxEdges:
		return bad("too many blocks")
	}
	ids, starts := map[string]bool{}, 0
	for i := range f.Nodes {
		n := &f.Nodes[i]
		if _, ok := blocks[n.Type]; !ok {
			return bad("block type %q", n.Type)
		}
		if !idRE.MatchString(n.ID) || ids[n.ID] {
			return bad("block id %q", n.ID)
		}
		ids[n.ID] = true
		if n.Type == Start {
			starts++
		}
		if n.Type == Start || n.Type == End {
			n.Off = false
		}
		if err := n.Cfg.check(n.Type); err != nil {
			return err
		}
	}
	if starts != 1 {
		return bad("needs exactly one start")
	}
	eids, wires := map[string]bool{}, map[Edge]bool{}
	for _, e := range f.Edges {
		from, to := f.node(e.From), f.node(e.To)
		w := Edge{From: e.From, Port: e.Port, To: e.To}
		if !idRE.MatchString(e.ID) || eids[e.ID] || wires[w] || from == nil || to == nil || to.Type == Start {
			return bad("wire %q", e.ID)
		}
		// Any output the type has: moving a See block away from Start keeps
		// its wires.
		if !slices.Contains(blocks[from.Type].ports, e.Port) {
			return bad("output %q of %q", e.Port, e.From)
		}
		eids[e.ID], wires[w] = true, true
	}
	if f.loops() {
		return bad("loop")
	}
	return nil
}

func (f *Flow) loops() bool {
	const open, done = 1, 2
	state := map[string]int{}
	var walk func(id string) bool
	walk = func(id string) bool {
		switch state[id] {
		case open:
			return true
		case done:
			return false
		}
		state[id] = open
		for _, e := range f.Edges {
			if e.From == id && walk(e.To) {
				return true
			}
		}
		state[id] = done
		return false
	}
	return slices.ContainsFunc(f.Nodes, func(n Node) bool { return walk(n.ID) })
}

func oneOf(v string, l ...string) bool { return slices.Contains(l, v) }

func (c *Cfg) check(typ string) error {
	for _, s := range []string{c.Text, c.Question, c.Label, c.Class, c.Zone, c.Rule, c.Group, c.Service, c.Value} {
		if utf8.RuneCountInString(s) > MaxText {
			return bad("text too long")
		}
	}
	if len(c.URL) > 2048 || len(c.People) > 500 || len(c.Chats) > 50 || len(c.Identity) > 64 || len(c.Cams) > MaxCams {
		return bad("too much in one block")
	}
	for _, s := range []string{c.From, c.To} {
		if _, ok := minutes(s); s != "" && !ok {
			return bad("time %q", s)
		}
	}
	if c.Limit < 0 || c.Limit > maxSecs || c.Retry < 0 || c.Retry > maxRetry {
		return bad("time limit")
	}
	switch typ {
	case Wait:
		if c.Secs < 1 || c.Secs > maxSecs {
			return bad("wait")
		}
	case Once:
		if c.Gap < 1 || c.Gap > maxSecs {
			return bad("gap")
		}
	case Start:
		if c.Busy == "" {
			c.Busy = BusySkip
		}
		if !oneOf(c.Busy, BusySkip, BusyQueue, BusyBoth) || c.Rest < 0 || c.Rest > maxSecs || !oneOf(c.Alarm, "", Tele, Zalo, ZaloChat) {
			return bad("start")
		}
		for i, x := range c.Cams {
			if x.Device == "" || x.Channel < 1 || slices.Contains(c.Cams[:i], x) {
				return bad("camera")
			}
		}
	case See:
		if c.Hold < 0 || c.Hold > maxSecs {
			return bad("hold")
		}
	case Device:
		if !oneOf(c.Kind, DeviceLoss, DeviceTamper, DeviceMotion) {
			return bad("device event")
		}
	case Clock:
		if c.At != "" {
			if _, ok := minutes(c.At); !ok {
				return bad("time %q", c.At)
			}
			c.Every = 0
		} else if c.Every < 1 || c.Every > maxSecs {
			return bad("repeat")
		}
		for i, x := range c.Days {
			if x < 0 || x > 6 || slices.Contains(c.Days[:i], x) {
				return bad("day")
			}
		}
	case API:
		return c.checkAPI()
	case Python:
		return c.checkPython()
	case Call:
		return c.checkCall()
	case Cond:
		if len(c.Pick) > MaxText {
			return bad("comparison")
		}
		if !oneOf(c.Left, "data", "answer", "reply", "status", "person", "plate", "camera") || !oneOf(c.Op, OpIs, OpNot, OpHas, OpHasNot, OpMore, OpLess, OpEmpty, OpFilled) {
			return bad("comparison")
		}
	case Face:
		if c.Wait == 0 {
			c.Wait = 15
		}
		if c.Wait < 1 || c.Wait > maxSecs {
			return bad("wait")
		}
	case Ask:
		if c.Fail == "" {
			c.Fail = Unsure
		}
		if !oneOf(c.Fail, Yes, No, Unsure) {
			return bad("fail")
		}
	case Speak:
		if c.Where == "" {
			c.Where = OnComputer
		}
		if c.Volume == 0 {
			c.Volume = 70
		}
		if !oneOf(c.Where, OnComputer, OnRemote) || c.Volume < 1 || c.Volume > 100 || c.Voice != "" && !speech.ValidVoice(c.Voice) || c.Rate != 0 && (c.Rate < 50 || c.Rate > 200) {
			return bad("speaker")
		}
	case Snap:
		if c.Cam != nil && (c.Cam.Device == "" || c.Cam.Channel < 1) {
			return bad("camera")
		}
	}
	return nil
}

// Codes of a Problem; the UI has the words.
const (
	NoCamera     = "no_camera"
	NoEvent      = "no_event"     // nothing after Start
	NotAnEvent   = "not_an_event" // the block after Start cannot start a run
	EventInside  = "event_inside" // an event block further down
	Unreachable  = "unreachable"
	Empty        = "empty" // Field is required
	ZoneManyCams = "zone_many_cameras"
	BadJSON      = "bad_json"  // the body of an API block
	EventOff     = "event_off" // every block that could start it is off
	NoAction     = "no_action"
	OpenBranch   = "open_branch" // a warning
)

// Problem is something to fix before the flow can be turned on; a Warning
// only tells.
type Problem struct {
	Node    string `json:"node,omitempty"`
	Code    string `json:"code"`
	Field   string `json:"field,omitempty"`
	Port    string `json:"port,omitempty"`
	Warning bool   `json:"warning,omitempty"`
}

func (c Cfg) missing(typ string) string {
	blank := func(s string) bool { return strings.TrimSpace(s) == "" }
	switch {
	case typ == See && blank(c.Class):
		return "class"
	case typ == Behave && blank(c.Rule):
		return "rule"
	case typ == Ask && blank(c.Service):
		return "service"
	case typ == Ask && blank(c.Question):
		return "question"
	case typ == Hours && (c.From == "" || c.To == ""):
		return "from"
	case typ == ZaloChat && blank(c.Identity):
		return "identity"
	case (oneOf(typ, Zalo, Tele, ZaloChat) || typ == Start && c.Alarm != "") && len(c.Chats) == 0:
		return "chats"
	case oneOf(typ, Zalo, Tele, ZaloChat, Notice, Speak) && blank(c.Text):
		return "text"
	case oneOf(typ, Hook, API) && blank(c.URL), typ == Speak && c.Where == OnRemote && blank(c.URL):
		return "url"
	case typ == Python && blank(c.Code):
		return "code"
	case typ == Python && c.Internet && len(c.Hosts) == 0:
		return "hosts"
	case typ == Call && blank(c.Key):
		return "key"
	case typ == Mark && blank(c.Label):
		return "label"
	case typ == Cond && blank(c.Value) && !oneOf(c.Op, OpEmpty, OpFilled):
		return "value"
	}
	return ""
}

// Problems of a normalized flow.
func (f *Flow) Problems() []Problem {
	out := []Problem{}
	s := f.start()
	reach := f.reach()
	if len(s.Cfg.Cams) == 0 {
		out = append(out, Problem{Node: s.ID, Code: NoCamera})
	}
	if k := s.Cfg.missing(Start); k != "" {
		out = append(out, Problem{Node: s.ID, Code: Empty, Field: k})
	}
	if l := f.next(s.ID, Out); len(l) == 0 {
		out = append(out, Problem{Node: s.ID, Code: NoEvent})
	} else if !slices.ContainsFunc(l, func(n *Node) bool { return !n.Off }) {
		out = append(out, Problem{Node: l[0].ID, Code: EventOff})
	}
	acts := false
	for i := range f.Nodes {
		n := &f.Nodes[i]
		if n.Type == Start {
			continue
		}
		b := blocks[n.Type]
		if !reach[n.ID] {
			out = append(out, Problem{Node: n.ID, Code: Unreachable})
			continue
		}
		acts = acts || b.action && !n.Off
		first := f.first(n.ID)
		if first && !b.event {
			out = append(out, Problem{Node: n.ID, Code: NotAnEvent})
		}
		// Reached some other way than from Start as well.
		inside := slices.ContainsFunc(f.Edges, func(e Edge) bool { return e.To == n.ID && e.From != s.ID })
		if inside && b.event && (!b.check || first) {
			out = append(out, Problem{Node: n.ID, Code: EventInside})
		}
		if k := n.Cfg.missing(n.Type); k != "" && !n.Off {
			out = append(out, Problem{Node: n.ID, Code: Empty, Field: k})
		}
		if n.Type == API && !n.Off && n.Cfg.badJSON() {
			out = append(out, Problem{Node: n.ID, Code: BadJSON, Field: "raw"})
		}
		if !n.Off && n.Cfg.Zone != "" && len(s.Cfg.Cams) > 1 && oneOf(n.Type, See, Behave) {
			out = append(out, Problem{Node: n.ID, Code: ZoneManyCams, Field: "zone"})
		}
		for _, p := range f.ports(n) {
			if len(f.next(n.ID, p)) == 0 {
				out = append(out, Problem{Node: n.ID, Code: OpenBranch, Port: p, Warning: true})
			}
		}
	}
	if !acts {
		out = append(out, Problem{Code: NoAction})
	}
	return out
}

// Ready reports whether the flow can be turned on.
func (f *Flow) Ready() bool {
	return !slices.ContainsFunc(f.Problems(), func(p Problem) bool { return !p.Warning })
}

// HearsDevice reports whether what the device itself reports starts f.
func (f *Flow) HearsDevice(id string) bool {
	return f.On && f.Ready() && slices.ContainsFunc(f.start().Cfg.Cams, func(c Cam) bool { return c.Device == id }) &&
		slices.ContainsFunc(f.Nodes, func(n Node) bool { return n.Type == Device && !n.Off && f.first(n.ID) })
}

func (f *Flow) reach() map[string]bool {
	seen := map[string]bool{}
	var walk func(n *Node)
	walk = func(n *Node) {
		if seen[n.ID] {
			return
		}
		seen[n.ID] = true
		for _, p := range f.ports(n) {
			for _, m := range f.next(n.ID, p) {
				walk(m)
			}
		}
	}
	walk(f.start())
	return seen
}

// minutes of "HH:MM" since midnight.
func minutes(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	return t.Hour()*60 + t.Minute(), err == nil && len(s) == 5
}

// within reports whether t is between from and to, which may pass midnight.
// No times, or twice the same one, is the whole day.
func within(from, to string, t time.Time) bool {
	a, ok1 := minutes(from)
	b, ok2 := minutes(to)
	if !ok1 || !ok2 || a == b {
		return true
	}
	m := t.Hour()*60 + t.Minute()
	if a < b {
		return m >= a && m < b
	}
	return m >= a || m < b
}
