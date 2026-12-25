package installer

import "testing"

func TestValidStatus(t *testing.T) {
	for _, s := range []string{StatusQuote, StatusBooked, StatusDoing, StatusDone} {
		if !validStatus(s) {
			t.Errorf("%q refused", s)
		}
	}
	if validStatus("") || validStatus("lost") {
		t.Error("unknown status accepted")
	}
}
