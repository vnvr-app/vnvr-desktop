package app

import (
	"testing"
	"time"
)

func TestVisitAlertsHourlyLimit(t *testing.T) {
	var s visitAlertState
	now := time.Now()
	for range visitAlertsPerHour {
		if !s.spend(now) {
			t.Fatal("refused under the limit")
		}
	}
	if s.spend(now.Add(time.Minute)) {
		t.Fatal("allowed over the limit")
	}
	if !s.spend(now.Add(time.Hour)) {
		t.Fatal("still refused an hour later")
	}
}
