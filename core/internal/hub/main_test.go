package hub

import (
	"os"
	"testing"
)

// Tests behave like an official build, which has VNVR Cloud's address.
func TestMain(m *testing.M) {
	DefaultCloudRelay = "wss://relay.vnvr.app"
	os.Exit(m.Run())
}
