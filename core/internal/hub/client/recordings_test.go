package client_test

import (
	"slices"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// The Hub's own recordings are offered on its devices while this computer may
// play recordings, and no longer once the Hub's owner takes that away.
func TestComputerRecordingsFollowAccess(t *testing.T) {
	h, cs, id := connectManaged(t, "operator", nil)
	offered := func(want bool) {
		t.Helper()
		var l rpc.DevicesListResult
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			l = rpc.DevicesListResult{}
			if err := cs.rpc.Call(t.Context(), "devices.list", struct{}{}, &l); err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(l.Devices, func(d model.Device) bool { return d.Remote != nil })
			if i >= 0 && slices.Contains(l.Devices[i].Capabilities, model.CapComputerRecordings) == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("offered is not %v: %+v", want, l.Devices)
			}
		}
	}
	offered(true)
	c, err := h.st.GetHubClient(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	c.Role = "viewer"
	if err := h.st.PutHubClient(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	h.mgr.UpdateClient(c)
	offered(false)
}
