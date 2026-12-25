package onvif

import (
	"context"
	"fmt"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

var _ drivers.Clock = Driver{}

type dateTime struct {
	Date struct{ Year, Month, Day int }     `xml:"Date"`
	Time struct{ Hour, Minute, Second int } `xml:"Time"`
}

func (d dateTime) time() time.Time {
	return time.Date(d.Date.Year, time.Month(d.Date.Month), d.Date.Day, d.Time.Hour, d.Time.Minute, d.Time.Second, 0, time.UTC)
}

// DeviceTime calls GetSystemDateAndTime.
func (Driver) DeviceTime(ctx context.Context, t drivers.Target) (drivers.DeviceTime, error) {
	s := newSession(ctx, t)
	var r struct {
		UTC   dateTime `xml:"Body>GetSystemDateAndTimeResponse>SystemDateAndTime>UTCDateTime"`
		Local dateTime `xml:"Body>GetSystemDateAndTimeResponse>SystemDateAndTime>LocalDateTime"`
	}
	if err := s.post(s.deviceURL, `<GetSystemDateAndTime xmlns="http://www.onvif.org/ver10/device/wsdl"/>`, false, &r); err != nil {
		return drivers.DeviceTime{}, err
	}
	if r.UTC.Date.Year < 1971 && r.Local.Date.Year < 1971 {
		return drivers.DeviceTime{}, fmt.Errorf("onvif: no device time")
	}
	if r.Local.Date.Year < 1971 {
		return drivers.DeviceTime{Wall: r.UTC.time(), HasOffset: true}, nil
	}
	off := r.Local.time().Sub(r.UTC.time()).Round(15 * time.Minute)
	ok := r.UTC.Date.Year > 1970
	return drivers.DeviceTime{Wall: r.Local.time(), Offset: int(off / time.Second), HasOffset: ok}, nil
}

// SetDeviceTime calls SetSystemDateAndTime (manual, the computer's zone).
func (Driver) SetDeviceTime(ctx context.Context, t drivers.Target, now time.Time) error {
	s := newSession(ctx, t)
	_, off := now.Zone()
	u := now.UTC()
	body := fmt.Sprintf(`<SetSystemDateAndTime xmlns="http://www.onvif.org/ver10/device/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema">`+
		`<DateTimeType>Manual</DateTimeType><DaylightSavings>false</DaylightSavings>`+
		`<TimeZone><tt:TZ>%s</tt:TZ></TimeZone>`+
		`<UTCDateTime><tt:Date><tt:Year>%d</tt:Year><tt:Month>%d</tt:Month><tt:Day>%d</tt:Day></tt:Date>`+
		`<tt:Time><tt:Hour>%d</tt:Hour><tt:Minute>%d</tt:Minute><tt:Second>%d</tt:Second></tt:Time></UTCDateTime>`+
		`</SetSystemDateAndTime>`, drivers.POSIXZone("UTC", off), u.Year(), int(u.Month()), u.Day(), u.Hour(), u.Minute(), u.Second())
	var r struct{}
	return s.call(s.deviceURL, body, &r)
}
