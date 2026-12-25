package dahua

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

var _ drivers.Clock = Driver{}

// DeviceTime reads global.cgi?action=getCurrentTime (wall clock, no zone).
func (Driver) DeviceTime(ctx context.Context, t drivers.Target) (drivers.DeviceTime, error) {
	kv, err := getKV(ctx, httpauth.Client(t), t, "/cgi-bin/global.cgi?action=getCurrentTime")
	if err != nil {
		return drivers.DeviceTime{}, err
	}
	wall, err := time.Parse(wallLayout, kv["result"])
	if err != nil {
		return drivers.DeviceTime{}, fmt.Errorf("dahua: bad device time: %w", err)
	}
	return drivers.DeviceTime{Wall: wall}, nil
}

// SetDeviceTime sets the wall clock with setCurrentTime. The device's
// zone is left as it is (it is a table index in configManager).
// [CẦN KIỂM CHỨNG] on real recorders with NTP on.
func (Driver) SetDeviceTime(ctx context.Context, t drivers.Target, now time.Time) error {
	q := url.Values{"action": {"setCurrentTime"}, "time": {now.Format(wallLayout)}}
	r, err := httpauth.Get(ctx, httpauth.Client(t), httpauth.BaseURL(t, 80)+"/cgi-bin/global.cgi?"+q.Encode())
	if err != nil {
		return err
	}
	return check(r)
}
