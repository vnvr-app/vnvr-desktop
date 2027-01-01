package dahua

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/talk"
)

// PTZ over the device's own port. An Imou IPC-A22E-B without CGI answered these
// calls through P2P and took start and stop (2027-01-01).

// ownPortWait is how long adding a device waits for what only its own port can
// tell, when it can do without.
const ownPortWait = 5 * time.Second

// ptzIdle is how long a connection stays open for the next PTZ command, so
// that a stop does not wait for a login.
const ptzIdle = 20 * time.Second

// ownPortCaps is the PTZ object of a channel (from 1), 0 on devices without
// them, and what the channel can do, in the keys CGI gives.
func ownPortCaps(ctx context.Context, r *talk.DahuaRPC, channel int) (int64, map[string]string, error) {
	ch := map[string]any{"channel": channel - 1} // from 0 here, unlike CGI
	var obj int64
	res, err := r.Call(ctx, "ptz.factory.instance", 0, ch)
	var refused *talk.DahuaRPCError
	switch {
	case err == nil:
		obj, _ = strconv.ParseInt(string(res.Result), 10, 64)
	case !errors.As(err, &refused):
		return 0, nil, err
	}
	res, err = r.Call(ctx, "ptz.getCurrentProtocolCaps", obj, ch)
	if err != nil {
		return 0, nil, err
	}
	caps, err := part(res.Params, "caps", "caps", nil)
	return obj, caps, err
}

// ownPortPTZ marks the channels of a list read over RTSP that can move.
func ownPortPTZ(ctx context.Context, t drivers.Target, list []model.Channel) {
	ctx, cancel := context.WithTimeout(ctx, ownPortWait)
	defer cancel()
	r, err := dialOwnPort(ctx, t)
	if err != nil {
		return
	}
	defer r.Close()
	for i := range list {
		if !list[i].Online {
			continue
		}
		_, caps, err := ownPortCaps(ctx, r, list[i].Index)
		var refused *talk.DahuaRPCError
		if err != nil && !errors.As(err, &refused) {
			return // the connection is gone
		}
		list[i].HasPTZ = hasPTZ(caps)
	}
}

type ptzWay int

const (
	wayUnknown ptzWay = iota
	wayCGI
	wayOwnPort
)

// ptzLine is how the PTZ commands of one device and login go, and the open
// connection to its own port, if any.
type ptzLine struct {
	wayMu sync.Mutex
	known ptzWay
	until time.Time

	mu    sync.Mutex // held for a whole command
	rpc   *talk.DahuaRPC
	heads map[int]ptzHead
	idle  *time.Timer
	used  time.Time
}

type ptzHead struct {
	obj     int64
	lacking string // directions the device does not take, in capitals
}

var ptzLines sync.Map // ownPortKey → *ptzLine

func ptzLineOf(t drivers.Target) *ptzLine {
	v, _ := ptzLines.LoadOrStore(ownPortKeyOf(t), &ptzLine{})
	return v.(*ptzLine)
}

func (l *ptzLine) way() ptzWay {
	l.wayMu.Lock()
	defer l.wayMu.Unlock()
	if time.Now().After(l.until) {
		return wayUnknown
	}
	return l.known
}

func (l *ptzLine) learn(w ptzWay) {
	l.wayMu.Lock()
	defer l.wayMu.Unlock()
	l.known, l.until = w, time.Now().Add(ownPortFor)
}

// send sends one command. A connection kept from before may have died without
// a word, so it gets half the time and then a new one is tried.
func (l *ptzLine) send(ctx context.Context, t drivers.Target, channel int, action, code string, arg2 int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.rpc != nil {
		cctx, cancel := ctx, context.CancelFunc(func() {})
		if dl, ok := ctx.Deadline(); ok {
			cctx, cancel = context.WithTimeout(ctx, time.Until(dl)/2)
		}
		err := l.command(cctx, channel, action, code, arg2)
		cancel()
		if err == nil || l.rpc != nil {
			return err
		}
	}
	r, err := dialOwnPort(ctx, t)
	if err != nil {
		return err
	}
	l.rpc, l.heads = r, map[int]ptzHead{}
	return l.command(ctx, channel, action, code, arg2)
}

// command hangs up when the connection failed, but not when the device refused.
func (l *ptzLine) command(ctx context.Context, channel int, action, code string, arg2 int) (err error) {
	defer func() {
		var refused *talk.DahuaRPCError
		if err != nil && !errors.As(err, &refused) {
			l.hangUp()
			return
		}
		l.used = time.Now()
		if l.idle == nil {
			l.idle = time.AfterFunc(ptzIdle, l.expire)
		} else {
			l.idle.Reset(ptzIdle)
		}
	}()
	h, ok := l.heads[channel]
	if !ok {
		obj, caps, err := ownPortCaps(ctx, l.rpc, channel)
		if err != nil {
			return err
		}
		h = ptzHead{obj: obj, lacking: lackingDirections(caps)}
		l.heads[channel] = h
	}
	code = h.direction(code)
	arg1 := 0
	if len(diagonals[code]) > 0 {
		arg1 = arg2 // the speed of each axis
	}
	_, err = l.rpc.Call(ctx, "ptz."+action, h.obj, map[string]any{"channel": channel - 1, "code": code, "arg1": arg1, "arg2": arg2, "arg3": 0})
	return err
}

func (l *ptzLine) hangUp() {
	if l.rpc != nil {
		l.rpc.Close()
		l.rpc = nil
	}
	if l.idle != nil {
		l.idle.Stop()
		l.idle = nil
	}
}

func (l *ptzLine) expire() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Since(l.used) >= ptzIdle {
		l.hangUp()
	}
}

// diagonals gives the straight direction used when a device has no diagonals.
var diagonals = map[string]string{"LeftUp": "Left", "LeftDown": "Left", "RightUp": "Right", "RightDown": "Right"}

// direction is the code to send for code; a start and its stop get the same.
func (h ptzHead) direction(code string) string {
	if d := diagonals[code]; d != "" && strings.Contains(h.lacking, "["+strings.ToUpper(code)+"]") {
		return d
	}
	return code
}

// lackingDirections joins caps.UnSupportDirections[n] as "[LEFTUP][RIGHTUP]".
func lackingDirections(caps map[string]string) string {
	var b strings.Builder
	for k, v := range caps {
		if strings.HasPrefix(k, "caps.UnSupportDirections[") {
			b.WriteString("[" + strings.ToUpper(v) + "]")
		}
	}
	return b.String()
}
