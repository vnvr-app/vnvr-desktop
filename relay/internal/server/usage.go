package server

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"regexp"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/usage"
)

// UsagePath is where api.vnvr.app asks what an account relayed this month,
// for the account page on vnvr.app (README.md).
const UsagePath = "/v1/usage"

var accountRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// accountUsage is the answer. Cap is this relay's monthly cap (0 = none).
type accountUsage struct {
	Metered     bool  `json:"metered"`
	Bytes       int64 `json:"bytes"`
	Cap         int64 `json:"cap"`
	PeriodStart int64 `json:"periodStart"`
	ResetAt     int64 `json:"resetAt"`
}

func (s *Server) serveUsage(w http.ResponseWriter, r *http.Request) {
	if s.o.UsageToken == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+s.o.UsageToken)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	account := r.URL.Query().Get("account")
	if !accountRE.MatchString(account) {
		http.Error(w, "bad account", http.StatusBadRequest)
		return
	}
	now := s.o.Now()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(accountUsage{
		Metered: s.o.Metered, Bytes: s.o.Usage.UsedByAccount(account), Cap: s.o.TURNBytesPerHubPerMonth,
		PeriodStart: usage.MonthStart(now).Unix(), ResetAt: usage.NextMonth(now).Unix(),
	})
}
