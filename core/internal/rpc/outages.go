package rpc

import "github.com/vnvr-app/vnvr-desktop/core/internal/outage"

// What is lost on this computer's watch, and was (package outage). Local
// only, like notifications.*.
const (
	MethodOutagesGet       = "outages.get"
	MethodOutagesHistory   = "outages.history"
	MethodOutagesConfigSet = "outages.config.set"

	// NotifyOutagesChanged: outages.get answers something new.
	NotifyOutagesChanged = "outages.changed"
)

// OutagesResult is the settings and what is going on now.
type OutagesResult struct {
	Config outage.Config `json:"config"`
	Status outage.Status `json:"status"`
}

// OutagesHistoryParams asks for a page of the history.
type OutagesHistoryParams struct {
	Before int64 `json:"before,omitempty"` // id of the last one shown; 0: the newest
	Limit  int   `json:"limit,omitempty"`  // default 50, at most 200
}

// OutagesHistoryResult lists outages, newest first.
type OutagesHistoryResult struct {
	Items []outage.Entry `json:"items"`
	More  bool           `json:"more"`
}
