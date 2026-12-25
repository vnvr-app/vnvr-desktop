package drivers

import (
	"context"
	"fmt"
	"time"
)

// DeviceTime is a device clock as read from it.
type DeviceTime struct {
	// Wall is the date and time the device shows (on its picture and in
	// its menus); only the fields count, its location is UTC.
	Wall time.Time
	// Offset is the device's UTC offset in seconds when it reports one.
	Offset    int
	HasOffset bool
}

// Clock is the optional capability to read and set a device's clock
// (installer checklist). SetTime sets manual time: now's wall clock in
// now's location, and the zone where the API allows it.
type Clock interface {
	DeviceTime(ctx context.Context, t Target) (DeviceTime, error)
	SetDeviceTime(ctx context.Context, t Target, now time.Time) error
}

// Wall returns t's wall clock fields as a UTC time (for DeviceTime.Wall).
func Wall(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
}

// POSIXZone is a POSIX TZ string for a fixed offset: "UTC-07:00" is UTC+7
// (POSIX counts west as positive).
func POSIXZone(name string, offsetSec int) string {
	sign := "-"
	if offsetSec < 0 {
		sign, offsetSec = "+", -offsetSec
	}
	return fmt.Sprintf("%s%s%02d:%02d", name, sign, offsetSec/3600, offsetSec%3600/60)
}
