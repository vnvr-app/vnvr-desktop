package onvif

import (
	"context"
	"strings"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// AddViewer creates an account at UserLevel "User", the least the ONVIF Core
// specification offers to a logged-in account. An existing name is refused:
// it is never changed.
func (Driver) AddViewer(ctx context.Context, t drivers.Target, user, password string) error {
	s := newSession(ctx, t)
	var r struct {
		Users []struct {
			Username string `xml:"Username"`
		} `xml:"Body>GetUsersResponse>User"`
	}
	if err := s.call(s.deviceURL, `<GetUsers xmlns="`+tdsNS+`"/>`, &r); err != nil {
		return err
	}
	for _, u := range r.Users {
		if strings.EqualFold(strings.TrimSpace(u.Username), user) {
			return drivers.ErrUserExists
		}
	}
	body := open("CreateUsers", tdsNS) + `<User>` + tt("Username", user) + tt("Password", password) +
		tt("UserLevel", "User") + `</User></CreateUsers>`
	var out struct{}
	return s.call(s.deviceURL, body, &out)
}
