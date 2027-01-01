package app

import (
	"context"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
	"github.com/vnvr-app/vnvr-desktop/core/internal/outage"
)

// LiveWants exposes liveWants to the app_test package.
func (a *App) LiveWants(e model.Event) bool { return a.liveWants(e) }

// DeviceEvent hands the app an event as a device's stream would.
func (a *App) DeviceEvent(deviceID string, e model.Event) { a.onEvent(deviceID, e) }

// CheckAccounts is the daily look at whether Zalo still takes the accounts.
func (a *App) CheckAccounts(ctx context.Context) { a.alerts.CheckAccounts(ctx) }

// SendOutage sends a batch as the outage monitor does.
func (a *App) SendOutage(ctx context.Context, to []outage.Target, b outage.Batch) error {
	return a.sendOutage(ctx, to, b)
}
