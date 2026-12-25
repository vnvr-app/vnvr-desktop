package app

import (
	"errors"

	"github.com/vnvr-app/vnvr-desktop/core/internal/devtools"
)

// The configuration checks live in devtools, shared with the mobile core
// and the Tools page. These names keep the RPC
// types and callers in this package as they were.
type (
	ConfigIssue = devtools.Issue
	ConfigCheck = devtools.Check
	ConfigCaps  = devtools.Caps
	NetEnv      = devtools.NetEnv
)

var (
	CheckNetwork  = devtools.CheckNetwork
	CheckPorts    = devtools.CheckPorts
	CheckTime     = devtools.CheckTime
	CheckEncoding = devtools.CheckEncoding
)

// toolErr turns a devtools error into an RPC error.
func toolErr(err error) error {
	var inv *devtools.Invalid
	if errors.As(err, &inv) {
		return invalid(inv.Message)
	}
	return mapErr(err)
}

// timing is how devtools paces calls to a device for this app.
func (a *App) timing() devtools.Timing {
	return devtools.Timing{Probe: a.d.ProbeTimeout, Every: a.followEvery()}
}
