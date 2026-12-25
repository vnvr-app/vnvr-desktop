package vnvrmobile

// net.trace: the routers between the phone and an address (internal/field).

import (
	"context"
	"encoding/json"

	"github.com/vnvr-app/vnvr-desktop/core/internal/field"
)

const methodTrace = "net.trace"

type prober = field.Prober

func trace(ctx context.Context, probe prober) ([]field.Hop, bool) { return field.Trace(ctx, probe) }

func traceRoute(paramsJSON string) (string, error) {
	var p struct {
		Host string `json:"host"`
	}
	if json.Unmarshal([]byte(paramsJSON), &p) != nil {
		return "", invalidf("parameters")
	}
	out, err := field.TraceHost(context.Background(), p.Host)
	if err != nil {
		return "", netErr(err)
	}
	b, err := json.Marshal(out)
	return string(b), err
}
