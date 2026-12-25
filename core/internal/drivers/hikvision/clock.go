package hikvision

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
)

var _ drivers.Clock = Driver{}

// DeviceTime reads /ISAPI/System/time.
func (Driver) DeviceTime(ctx context.Context, t drivers.Target) (drivers.DeviceTime, error) {
	var st systemTime
	if err := getXML(ctx, httpauth.Client(t), t, "/ISAPI/System/time", &st); err != nil {
		return drivers.DeviceTime{}, err
	}
	return parseLocalTime(st.LocalTime)
}

func parseLocalTime(s string) (drivers.DeviceTime, error) {
	s = strings.TrimSpace(s)
	if tm, err := time.Parse(time.RFC3339, s); err == nil && !strings.HasSuffix(s, "Z") {
		_, off := tm.Zone()
		return drivers.DeviceTime{Wall: drivers.Wall(tm), Offset: off, HasOffset: true}, nil
	}
	// No offset, or a "Z" that only marks wall-clock time on some firmware.
	wall, err := time.Parse("2006-01-02T15:04:05", strings.TrimSuffix(s, "Z"))
	if err != nil {
		return drivers.DeviceTime{}, fmt.Errorf("hikvision: bad device time %q", s)
	}
	return drivers.DeviceTime{Wall: wall}, nil
}

// SetDeviceTime puts manual time with the computer's zone. ISAPI writes
// the zone as "CST-7:00:00" for UTC+7.
// [CẦN KIỂM CHỨNG] on real recorders: some firmware wants the zone in a
// separate request or refuses manual time while NTP is on.
func (Driver) SetDeviceTime(ctx context.Context, t drivers.Target, now time.Time) error {
	_, off := now.Zone()
	tz := drivers.POSIXZone("CST", off) + ":00"
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><Time version="2.0" xmlns="http://www.isapi.org/ver20/XMLSchema">`+
		`<timeMode>manual</timeMode><localTime>%s</localTime><timeZone>%s</timeZone></Time>`, now.Format("2006-01-02T15:04:05"), tz)
	return put(ctx, t, "/ISAPI/System/time", []byte(body))
}
