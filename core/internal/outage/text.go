package outage

import (
	"fmt"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// maxLines bounds a message: Zalo takes 2000 characters.
const maxLines = 12

var words = map[string]map[string]string{
	"en": {
		"lost": "🔴 Connection lost", "lostN": "🔴 Connection lost: %d at the same time",
		"trouble": "🔴 VNVR found a problem", "back": "🟢 Back to normal",
		"vnvr": "🟡 VNVR is running again", "unstable": "🟠 Connection keeps dropping", "steady": "🟢 Connection is steady again",
		"recorder": "%s (%d cameras)", "camera": "%s, on %s", "recording": "Not being recorded: %s, on %s",
		"diskFull": "Recording on this computer stopped: the disk is full", "diskAway": "The recording folder is not connected: %s",
		"was":   "VNVR on %s was not running",
		"since": "Since", "for": "away for %s (%s – %s)", "more": "and %d more", "at": "VNVR on", "timefmt": "2006-01-02 15:04:05", "clock": "15:04", "dayclock": "01-02 15:04",
		"all":          "No device answers. Check this computer's network, the router and the switch.",
		"many":         "Lost together: check the power, the switch or the cable they share.",
		"unstableNote": "Lost %d times within an hour. VNVR sends nothing more about it until it has stayed connected for 30 minutes, or stays away for 30 minutes.",
		"d":            "%d d", "h": "%d h", "m": "%d min", "s": "%d s",
	},
	"vi": {
		"lost": "🔴 Mất kết nối", "lostN": "🔴 %d thiết bị, camera mất kết nối cùng lúc",
		"trouble": "🔴 VNVR phát hiện sự cố", "back": "🟢 Đã hoạt động lại",
		"vnvr": "🟡 VNVR đã chạy lại", "unstable": "🟠 Kết nối chập chờn", "steady": "🟢 Kết nối đã ổn định",
		"recorder": "%s (%d camera)", "camera": "%s (%s)", "recording": "Không ghi được hình: %s (%s)",
		"diskFull": "Đã dừng ghi hình trên máy này: ổ đĩa đầy", "diskAway": "Không truy cập được thư mục ghi hình: %s",
		"was":   "VNVR trên máy %s đã dừng",
		"since": "Từ lúc", "for": "gián đoạn %s (%s – %s)", "more": "và %d mục khác", "at": "VNVR trên máy", "timefmt": "15:04:05 02/01/2006", "clock": "15:04", "dayclock": "15:04 02/01",
		"all":          "Không thiết bị nào phản hồi. Hãy kiểm tra mạng của máy này, router và switch.",
		"many":         "Hãy kiểm tra nguồn điện, switch hoặc dây mạng mà các thiết bị này dùng chung.",
		"unstableNote": "Mất kết nối %d lần trong một giờ. VNVR tạm ngừng nhắn về thiết bị này cho tới khi kết nối ổn định 30 phút, hoặc mất kết nối liên tục 30 phút.",
		"d":            "%d ngày", "h": "%d giờ", "m": "%d phút", "s": "%d giây",
	},
}

// Duration words d with its two largest units.
func Duration(lang string, d time.Duration) string {
	w := words[lang]
	s := int(d.Round(time.Second) / time.Second)
	units := []struct {
		k string
		n int
	}{{"d", s / 86400}, {"h", s / 3600 % 24}, {"m", s / 60 % 60}, {"s", s % 60}}
	for i, u := range units {
		if u.n == 0 {
			continue
		}
		out := fmt.Sprintf(w[u.k], u.n)
		if i+1 < len(units) && units[i+1].n > 0 {
			out += " " + fmt.Sprintf(w[units[i+1].k], units[i+1].n)
		}
		return out
	}
	return fmt.Sprintf(w["s"], 0)
}

// Name words what an outage is about.
func Name(lang string, o store.Outage) string {
	w := words[lang]
	switch o.Kind {
	case KindCamera:
		return fmt.Sprintf(w["camera"], o.Camera, o.Device)
	case KindRecording:
		if o.Camera == "" || o.Camera == o.Device {
			return strings.SplitN(w["recording"], "%s", 2)[0] + o.Device
		}
		return fmt.Sprintf(w["recording"], o.Camera, o.Device)
	case KindDiskFull:
		return w["diskFull"]
	case KindDiskAway:
		return fmt.Sprintf(w["diskAway"], o.Device)
	case KindVNVR:
		return fmt.Sprintf(w["was"], o.Device)
	}
	if o.Cameras > 1 {
		return fmt.Sprintf(w["recorder"], o.Device, o.Cameras)
	}
	return o.Device
}

// Text is the message for b in "en" or "vi".
func Text(lang string, b Batch) string {
	if words[lang] == nil {
		lang = "en"
	}
	w := words[lang]
	conn, vnvr := true, true
	first := b.Items[0].Start
	for _, o := range b.Items {
		conn = conn && (o.Kind == KindDevice || o.Kind == KindCamera)
		vnvr = vnvr && o.Kind == KindVNVR
		if o.Start.Before(first) {
			first = o.Start
		}
	}
	head := w[b.Tell]
	switch {
	case b.Tell == TellBack && vnvr:
		head = w["vnvr"]
	case b.Tell == TellLost && !conn:
		head = w["trouble"]
	case b.Tell == TellLost && len(b.Items) > 1:
		head = fmt.Sprintf(w["lostN"], len(b.Items))
	}
	lines := []string{head}
	for i, o := range b.Items {
		if i == maxLines && len(b.Items) > maxLines+1 {
			lines = append(lines, "• "+fmt.Sprintf(w["more"], len(b.Items)-i))
			break
		}
		s := "• " + short(Name(lang, o))
		if b.Tell == TellBack {
			f := w["clock"]
			if a, z := o.Start.Local(), o.End.Local(); a.YearDay() != z.YearDay() || a.Year() != z.Year() {
				f = w["dayclock"]
			}
			s += ": " + fmt.Sprintf(w["for"], Duration(lang, o.End.Sub(o.Start)), o.Start.Local().Format(f), o.End.Local().Format(f))
		}
		lines = append(lines, s)
	}
	switch b.Tell {
	case TellLost:
		lines = append(lines, w["since"]+": "+first.Local().Format(w["timefmt"]))
		if b.All {
			lines = append(lines, w["all"])
		} else if conn && len(b.Items) > 1 {
			lines = append(lines, w["many"])
		}
	case TellUnstable:
		lines = append(lines, fmt.Sprintf(w["unstableNote"], flaps))
	}
	if b.Machine != "" && !vnvr {
		lines = append(lines, w["at"]+": "+b.Machine)
	}
	return strings.Join(lines, "\n")
}

// short keeps one long name from filling the message.
func short(s string) string {
	if r := []rune(s); len(r) > 120 {
		return string(r[:120])
	}
	return s
}
