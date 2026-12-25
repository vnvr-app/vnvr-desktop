package onvif_test

import (
	"context"
	"errors"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/onvif"
)

func TestAddViewer(t *testing.T) {
	f, target := newFake(t, map[string]string{
		"GetSystemDateAndTime": "",
		"GetUsers":             `<tds:GetUsersResponse><tds:User><tt:Username>admin</tt:Username><tt:UserLevel>Administrator</tt:UserLevel></tds:User></tds:GetUsersResponse>`,
		"CreateUsers":          `<tds:CreateUsersResponse/>`,
	})
	if err := (onvif.Driver{}).AddViewer(context.Background(), target, "xem<1>", "View#Pass1"); err != nil {
		t.Fatal(err)
	}
	body := f.req(t, "CreateUsers")
	contains(t, body, "xem&lt;1&gt;", "View#Pass1", ">User</")
	lacks(t, body, "Administrator", "Operator")
	if err := (onvif.Driver{}).AddViewer(context.Background(), target, "Admin", "View#Pass1"); !errors.Is(err, drivers.ErrUserExists) {
		t.Errorf("existing name: %v", err)
	}
	if f.count("CreateUsers") != 1 {
		t.Errorf("CreateUsers sent %d times", f.count("CreateUsers"))
	}
}
