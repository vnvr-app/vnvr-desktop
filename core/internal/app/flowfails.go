package app

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/flows"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notices"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/store"
)

// A block that fails is told at once, then at most once in failAgain while it
// goes on failing, and once more when it works again.
const failAgain = time.Hour

type flowFail struct {
	told time.Time
	more int // failures since told
}

type flowFails struct {
	mu sync.Mutex
	of map[string]*flowFail // "flow/block"
}

// note takes the outcome of one block. tell: say it now, with how many
// failures were kept quiet since the last time. well: it failed before and
// works again.
func (x *flowFails) note(key string, failed bool, now time.Time) (tell bool, more int, well bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	f := x.of[key]
	switch {
	case !failed:
		delete(x.of, key)
		return false, 0, f != nil
	case f == nil:
		if x.of == nil {
			x.of = map[string]*flowFail{}
		}
		x.of[key] = &flowFail{told: now}
		return true, 0, false
	case now.Sub(f.told) < failAgain:
		f.more++
		return false, 0, false
	}
	more, f.more, f.told = f.more, 0, now
	return true, more, false
}

// watch tells the user about blocks of r that failed. Runs by hand are
// watched by whoever started them.
func (h *flowHost) watch(f flows.Flow, r flows.Run) {
	if r.Test {
		return
	}
	for _, s := range r.Steps {
		if s.Skip {
			continue
		}
		var n flows.Node
		for _, x := range f.Nodes {
			if x.ID == s.Node {
				n = x
			}
		}
		tell, more, well := h.fails.note(f.ID+"/"+s.Node, s.Error != "", time.Now())
		if !tell && !well {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		camera := flowDeps{h}.CameraName(ctx, r.Cam)
		cancel()
		p := map[string]string{"scenario": f.Name, "flow": f.ID, "run": strconv.FormatInt(r.ID, 10), "block": n.Type, "camera": camera, "at": r.At.Format(time.RFC3339)}
		kind, level := notices.KindScenarioWell, rpc.LevelInfo
		if tell {
			kind, level = notices.KindScenarioFailed, rpc.LevelError
			p["error"], p["loud"] = s.Error, "1"
			if more > 0 {
				p["more"] = strconv.Itoa(more)
			}
		}
		if raise := h.a.raise.Load(); raise != nil {
			(*raise)(store.Notice{Kind: kind, Level: level, Link: "scenarios", Params: p})
		}
		for _, x := range f.Nodes {
			// Not through the account that just failed.
			if x.Type != flows.Start || x.Cfg.Alarm == "" {
				continue
			}
			_, by := sender(x.Cfg.Alarm, x.Cfg.Identity)
			if _, failed := sender(n.Type, n.Cfg.Identity); x.Cfg.Alarm != n.Type || by != failed {
				go h.alarm(x.Cfg.Alarm, x.Cfg.Identity, x.Cfg.Chats, tell, f.Name, n.Type, camera, r.At)
			}
		}
	}
}

var blockWords = map[string]map[string]string{
	"en": {flows.Face: "Recognise a person", flows.Ask: "Ask AI", flows.List: "Plate on the list", flows.Snap: "Take a picture", flows.Zalo: "Send with Zalo Bot", flows.ZaloChat: "Send with Zalo Chat", flows.Tele: "Send to Telegram",
		flows.Notice: "Notify in the app", flows.Hook: "Send to a webhook", flows.API: "Call an API", flows.Python: "Run Python", flows.Mark: "Save to Events", flows.Speak: "Play on a speaker"},
	"vi": {flows.Face: "Nhận diện khuôn mặt", flows.Ask: "Hỏi AI", flows.List: "Biển số trong danh sách", flows.Snap: "Chụp ảnh", flows.Zalo: "Gửi bằng Zalo Bot", flows.ZaloChat: "Gửi bằng Zalo Chat", flows.Tele: "Gửi Telegram",
		flows.Notice: "Thông báo trong ứng dụng", flows.Hook: "Gửi webhook", flows.API: "Gọi API", flows.Python: "Chạy Python", flows.Mark: "Lưu vào Sự kiện", flows.Speak: "Phát ra loa"},
}

// alarm sends the words, without a picture and without the reason, which may
// name addresses of the user's.
func (h *flowHost) alarm(by, identity string, chats []string, failed bool, name, block, camera string, at time.Time) {
	if h.a.alerts == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	lang := h.a.speechLanguage(ctx)
	word := blockWords[lang][block]
	if word == "" {
		word = block
	}
	form := map[string][2]string{
		"en": {"Scenario “%s” works again: %s (%s, %s).", "Scenario “%s” failed at: %s (%s, %s). Open VNVR, Past runs, to see why."},
		"vi": {"Kịch bản “%s” đã hoạt động lại: %s (%s, %s).", "Kịch bản “%s” bị lỗi ở bước: %s (%s, %s). Mở Lịch sử trong VNVR để xem lý do."},
	}[lang]
	i := 0
	if failed {
		i = 1
	}
	to, id := sender(by, identity)
	if err := h.a.alerts.Direct(ctx, to, id, chats, fmt.Sprintf(form[i], name, word, camera, at.Local().Format("15:04")), nil); err != nil {
		h.a.log.Warn("flows: could not tell about a failure", "by", by, "err", err)
	}
}
