package security

import (
	"strings"
	"unicode"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// vendorDefaults are factory passwords the vendors ship or shipped, by user.
// They come from the quick-start guides of older firmware; newer firmware
// makes the user set a password at activation, so these show up on old
// devices and on devices reset to factory settings.
// "" as user matches any user.
var vendorDefaults = map[model.Vendor][]struct{ user, pass string }{
	model.VendorHikvision: {
		{"admin", "12345"}, // firmware before activation was required (2016)
	},
	model.VendorDahua: {
		{"admin", "admin"},
		{"888888", "888888"},
		{"666666", "666666"},
	},
	"": { // any vendor, incl. ONVIF/RTSP devices
		{"admin", "admin"},
		{"admin", ""},
		{"root", "pass"},
		{"admin", "1234"},
		{"admin", "12345"},
		{"admin", "123456"},
		{"admin", "password"},
	},
}

// common are passwords too easy to guess on any device (short list from the
// most common camera passwords seen in botnet dictionaries).
var common = map[string]bool{
	"": true, "admin": true, "password": true, "pass": true, "1234": true, "12345": true,
	"123456": true, "1234567": true, "12345678": true, "123456789": true, "1234567890": true,
	"111111": true, "000000": true, "888888": true, "666666": true, "654321": true,
	"admin123": true, "admin1234": true, "admin12345": true, "abc123": true, "qwerty": true,
	"123123": true, "camera": true, "default": true, "root": true, "user": true,
	"guest": true, "system": true, "hikvision": true, "dahua": true, "kbvision": true,
	"p@ssw0rd": true, "password1": true, "a1234567": true, "abcd1234": true,
}

// PasswordStrength says whether the stored password, which the device just
// accepted, is a factory default ("default"), easy to guess ("weak") or
// neither (""). Only the stored password is compared: nothing is tried on the
// device.
func PasswordStrength(v model.Vendor, c model.Credentials) string {
	user := strings.ToLower(strings.TrimSpace(c.Username))
	for _, list := range [][]struct{ user, pass string }{vendorDefaults[v], vendorDefaults[""]} {
		for _, d := range list {
			if (d.user == "" || d.user == user) && d.pass == c.Password {
				return "default"
			}
		}
	}
	p := c.Password
	switch {
	case len([]rune(p)) < 8,
		common[strings.ToLower(p)],
		strings.EqualFold(p, c.Username),
		sameRune(p),
		allDigits(p) && len(p) < 10:
		return "weak"
	}
	return ""
}

func sameRune(s string) bool {
	r := []rune(s)
	for i := 1; i < len(r); i++ {
		if r[i] != r[0] {
			return false
		}
	}
	return true
}

func allDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}
