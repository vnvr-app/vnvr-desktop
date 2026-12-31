package app

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/ai"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/face"
	"github.com/vnvr-app/vnvr-desktop/core/internal/ai/people"
	"github.com/vnvr-app/vnvr-desktop/core/internal/flows"
	"github.com/vnvr-app/vnvr-desktop/core/internal/notify"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

func (a *App) auditTelegram(ctx context.Context, cmd notify.ControlCommand, kind, target string, detail map[string]any) {
	if a.d.Audit != nil {
		a.d.Audit(ctx, rpc.Actor{Kind: "telegram", ID: cmd.ChatID, Name: cmp.Or(cmd.ChatName, cmd.ChatID)}, kind, target, detail)
	}
}

func shortLabel(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes-1]) + "…"
}

type tgCamItem struct {
	DeviceID string
	Channel  int
	Name     string
	Online   bool
}

func (a *App) tgCameras(ctx context.Context) []tgCamItem {
	devs, err := a.d.Store.ListDevices(ctx)
	if err != nil {
		return nil
	}
	var out []tgCamItem
	for _, d := range devs {
		if d.Link != "" {
			continue
		}
		for _, ch := range d.Channels {
			name := ch.Name
			if name == "" {
				if len(d.Channels) <= 1 {
					name = d.Name
				} else {
					name = fmt.Sprintf("%s %d", d.Name, ch.Index)
				}
			}
			out = append(out, tgCamItem{DeviceID: d.ID, Channel: ch.Index, Name: name, Online: ch.Online})
		}
	}
	return out
}

const (
	tgCallbackPrefix   = "vnvr:"
	tgMaxCallbackBytes = 64
)

func tgData(s string) string { return tgCallbackPrefix + s }

func (a *App) tgMenuRows(ctx context.Context, identityID string) [][]notify.Button {
	aiBtn := notify.Button{Text: "🛡 Tạm dừng AI", Data: tgData("ai:off")}
	if ai.Paused(ctx, a.d.Store) {
		aiBtn = notify.Button{Text: "▶️ Bật lại AI", Data: tgData("ai:on")}
	}
	muteBtn := notify.Button{Text: "🔕 Tạm im 1h", Data: tgData("mu:60")}
	if i, ok := a.alerts.Identity(ctx, identityID); ok && i.MutedUntil > time.Now().Unix() {
		muteBtn = notify.Button{Text: "🔔 Bật cảnh báo", Data: tgData("mu:0")}
	}
	return [][]notify.Button{
		{{Text: "📊 Trạng thái", Data: tgData("st")}, {Text: "📸 Chụp camera", Data: tgData("cams")}},
		{aiBtn, {Text: "👨‍👩‍👧 Người quen", Data: tgData("ppl")}},
		{{Text: "⚡ Kịch bản", Data: tgData("fls")}, muteBtn},
	}
}

func (a *App) tgStatusText(ctx context.Context, identityID string) string {
	cams := a.tgCameras(ctx)
	online := 0
	for _, c := range cams {
		if c.Online {
			online++
		}
	}
	aiLine := "Chưa sẵn sàng"
	if a.ai != nil {
		st := a.ai.Status()
		if ai.Paused(ctx, a.d.Store) {
			aiLine = "⏸ Đang tạm dừng"
		} else if st.Running {
			active := 0
			for _, c := range a.ai.Channels() {
				if c.Running {
					active++
				}
			}
			aiLine = fmt.Sprintf("🟢 Đang chạy (%d kênh)", active)
		} else if st.Error != "" {
			aiLine = "⚠️ " + shortLabel(st.Error, 60)
		} else {
			aiLine = "⚪ Chờ camera bật AI"
		}
	}
	pplLine := "Chưa bật"
	if h := a.people.Load(); h != nil {
		ps, err := h.store.List(ctx, face.ModelName)
		rev, _ := h.store.ToReview(ctx)
		if err == nil {
			lst := a.buildPeopleList(ctx, h, ps, rev)
			auto := "đã khóa"
			if lst.AutoLearnUntil != "" {
				if t, err := time.Parse(time.RFC3339, lst.AutoLearnUntil); err == nil {
					auto = "bật đến " + t.Local().Format("15:04 02/01")
				}
			}
			pplLine = fmt.Sprintf("%d người nhà · %d mặt chờ duyệt · %d dáng trong ngày · tự học: %s", len(ps), rev, lst.BodyProfiles, auto)
		}
	}
	flowLine := "0 / 0"
	if h := a.flows.Load(); h != nil {
		h.mu.Lock()
		total, on := len(h.list), 0
		for _, f := range h.list {
			if f.On {
				on++
			}
		}
		h.mu.Unlock()
		flowLine = fmt.Sprintf("%d / %d đang bật", on, total)
	}
	muteLine := "Đang bật"
	if i, ok := a.alerts.Identity(ctx, identityID); ok && i.MutedUntil > time.Now().Unix() {
		muteLine = "Tạm im đến " + time.Unix(i.MutedUntil, 0).Local().Format("15:04 02/01")
	}
	return fmt.Sprintf(
		"📊 Trạng thái VNVR\n• Camera: %d / %d online\n• AI giám sát: %s\n• Người quen: %s\n• Kịch bản: %s\n• Cảnh báo Telegram: %s",
		online, len(cams), aiLine, pplLine, flowLine, muteLine,
	)
}

// [VERIFIED-GOLDEN] 2-way Telegram remote control (private linked chats only)
func (a *App) handleTelegramControl(ctx context.Context, cmd notify.ControlCommand) {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	reply := func(text string, photo []byte, rows [][]notify.Button) {
		_ = cmd.Reply(cctx, text, photo, rows)
	}
	answer := func(toast string) {
		if cmd.CallbackID != "" {
			_ = cmd.Answer(cctx, toast)
		}
	}

	if cmd.Data != "" {
		a.handleTelegramCallback(cctx, cmd, reply, answer)
		return
	}

	raw := strings.TrimSpace(cmd.Text)
	if raw == "" {
		return
	}
	parts := strings.Fields(raw)
	head := strings.ToLower(parts[0])
	if strings.HasPrefix(head, "/") {
		head, _, _ = strings.Cut(head, "@")
	}
	args := parts[1:]
	if head == "/vnvr" || head == "/cam_vnvr" {
		if len(args) == 0 {
			head = "/menu"
		} else {
			sub := strings.ToLower(args[0])
			if !strings.HasPrefix(sub, "/") {
				sub = "/" + sub
			}
			head = sub
			args = args[1:]
		}
	}

	switch head {
	case "/start", "/menu", "/help", "menu":
		reply("🎛 Bảng điều khiển VNVR\nChọn nút bên dưới hoặc gõ /vnvr status, /vnvr cams, /vnvr snap 1, /vnvr ai on|off, /vnvr people, /vnvr autolearn 24|48|off, /vnvr confirm, /vnvr flows, /vnvr mute 60|off", nil, a.tgMenuRows(cctx, cmd.IdentityID))
	case "/status", "status":
		reply(a.tgStatusText(cctx, cmd.IdentityID), nil, [][]notify.Button{
			{{Text: "🔄 Làm mới", Data: tgData("st")}, {Text: "📸 Chụp camera", Data: tgData("cams")}},
			{{Text: "🏠 Menu", Data: tgData("m")}},
		})
	case "/cams", "cams", "camera":
		a.tgListCams(cctx, reply)
	case "/snap", "snap", "chup":
		a.tgSnapByArgs(cctx, cmd, args, reply)
	case "/ai":
		if len(args) == 0 {
			reply(a.tgStatusText(cctx, cmd.IdentityID), nil, a.tgMenuRows(cctx, cmd.IdentityID))
			return
		}
		switch strings.ToLower(args[0]) {
		case "on", "bat", "1":
			a.tgSetAI(cctx, cmd, false, reply, answer)
		case "off", "tat", "0":
			a.tgSetAI(cctx, cmd, true, reply, answer)
		default:
			reply("Dùng: /ai on hoặc /ai off", nil, nil)
		}
	case "/people":
		a.tgShowPeople(cctx, reply)
	case "/autolearn":
		if len(args) == 0 {
			a.tgShowPeople(cctx, reply)
			return
		}
		switch strings.ToLower(args[0]) {
		case "24", "24h":
			a.tgSetAutoLearn(cctx, cmd, 24, reply, answer)
		case "48", "48h":
			a.tgSetAutoLearn(cctx, cmd, 48, reply, answer)
		case "off", "0", "lock":
			a.tgSetAutoLearn(cctx, cmd, 0, reply, answer)
		default:
			reply("Dùng: /autolearn 24 | 48 | off", nil, nil)
		}
	case "/confirm":
		a.tgSendNextReview(cctx, reply, answer)
	case "/flows":
		a.tgListFlows(reply)
	case "/flow":
		if len(args) < 2 {
			a.tgListFlows(reply)
			return
		}
		idx, err := strconv.Atoi(args[0])
		if err != nil || idx < 1 {
			reply("Dùng: /flow <số> on|off", nil, nil)
			return
		}
		on := slices.Contains([]string{"on", "bat", "1"}, strings.ToLower(args[1]))
		off := slices.Contains([]string{"off", "tat", "0"}, strings.ToLower(args[1]))
		if !on && !off {
			reply("Dùng: /flow <số> on|off", nil, nil)
			return
		}
		a.tgToggleFlowByIndex(cctx, cmd, idx, on, reply)
	case "/mute":
		if len(args) == 0 || strings.EqualFold(args[0], "60") {
			a.tgMute(cctx, cmd, 60, reply, answer)
			return
		}
		if slices.Contains([]string{"off", "0", "unmute"}, strings.ToLower(args[0])) {
			a.tgMute(cctx, cmd, 0, reply, answer)
			return
		}
		mins, err := strconv.Atoi(args[0])
		if err != nil || mins < 1 || mins > 1440 {
			reply("Dùng: /mute <1..1440 phút> hoặc /mute off", nil, nil)
			return
		}
		a.tgMute(cctx, cmd, mins, reply, answer)
	default:
		reply("Không rõ lệnh. Gõ /menu để mở bảng điều khiển.", nil, a.tgMenuRows(cctx, cmd.IdentityID))
	}
}

func (a *App) handleTelegramCallback(ctx context.Context, cmd notify.ControlCommand, reply func(string, []byte, [][]notify.Button), answer func(string)) {
	d := strings.TrimPrefix(cmd.Data, tgCallbackPrefix)
	switch {
	case d == "m":
		answer("Menu")
		reply("🎛 Bảng điều khiển VNVR", nil, a.tgMenuRows(ctx, cmd.IdentityID))
	case d == "st":
		answer("Đã cập nhật")
		reply(a.tgStatusText(ctx, cmd.IdentityID), nil, [][]notify.Button{
			{{Text: "🔄 Làm mới", Data: tgData("st")}, {Text: "📸 Chụp camera", Data: tgData("cams")}},
			{{Text: "🏠 Menu", Data: tgData("m")}},
		})
	case d == "cams":
		answer("Danh sách camera")
		a.tgListCams(ctx, reply)
	case strings.HasPrefix(d, "sn:"):
		rest := strings.TrimPrefix(d, "sn:")
		devID, chStr, ok := strings.Cut(rest, ":")
		ch, err := strconv.Atoi(chStr)
		if !ok || err != nil || ch < 1 {
			answer("Nút không hợp lệ")
			return
		}
		answer("Đang chụp ảnh…")
		a.tgSnapAsync(cmd, devID, ch)
	case d == "ai:on":
		a.tgSetAI(ctx, cmd, false, reply, answer)
	case d == "ai:off":
		a.tgSetAI(ctx, cmd, true, reply, answer)
	case d == "ppl":
		answer("Người quen")
		a.tgShowPeople(ctx, reply)
	case d == "al:24":
		a.tgSetAutoLearn(ctx, cmd, 24, reply, answer)
	case d == "al:48":
		a.tgSetAutoLearn(ctx, cmd, 48, reply, answer)
	case d == "al:0":
		a.tgSetAutoLearn(ctx, cmd, 0, reply, answer)
	case d == "rv":
		a.tgSendNextReview(ctx, reply, answer)
	case strings.HasPrefix(d, "rvl:"), strings.HasPrefix(d, "rvy:"), strings.HasPrefix(d, "rvn:"):
		pfx, idStr, _ := strings.Cut(d, ":")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil || id <= 0 {
			answer("ID không hợp lệ")
			return
		}
		h := a.people.Load()
		if h == nil {
			answer("Chưa bật nhận diện")
			return
		}
		right := pfx == "rvl" || pfx == "rvy"
		learn := pfx == "rvl"
		res, err := a.applyPeopleReview(ctx, h, id, right, learn)
		if err != nil {
			answer("Không tìm thấy hoặc đã duyệt")
			reply("⚠️ Không duyệt được: "+err.Error(), nil, nil)
			return
		}
		a.auditTelegram(ctx, cmd, "telegram.review", strconv.FormatInt(id, 10), map[string]any{"right": right, "learn": learn})
		switch {
		case learn && res.Reason == "":
			answer("Đã xác nhận & nhớ thêm góc mặt")
			reply("✅ Đã xác nhận người nhà và lưu thêm góc mặt mới.", nil, nil)
		case learn:
			answer("Đã xác nhận")
			reply("✅ Đã xác nhận đúng người nhà (ảnh chưa đủ rõ để lưu mẫu mới).", nil, nil)
		case right:
			answer("Đã xác nhận đúng")
			reply("✅ Đã xác nhận đúng người nhà.", nil, nil)
		default:
			answer("Đã đánh dấu không phải")
			reply("❌ Đã đánh dấu không phải người nhà.", nil, nil)
		}
		a.tgSendNextReview(ctx, reply, func(string) {})
	case d == "fls":
		answer("Kịch bản")
		a.tgListFlows(reply)
	case strings.HasPrefix(d, "fl:"):
		rest := strings.TrimPrefix(d, "fl:")
		id, state, ok := strings.Cut(rest, ":")
		if !ok || (state != "0" && state != "1") {
			answer("Nút không hợp lệ")
			return
		}
		a.tgToggleFlowByID(ctx, cmd, id, state == "1", reply, answer)
	case strings.HasPrefix(d, "mu:"):
		mins, err := strconv.Atoi(strings.TrimPrefix(d, "mu:"))
		if err != nil || mins < 0 || mins > 1440 {
			answer("Không hợp lệ")
			return
		}
		a.tgMute(ctx, cmd, mins, reply, answer)
	default:
		answer("Nút đã hết hạn")
	}
}

func (a *App) tgListCams(ctx context.Context, reply func(string, []byte, [][]notify.Button)) {
	cams := a.tgCameras(ctx)
	if len(cams) == 0 {
		reply("Chưa có camera nào trong hệ thống.", nil, [][]notify.Button{{{Text: "🏠 Menu", Data: tgData("m")}}})
		return
	}
	var lines []string
	var rows [][]notify.Button
	var cur []notify.Button
	for i, c := range cams {
		st := "⚪"
		if c.Online {
			st = "🟢"
		}
		lines = append(lines, fmt.Sprintf("%d. %s %s", i+1, st, c.Name))
		if len(rows) < 6 {
			data := tgData(fmt.Sprintf("sn:%s:%d", c.DeviceID, c.Channel))
			if len(data) <= tgMaxCallbackBytes {
				cur = append(cur, notify.Button{Text: fmt.Sprintf("📸 %d. %s", i+1, shortLabel(c.Name, 16)), Data: data})
				if len(cur) == 2 {
					rows = append(rows, cur)
					cur = nil
				}
			}
		}
	}
	if len(cur) > 0 {
		rows = append(rows, cur)
	}
	rows = append(rows, []notify.Button{{Text: "🏠 Menu", Data: tgData("m")}})
	reply("📷 Danh sách camera (chọn nút để chụp ngay):\n"+strings.Join(lines, "\n"), nil, rows)
}

func (a *App) tgSnapByArgs(ctx context.Context, cmd notify.ControlCommand, args []string, reply func(string, []byte, [][]notify.Button)) {
	cams := a.tgCameras(ctx)
	if len(cams) == 0 {
		reply("Chưa có camera nào.", nil, nil)
		return
	}
	if len(args) == 0 {
		if len(cams) == 1 {
			a.tgSnapAsync(cmd, cams[0].DeviceID, cams[0].Channel)
			return
		}
		a.tgListCams(ctx, reply)
		return
	}
	q := strings.Join(args, " ")
	if idx, err := strconv.Atoi(q); err == nil && idx >= 1 && idx <= len(cams) {
		a.tgSnapAsync(cmd, cams[idx-1].DeviceID, cams[idx-1].Channel)
		return
	}
	ql := strings.ToLower(q)
	for _, c := range cams {
		if strings.Contains(strings.ToLower(c.Name), ql) {
			a.tgSnapAsync(cmd, c.DeviceID, c.Channel)
			return
		}
	}
	reply("Không tìm thấy camera khớp \""+q+"\".", nil, nil)
}

func (a *App) tgSnapAsync(cmd notify.ControlCommand, devID string, ch int) {
	if !a.snapBusy.CompareAndSwap(false, true) {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = cmd.Reply(sctx, "⏳ Đang chụp một camera khác, vui lòng đợi vài giây.", nil, nil)
		return
	}
	go func() {
		defer a.snapBusy.Store(false)
		sctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		camName := devID
		for _, c := range a.tgCameras(sctx) {
			if c.DeviceID == devID && c.Channel == ch {
				camName = c.Name
				break
			}
		}
		jpg, err := a.cameraPicture(sctx, devID, ch)
		if err != nil {
			_ = cmd.Reply(sctx, "⚠️ Không chụp được "+camName+": "+err.Error(), nil, [][]notify.Button{{{Text: "📷 Đổi camera", Data: tgData("cams")}}})
			return
		}
		cap := fmt.Sprintf("📸 %s · %s", camName, time.Now().Local().Format("15:04:05 02/01/2006"))
		rows := [][]notify.Button{{{Text: "🔄 Chụp lại", Data: tgData(fmt.Sprintf("sn:%s:%d", devID, ch))}, {Text: "📷 Đổi camera", Data: tgData("cams")}}}
		_ = cmd.Reply(sctx, cap, jpg, rows)
	}()
}

func (a *App) tgSetAI(ctx context.Context, cmd notify.ControlCommand, paused bool, reply func(string, []byte, [][]notify.Button), answer func(string)) {
	v := "0"
	label := "▶️ Đã bật lại AI giám sát."
	if paused {
		v = "1"
		label = "⏸ Đã tạm dừng AI giám sát."
	}
	if err := a.d.Store.SetSetting(ctx, ai.PausedKey, v); err != nil {
		answer("Lỗi")
		reply("⚠️ Không đổi được trạng thái AI: "+err.Error(), nil, nil)
		return
	}
	if a.ai != nil {
		a.ai.Changed()
	}
	a.NotifyAIStatus()
	a.auditTelegram(ctx, cmd, "telegram.ai", ai.PausedKey, map[string]any{"paused": paused})
	answer(label)
	reply(label, nil, a.tgMenuRows(ctx, cmd.IdentityID))
}

func (a *App) tgShowPeople(ctx context.Context, reply func(string, []byte, [][]notify.Button)) {
	h := a.people.Load()
	if h == nil {
		reply("Nhận diện người quen chưa được bật.", nil, [][]notify.Button{{{Text: "🏠 Menu", Data: tgData("m")}}})
		return
	}
	ps, err := h.store.List(ctx, face.ModelName)
	if err != nil {
		reply("⚠️ Không đọc được danh sách người quen.", nil, nil)
		return
	}
	rev, _ := h.store.ToReview(ctx)
	lst := a.buildPeopleList(ctx, h, ps, rev)
	var b strings.Builder
	fmt.Fprintf(&b, "👨‍👩‍👧 Người quen (%d người)\n", len(ps))
	for _, p := range ps {
		fmt.Fprintf(&b, "• %s (%d ảnh)\n", p.Name, len(p.Faces))
	}
	if lst.BodyProfiles > 0 {
		fmt.Fprintf(&b, "🧍 Đang nhớ vóc dáng ban ngày: %d người\n", lst.BodyProfiles)
	}
	var rows [][]notify.Button
	if lst.AutoLearnUntil != "" {
		if t, err := time.Parse(time.RFC3339, lst.AutoLearnUntil); err == nil {
			fmt.Fprintf(&b, "🤖 Tự học người nhà: đang bật đến %s\n", t.Local().Format("15:04 02/01"))
		}
		rows = append(rows, []notify.Button{{Text: "🔒 Khóa sổ tự học ngay", Data: tgData("al:0")}})
	} else {
		b.WriteString("🔒 Tự học người nhà: đang khóa\n")
		rows = append(rows, []notify.Button{{Text: "🤖 Tự học 24h", Data: tgData("al:24")}, {Text: "🤖 Tự học 48h", Data: tgData("al:48")}})
	}
	if rev > 0 {
		rows = append(rows, []notify.Button{{Text: fmt.Sprintf("🧐 Duyệt mặt chờ (%d)", rev), Data: tgData("rv")}})
	}
	rows = append(rows, []notify.Button{{Text: "🏠 Menu", Data: tgData("m")}})
	reply(strings.TrimSpace(b.String()), nil, rows)
}

func (a *App) tgSetAutoLearn(ctx context.Context, cmd notify.ControlCommand, hours int, reply func(string, []byte, [][]notify.Button), answer func(string)) {
	h := a.people.Load()
	if h == nil {
		answer("Chưa sẵn sàng")
		reply("Nhận diện người quen chưa được bật.", nil, nil)
		return
	}
	until, err := a.setAutoLearnHours(ctx, h, hours)
	if err != nil {
		answer("Lỗi")
		reply("⚠️ Không cập nhật được tự học: "+err.Error(), nil, nil)
		return
	}
	a.auditTelegram(ctx, cmd, "telegram.autolearn", "people", map[string]any{"hours": hours})
	if hours == 0 {
		answer("Đã khóa sổ tự học")
		reply("🔒 Đã khóa sổ tự học người nhà. Người lạ sẽ không tự lọt vào danh sách.", nil, [][]notify.Button{{{Text: "👨‍👩‍👧 Người quen", Data: tgData("ppl")}, {Text: "🏠 Menu", Data: tgData("m")}}})
		return
	}
	msg := fmt.Sprintf("🤖 Đã bật Tự học người nhà trong %d giờ (đến %s). Hết giờ sẽ tự khóa sổ.", hours, until.Local().Format("15:04 02/01"))
	answer("Đã bật tự học")
	reply(msg, nil, [][]notify.Button{{{Text: "🔒 Khóa sổ ngay", Data: tgData("al:0")}, {Text: "🏠 Menu", Data: tgData("m")}}})
}

func (a *App) tgSendNextReview(ctx context.Context, reply func(string, []byte, [][]notify.Button), answer func(string)) {
	h := a.people.Load()
	if h == nil {
		answer("Chưa sẵn sàng")
		return
	}
	l, err := h.store.Seen(ctx, people.Query{Statuses: []string{people.Review}, Likest: true, Limit: 1})
	if err != nil || len(l) == 0 {
		answer("Không có mặt chờ duyệt")
		reply("✅ Không còn khuôn mặt nào chờ xác nhận.", nil, [][]notify.Button{{{Text: "👨‍👩‍👧 Người quen", Data: tgData("ppl")}, {Text: "🏠 Menu", Data: tgData("m")}}})
		return
	}
	s := l[0]
	camName := fmt.Sprintf("Kênh %d", s.Channel)
	for _, c := range a.tgCameras(ctx) {
		if c.DeviceID == s.DeviceID && c.Channel == s.Channel {
			camName = c.Name
			break
		}
	}
	cap := fmt.Sprintf("🧐 Đây có phải là %s?\nCamera: %s · %s (điểm %.2f)", s.Name, camName, s.At.Local().Format("15:04 02/01"), s.Score)
	rows := [][]notify.Button{
		{{Text: "✅ Đúng + Nhớ góc", Data: tgData(fmt.Sprintf("rvl:%d", s.ID))}, {Text: "👍 Đúng", Data: tgData(fmt.Sprintf("rvy:%d", s.ID))}},
		{{Text: "❌ Không phải", Data: tgData(fmt.Sprintf("rvn:%d", s.ID))}, {Text: "🏠 Menu", Data: tgData("m")}},
	}
	answer("Đang gửi ảnh…")
	reply(cap, s.Picture, rows)
}

func (a *App) tgListFlows(reply func(string, []byte, [][]notify.Button)) {
	h := a.flows.Load()
	if h == nil {
		reply("Tính năng Kịch bản chưa sẵn sàng.", nil, [][]notify.Button{{{Text: "🏠 Menu", Data: tgData("m")}}})
		return
	}
	h.mu.Lock()
	list := slices.Clone(h.list)
	h.mu.Unlock()
	if len(list) == 0 {
		reply("Chưa có kịch bản nào.", nil, [][]notify.Button{{{Text: "🏠 Menu", Data: tgData("m")}}})
		return
	}
	var b strings.Builder
	b.WriteString("⚡ Kịch bản (chọn nút để bật/tắt):\n")
	var rows [][]notify.Button
	for i, f := range list {
		st, act, target := "⚪", "🟢 Bật: ", "1"
		if f.On {
			st, act, target = "🟢", "🔴 Tắt: ", "0"
		}
		fmt.Fprintf(&b, "%d. %s %s\n", i+1, st, f.Name)
		data := tgData(fmt.Sprintf("fl:%s:%s", f.ID, target))
		if len(rows) < 8 && len(data) <= tgMaxCallbackBytes {
			rows = append(rows, []notify.Button{{Text: act + shortLabel(f.Name, 22), Data: data}})
		}
	}
	rows = append(rows, []notify.Button{{Text: "🏠 Menu", Data: tgData("m")}})
	reply(strings.TrimSpace(b.String()), nil, rows)
}

func (a *App) tgToggleFlowByIndex(ctx context.Context, cmd notify.ControlCommand, idx int, on bool, reply func(string, []byte, [][]notify.Button)) {
	h := a.flows.Load()
	if h == nil {
		reply("Tính năng Kịch bản chưa sẵn sàng.", nil, nil)
		return
	}
	h.mu.Lock()
	if idx > len(h.list) {
		h.mu.Unlock()
		reply("Không có kịch bản số này.", nil, nil)
		return
	}
	id := h.list[idx-1].ID
	h.mu.Unlock()
	a.tgToggleFlowByID(ctx, cmd, id, on, reply, func(string) {})
}

func (a *App) tgToggleFlowByID(ctx context.Context, cmd notify.ControlCommand, id string, on bool, reply func(string, []byte, [][]notify.Button), answer func(string)) {
	h := a.flows.Load()
	if h == nil {
		answer("Chưa sẵn sàng")
		return
	}
	h.mu.Lock()
	l := slices.Clone(h.list)
	i := slices.IndexFunc(l, func(f flows.Flow) bool { return f.ID == id })
	if i < 0 {
		h.mu.Unlock()
		answer("Không tìm thấy")
		reply("Kịch bản không còn tồn tại.", nil, nil)
		return
	}
	if on && !l[i].Ready() {
		h.mu.Unlock()
		answer("Chưa cấu hình xong")
		reply("⚠️ Kịch bản chưa cấu hình xong trên web, không thể bật.", nil, nil)
		return
	}
	l[i].On = on
	name := l[i].Name
	if err := h.put(ctx, l); err != nil {
		h.mu.Unlock()
		answer("Lỗi lưu")
		reply("⚠️ Không lưu được: "+err.Error(), nil, nil)
		return
	}
	h.mu.Unlock()
	a.notify(rpc.NotifyFlows, rpc.FlowsChanged{ID: id})
	a.auditTelegram(ctx, cmd, "telegram.flow", name, map[string]any{"id": id, "on": on})
	if on {
		answer("Đã bật " + shortLabel(name, 20))
	} else {
		answer("Đã tắt " + shortLabel(name, 20))
	}
	a.tgListFlows(reply)
}

func (a *App) tgMute(ctx context.Context, cmd notify.ControlCommand, mins int, reply func(string, []byte, [][]notify.Button), answer func(string)) {
	var until time.Time
	if mins > 0 {
		until = time.Now().Add(time.Duration(mins) * time.Minute)
	}
	if _, err := a.alerts.MuteIdentity(ctx, cmd.IdentityID, until); err != nil {
		answer("Lỗi")
		reply("⚠️ Không đổi được chế độ im lặng: "+err.Error(), nil, nil)
		return
	}
	a.auditTelegram(ctx, cmd, "telegram.mute", cmd.IdentityID, map[string]any{"minutes": mins})
	if mins == 0 {
		answer("Đã bật lại cảnh báo")
		reply("🔔 Đã bật lại cảnh báo Telegram.", nil, a.tgMenuRows(ctx, cmd.IdentityID))
		return
	}
	msg := fmt.Sprintf("🔕 Đã tạm im cảnh báo Telegram trong %d phút (đến %s). Lệnh điều khiển vẫn hoạt động bình thường.", mins, until.Local().Format("15:04 02/01"))
	answer("Đã tạm im cảnh báo")
	reply(msg, nil, [][]notify.Button{{{Text: "🔔 Bật lại ngay", Data: tgData("mu:0")}, {Text: "🏠 Menu", Data: tgData("m")}}})
}
