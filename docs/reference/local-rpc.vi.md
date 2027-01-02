[English](local-rpc.md) · **Tiếng Việt**

# RPC cục bộ v1 (vnvr-core ⇄ giao diện desktop)

Kiểu Go ở `core/internal/rpc` và `core/internal/model`; kiểu TypeScript ở `ui/src/core/types.ts` phải khớp. Đổi hợp đồng thì sửa cả ba trong cùng một PR.

## Đường truyền

- **JSON-RPC 2.0**, mỗi bản tin là một dòng JSON kết thúc bằng `\n` (newline-delimited).
- Windows: named pipe `\\.\pipe\vnvr-core`. macOS/Linux: unix socket `<dataDir>/core.sock`, quyền `0600`.
- `<dataDir>`: `%LOCALAPPDATA%\VNVR` (Windows), `~/Library/Application Support/VNVR` (macOS), `$XDG_DATA_HOME/vnvr` (Linux).
- **Token cục bộ:** `vnvr-core` tạo `<dataDir>/core.token` (32 byte ngẫu nhiên, hex) lúc khởi động, chỉ người dùng đã cài app đọc được (ACL trên Windows, `0600` trên Unix). Bản tin đầu tiên phải là `hello` kèm token; sai token thì core trả lỗi `1001` và đóng kết nối.
- Giao diện Tauri: phần Rust mở pipe/socket, đọc token, và đưa ra hai thứ cho webview: lệnh `rpc(method, params)` và sự kiện `core://notify` cho notification. Webview không tự đọc file token.

## Phương thức

| Phương thức | Tham số | Kết quả |
|---|---|---|
| `hello` | `{proto: 1, client, token}` | `{proto, coreVersion, role}` |
| `devices.list` | — | `{devices: Device[], groups?: DeviceGroup[], order?: {[unitId]: string[]}}` — `groups`: nhóm camera của máy này (`{id, name, channels?}`; `channels`: `[{deviceId, channel}]`, các kênh của đầu ghi có trong nhóm), vắng khi chưa có nhóm. Thiết bị trong nhóm có `groupId`. `order`: thứ tự camera người dùng đã kéo thả, theo id đầu ghi hoặc `g:<groupId>`, mỗi khóa `<deviceId>:<channel>`; camera không có trong đó xếp sau, theo thứ tự danh sách |
| `devices.order.set` | `{unitId, keys}` | `{}` — lưu thứ tự camera của một đầu ghi hoặc nhóm; `keys` rỗng: về thứ tự lúc thêm. `1003` nếu không có đầu ghi/nhóm, `1200` nếu có camera không thuộc nó. Phát `devices.changed` |
| `groups.add` | `{name, deviceIds?, channels?}` | `{group}` — tạo nhóm camera (tên 1–100 ký tự), chuyển các camera `deviceIds` vào và thêm các kênh `channels` của đầu ghi. `deviceIds` chỉ nhận thiết bị có đúng một kênh (camera lẻ: RTSP, IP camera), đầu ghi thì `1200`. `channels` chỉ nhận kênh của đầu ghi (`1003` nếu không có); kênh vẫn nằm trong đầu ghi và có thể thuộc nhiều nhóm |
| `groups.update` | `{groupId, name, channels?}` | `{group}` — đổi tên nhóm; `channels` thay danh sách kênh, không gửi thì giữ nguyên. `1003` nếu không có |
| `groups.remove` | `{groupId}` | `{}` — xóa nhóm; camera trong nhóm vẫn giữ, đứng riêng (`groupId` rỗng) |
| `devices.add` | `{host, port?, vendor?, username, password, name?, rtspUrl?, groupId?, source?, videoKey?, askVideoKey?}` | `{device}` — `videoKey` là mật khẩu mã hóa luồng của thiết bị; thiếu thì trả `1105` nếu có `askVideoKey`, không có `askVideoKey` thì vẫn thêm với `info.videoLock` là `"needed"`. `videoLock`: `""`, `"open"`, `"needed"`, `"wrong"`, `"foreign"` (không mở được). `groupId` đưa camera mới vào nhóm (`1003` nếu nhóm không có, `1200` nếu thiết bị có nhiều kênh) |
| `webcams.list` | `{}` | `{supported, webcams: [{id, name, deviceId?}]}` — camera của máy này (Windows, macOS), không mở camera. Thêm bằng `devices.add` `{vendor: "webcam", serial: <id>, host: "", username: "", password: "", name?}`; core mở thử camera một lần. Chỉ trên máy này. Hãng `phone` là camera của điện thoại đã ghép: chỉ điện thoại tự thêm (`phonecam.*`, xem [hub-protocol.vi.md](hub-protocol.vi.md)) |
| `devices.remove` | `{deviceId}` | `{}` |
| `devices.refresh` | `{deviceId}` | `{device}` (dò lại kênh) |
| `diag.report` | `{deviceId?, reportId?, labelModel?, symptom?, appVersion?}` | `{reportId, text}` — báo cáo camera để gửi đội VNVR (văn bản tiếng Anh, đã lọc: không có mật khẩu, tên đăng nhập, serial, IP, tên miền, MAC đầy đủ, tên thiết bị/kênh). Có `deviceId`: hỏi lại thiết bị ngay rồi ghép các lỗi gần đây; có `reportId`: dựng lại báo cáo đã làm với ghi chú mới, không hỏi thiết bị; không có cả hai: lần `devices.add` lỗi gần nhất (`1003` nếu không có). Chỉ trên máy này |
| `diag.debug.get` / `diag.debug.set` | — / `{on}` | `{on, until?}` — chế độ gỡ lỗi: log chi tiết (cả go2rtc, go2rtc khởi động lại), tự tắt sau 24 giờ. Chỉ trên máy này |
| `discovery.scan` | `{timeoutMs?}` (mặc định 3000, tối đa 10000) | `{found: Found[]}` |
| `tools.scan` | `{timeoutMs?}` (thời gian nghe giao thức, mặc định 3000, tối đa 10000; cả lần quét ≤ 15 s) | `{hosts: Host[]}`: mọi thiết bị trong LAN (camera, đầu ghi, router, máy tính, máy in, điện thoại, khác); `deviceId` khi địa chỉ thuộc thiết bị đã thêm. Chỉ máy cục bộ |
| `tools.connect` | `{host, port?, vendor?, mac?, username, password}` | `{id: "tool-…", vendor, info, caps}` cho thiết bị chưa thêm; hoặc `{deviceId}` nếu địa chỉ đã có trong VNVR. `id` dùng được ở `devices.config.*`, `devices.password.change`, `devices.reboot` thay cho `deviceId`; đăng nhập chỉ giữ trong bộ nhớ, hết hạn sau 30 phút không dùng, không vào vault. Chỉ máy cục bộ |
| `tools.close` | `{id}` | `{}`: bỏ đăng nhập công cụ |
| `tools.activate` | `{host, port?, vendor: "hikvision"\|"dahua", mac?, password}` (Dahua cần `mac`) | `{username: "admin"}`: đặt mật khẩu admin cho thiết bị xuất xưởng. `1200` khi mật khẩu không hợp lệ hoặc thiết bị đã kích hoạt; `1104` khi hãng hoặc firmware cần công cụ của hãng. Ghi nhật ký `tools.activate` (IP, MAC, hãng, kết quả; không ghi mật khẩu). Chỉ máy cục bộ |
| `live.open` | `{deviceId, channel, stream: "main"\|"sub", check?, again?}` (`check`: đăng nhập thử thiết bị trước; `again`: lý do mở lại, chỉ để ghi log) | `{trackId, webrtcUrl, mseUrl, token, expiresAt, codec, quality?}`. `quality: "standard"` chỉ có với camera của Hub từ xa: Hub đã gửi luồng phụ thay luồng chính vì video đi qua TURN và Hub vượt hạn mức |
| `live.close` | `{trackId}` | `{}` |
| `snapshot.get` | `{deviceId, channel}` | `{mime, data}` (data là base64) |
| `settings.get` | `{key}` | `{value}` |
| `settings.set` | `{key, value}` | `{}` |
| `talk.open` | `{deviceId, channel}` | `{talkId, sampleRate}` — mở loa thiết bị (RTSP backchannel; ISAPI cho camera Hikvision đơn). Mỗi thiết bị một phiên; `1104` nếu thiết bị không nhận đàm thoại |
| `talk.data` | `{talkId, data}` (PCM 16-bit mono little-endian ở `sampleRate`, base64) | `{}` — gửi lần lượt, không song song; im lặng 5 s thì phiên tự đóng |
| `talk.close` | `{talkId}` | `{}` |
| `ptz.move` | `{deviceId, channel, pan, tilt, zoom}` (tốc độ −1..1) | `{}`. Gửi lại mỗi ≤ 300 ms khi còn giữ nút; core tự dừng nếu 500 ms không có lệnh mới |
| `ptz.stop` | `{deviceId, channel}` | `{}` |
| `ptz.preset.goto` | `{deviceId, channel, preset}` (từ 1) | `{}` |
| `recordings.search` | `{deviceId, channel, from, to, source?}` (RFC 3339, tối đa 8 ngày) | `{recordings: [{start, end, event}]}` — `source: "computer"` là bản ghi trên chính máy này; các đoạn đã ghi, cũ trước, đoạn liền nhau được gộp. Driver đổi sang giờ của đầu ghi. Hiện có: Dahua |
| `playback.open` | `{deviceId, channel, start, stream, speed?, source?, check?}` (`check`: xem bản ghi có mã hóa không trước khi phát, có thì `1105`) | `source: "computer"` phát file ghi trên máy này và kết thúc ở chỗ ngắt quãng đầu tiên. Như `live.open`: `{trackId, webrtcUrl, mseUrl, token, expiresAt, codec}`. Mỗi lần mở là một luồng riêng; tua = mở lại tại thời điểm mới; đóng bằng `live.close`. Đầu ghi cũ chỉ phát lại luồng chính, `codec` là codec thật go2rtc nhận được. `speed` là 1, 2, 4 hoặc 8 (mặc định 1, giá trị khác trả lỗi 1200); đổi tốc độ = mở lại tại thời điểm đang xem với `speed` mới. Ở tốc độ > 1 UI nên tắt tiếng (âm thanh không phát nhanh được) |
| `clip.start` | `{trackId, boxes?}` (track của phiên này, live hoặc playback) | `{clipId, path}` — core chép nguyên luồng (không mã hóa lại) vào file MP4 phân mảnh trong `Movies/VNVR` (macOS) hoặc `Videos/VNVR` (Windows). Giữ luồng kể cả khi track đóng; tự dừng sau 2 giờ hoặc khi phiên đóng |
| `clip.stop` | `{clipId}` | `{path, bytes, sha256}` (SHA-256 ghi vào nhật ký kiểm tra); `1104` nếu chưa ghi được gì (file bị xóa) |
| `clip.boxes.cancel` | `{clipId}` | `{}` — dừng tạo bản có khung AI. Khi `clip.start` có `boxes` (chỉ xem trực tiếp: `{people, vehicles, others, zones?, trimMs?, labels?, glyphs?, plates?, icons?, badge?, brand?}`), dừng ghi xong core tạo thêm file `…-AI.mp4`; clip gốc giữ nguyên. `clip.stop` trả thêm `boxes: true`, rồi thông báo `clip.boxes` `{clipId, state, progress, path?, bytes?}` |
| `events.list` | `{deviceId?, channel?, kind?, from, to, limit?}` (RFC 3339, tối đa 31 ngày; `channel` cần `deviceId`; `limit` mặc định 200, tối đa 1000) | `{events: Event[]}` — sự kiện bắt đầu trong `[from, to)`, mới nhất trước. Core giữ sự kiện 30 ngày. Thiết bị báo lặp lại (cùng kênh, cùng loại, nghỉ ngắn) là một sự kiện: khi nó tiếp diễn, `events.new` gửi lại cùng `id` và không có `end` |
| `events.snapshot` | `{id}` | `{mime, data}` (base64) — ảnh core chụp lúc sự kiện bắt đầu, khi `event.snapshot` là `true`; `1003` nếu không có ảnh. Mỗi kênh tối đa 1 ảnh / 15 giây; không chụp cho `videoloss`; `motion` và `other` của thiết bị chỉ chụp khi có cảnh báo sắp gửi; ảnh đen bị bỏ. Có ảnh thì core gửi lại `events.new` cùng `id` với `snapshot: true` |
| `ai.settings.get` | `{deviceId, channel}` | `{enabled, available, running, provider?, error?}` — AI của VNVR cho một kênh. `enabled` mặc định `false`. `available: false` khi máy này thiếu `vnvr-ai`, model hoặc ONNX Runtime (khi đó bật vẫn được lưu nhưng không chạy); `running`: tiến trình `vnvr-ai` đang chạy (chỉ chạy khi có ít nhất một kênh bật); `provider`: `coreml` hoặc `cpu`; `error`: lỗi gần nhất của bộ phát hiện, tiếng Anh |
| `ai.settings.set` | `{deviceId, channel, enabled?, kinds?, sensitivity?, zones?, cooldownSec?, plates?}` | Như `ai.settings.get`. Bật thì core lấy luồng phụ của kênh qua go2rtc (dùng chung với Live, không mở thêm kết nối tới đầu ghi), gửi cho `vnvr-ai`, và lưu mỗi lần xuất hiện người/xe thành `Event` với `source: "ai"`, `kind: "person"\|"vehicle"`, `raw` là lớp (`person`, `car`, `motorcycle`, `bus`, `truck`, `bicycle`), kèm ảnh khung hình gốc, không che (`events.snapshot`). Sự kiện mở khi đối tượng đã ở ≥ 1 s (khoảng 1 s sau khi xuất hiện) và đóng 10 s sau khi đối tượng cuối cùng rời khung. Trường vắng mặt giữ giá trị cũ; `ai.settings.get/set` trả thêm `config: AIChannelConfig` và `classes` (lớp của bộ phát hiện đang dùng). Bộ lọc loại và vùng chạy trong `vnvr-ai` sau tracker (điểm đáy giữa của khung phải nằm trong một vùng; không vùng = cả khung hình). Sai giới hạn thì `1200` |
| `ai.download` | `{}` | `{state, received, total, error?}` — bắt đầu (hoặc thử lại) tải tệp AI một lần: model YOLOX và ONNX Runtime theo `models/manifest.json`, kiểm SHA-256 từng tệp, lưu vào `<dataDir>/ai`. `ai.settings.set` với `enabled: true` cũng tự bắt đầu tải. `state`: `idle`, `downloading`, `done`, `failed`. `1104` nếu máy không có ONNX Runtime phù hợp. Khi tệp chưa có, `ai.settings.get/set` trả thêm `download` và không coi đó là lỗi |
| `ai.search` | `{channels: [{deviceId, channel}] (1–16), from, to (≤ 7 ngày), kinds?: ("person"\|"vehicle"\|"other")[]}` | `{results: Appearance[], coverage: [{deviceId, channel, analyzed, missing, unrecorded}], jobId?}` — tìm người/xe trong bản ghi. Trả ngay những gì đã phân tích; phần có bản ghi mà chưa phân tích thì core tạo job quét (`jobId`), kết quả mới đến qua `ai.result`. `Appearance {id, deviceId, channel, kind, class?, start, end, maxCount, score, picture, source: "scan"}`. Tối đa 1000 kết quả mỗi kênh. Lỗi: `1200` tham số sai, `1003` không có camera, `1104` máy không có AI |
| `ai.plates.search` | `{channels: [{deviceId, channel}] (1–64), from, to (≤ 31 ngày), plate: {text, mode: "exact"\|"prefix"\|"fuzzy"\|"pattern", maxDistance? (≤ 2, mặc định 1)}, confidence?: "high"\|"medium"\|"low", limit? (≤ 200, mặc định 50)}` | `{results, cameras, truncated}` — tìm biển số đã đọc trên các kênh bật "Đọc biển số". Mỗi kết quả có `plate` (chuẩn hóa), `display` (`51F-123.45`), `confidence` (`high\|medium\|low\|unreadable`), `alts`, `match: {mode, distance, edits: [{pos, want, got, kind: "confusable"\|"other"\|"insert"\|"delete"}], alt?}`, ảnh `plateJpeg`/`vehicleJpeg` (base64). `cameras[].readability`: `good\|partial\|none\|unknown`. Biển "không đọc được" chỉ khớp ở chế độ `fuzzy` qua cách đọc khác. Lọc thêm `classes` (id loại biển, `none` = không thuộc loại nào) và `colors` (màu nền biển); có một trong hai thì được dùng `mode: "all"` với `text` rỗng. Mỗi kết quả có `color`, `classId`, `className`. Quyền `search`, ghi nhật ký. Lỗi: `1200` tham số sai, `1003` không có camera, `1104` máy không có AI |
| `ai.plates.recent` | `{before? (id), readOnly?, limit? (50, tối đa 200)}` | `{plates, more}`: xe vừa đọc biển khi xem trực tiếp, mới nhất trước; có xe mới thì gửi thông báo `ai.plates.changed` |
| `ai.seen.recent` | `{channels (1–64), before? (id), limit? (tối đa 50), from?, to?, kinds?, classes?, violations?, object? (id), text? (tối đa 40 ký tự: một phần biển số, tên xe hoặc tên người quen)}` | `{seen, more}`: người và xe vừa rời khung hình, mới nhất trước, kèm `crossings` (vạch đã qua), `plate`, `vehicle` (xe trong danh sách), `person` (người đã nhận ra) và `violations`; có mới thì gửi thông báo `ai.seen.new` `{deviceId, channel}`. Không mở cho điện thoại đã ghép |
| `ai.seen.scene` | `{id}` | `{mime, data, box}`: toàn cảnh camera lúc thấy rõ vật đó nhất, ảnh giữ nguyên, và vị trí của vật (0..1). Chỉ giữ trong bộ nhớ cho 200 vật mới nhất; không có thì báo `not_found` |
| `ai.plates.log` | `{text?, near?, status?: "read"\|"unread", deviceId?, channel?, class?, from?, to?, fromTime?, toTime? ("HH:MM"), list?: "yes"\|"no", group?, offset?, limit? (50, tối đa 200)}` | `{plates, total, counts: {total, today, read, unread, listed}}` — mọi lượt xe còn giữ (30 ngày) trên tất cả camera, mới nhất trước. `text` là một phần bất kỳ của biển hoặc mẫu có `?` và `*`; `near` thêm biển gần giống; `fromTime` sau `toTime` là khung giờ qua nửa đêm; `list`, `group` theo danh sách xe. `counts` không theo bộ lọc. Chỉ trên máy này. Lỗi `1200` |
| `ai.plates.classes.get` | `{}` | `{scheme: "off"\|"vn"\|"custom", classes, effective, presets, colors}`: màu biển nghĩa là gì ở đây. Chưa cài: giao diện tiếng Việt thì `vn`, ngôn ngữ khác thì `off` |
| `ai.plates.classes.set` | `{scheme, classes?}` (custom: ≤ 16 loại `{id: [a-z0-9_-]{1,24}, name ≤ 40, colors?, pattern?}`, mỗi loại cần màu hoặc mẫu) | như `get`. Ghi nhật ký `ai.plate.classes`. Chỉ trên máy này; `settings.set` từ chối khóa `ai.plateClasses`. Lỗi `1200` |
| `ai.people.list` | `{}` | `{people: [{id, name, consentBy, created, faces: [{id, created, picture, stale?}], lastSeen?}], review, available, maxPeople, maxFaces, goodFaces}`. Người thân đã đăng ký (known-people). Mọi `ai.people.*` chỉ trên máy này; vector khuôn mặt không bao giờ nằm trong kết quả. Lỗi `unsupported` khi core không có AI |
| `ai.people.add` / `rename` / `remove` | `{name ≤ 40, agreed: true}` / `{id, name}` / `{id}` | Người mới / `{}` / `{}`. `agreed` phải là `true`. `remove` xóa cả ảnh, vector và nhật ký. Ghi nhật ký `ai.people` |
| `ai.people.face.add` / `face.remove` | `{personId, data}` (JPEG/PNG base64, ≤ 8 MB) / `{id}` | `{face?, reason?, like?, unlike?}`: không giữ ảnh thì có `reason` (`no_face`, `many_faces`, `small`, `turned`, `dark`, `bright`, `blurred`); `like`: rất giống người khác / `{}` |
| `ai.people.seen` | `{review?, personId?, before?, limit?}` | `{seen: [{id, personId, name, deviceId, channel, at, last, status, score, picture?}], review}`, mới nhất trước. `review: true`: chỉ những lần chờ xác nhận |
| `ai.people.review` | `{id, right, learn?}` | Như `face.add`. `learn` (chỉ khi `right`) thêm ảnh đó vào bộ nhớ |
| `ai.people.recent` / `learn` | `{}` / `{id, personId}` | `{recent: [{id, deviceId, channel, at, picture?, why, likeId?, score?, looks, found, eyes?, turn?}], minutes}`: người vừa đi qua mà chưa nhận ra, chỉ trong bộ nhớ; `why`: `no_face`, `small`, `turned`, `near`, `nobody` / như `face.add` |
| `ai.people.actions.set` / `actions.test` | `{id, actions: {notice, message, picture, gapMin}}` (`gapMin`: 10, 30, 60, 240, 720) | `{}` / `{sent: ["telegram"\|"zalo"\|"webhook"]}`: gửi thử ngay một tin |
| `ai.gates.list` / `ai.gates.set` / `ai.gates.delete` / `ai.gates.rollcall` / `ai.gates.webhook.test` | xem [Sổ xe](#sổ-xe-ra-vào-aigates-aivisits-aivehicles) | Sổ xe ra vào: cổng, làn, tình trạng, điểm danh. Chỉ trên máy này |
| `ai.visits.list` / `ai.visits.update` / `ai.visits.export` | xem [Sổ xe](#sổ-xe-ra-vào-aigates-aivisits-aivehicles) | Lượt vào ra có ảnh, sửa biển, đóng thủ công, xuất CSV hoặc Excel |
| `ai.vehicles.list` / `ai.vehicles.set` / `ai.vehicles.delete` | xem [Sổ xe](#sổ-xe-ra-vào-aigates-aivisits-aivehicles) | Danh sách xe của đơn vị |
| `ai.vehicles.export` / `ai.vehicles.parse` | xem [Sổ xe](#sổ-xe-ra-vào-aigates-aivisits-aivehicles) | Xuất danh sách hoặc tệp mẫu (Excel/CSV); đọc tệp nhập, không lưu |
| `backup.get` / `backup.set` / `backup.run` | xem [webhooks-and-files.vi.md](webhooks-and-files.vi.md) | Cài đặt sao lưu định kỳ, trạng thái, các bản trong thư mục; sao lưu ngay. Chỉ trên máy |
| `backup.inspect` / `backup.restore` | `{path, passphrase}` | Xem trước một bản sao lưu; xếp lịch khôi phục rồi khởi động lại dịch vụ |
| `backup.connect` | `{kind, url?, user?, password?, region?, bucket?, vietnamese?}` | Trả `{url?, info}`; `url` là trang đăng nhập cần mở. Xem [cloud-backup.vi.md](cloud-backup.vi.md). Chỉ trên máy |
| `backup.disconnect` | `{kind}` | Quên kết nối; file đã tải lên vẫn còn |
| `backup.remoteFiles` / `backup.fetch` | `{kind}` / `{kind, id}` | Liệt kê bản sao lưu trên kho; tải một bản về để khôi phục |
| `offsite.get` / `offsite.set` | `{config, password?}` | Gửi clip và bản ghi lên kho của người dùng: cài đặt, trạng thái, camera. Xem [cloud-backup.vi.md](cloud-backup.vi.md). Chỉ trên máy, như mọi `offsite.*` |
| `offsite.estimate` | `{config}` | Dung lượng, băng thông ước tính và phần sẽ bị xóa ngay |
| `offsite.retry` / `offsite.scan` | `{}` | Thử lại file lỗi ngay; đọc lại kho để tìm file chưa biết |
| `offsite.files` | `{from?, to?, deviceId?, channel?, kind?, limit?}` | Liệt kê file trên kho, mới nhất trước |
| `offsite.unlock` | `{password}` | Mở file do máy khác mã hóa |
| `offsite.open` / `offsite.save` / `offsite.delete` | `{id}` / `{id}` / `{ids}` | Xem; lưu về máy; xóa trên kho (chỉ file của bản cài này) |
| `ai.pause` | `{paused}` | Tạm dừng hoặc bật lại AI trên mọi camera, cài đặt giữ nguyên. Trả `ai.status` (có `paused`, `features`) |
| `ai.scan.status` / `ai.scan.cancel` | `{jobId}` | `ScanProgress {jobId, state: running\|done\|cancelled\|failed, chunksDone, chunksTotal, failed, found, etaSec, query, created, error?}` / `{}`. Dừng thì giữ những gì đã tìm thấy. `1003` nếu không có job |
| `ai.scan.list` | `{}` | `{jobs: ScanProgress[]}`: job đang chạy và job đã xong trong 7 ngày, mới nhất trước |
| `ai.live.start` | `{channels: [{deviceId, channel}] (1–64), kinds?: ("person"\|"vehicle")[] (mặc định cả hai), notify?: bool}` | `{watchId, since}` — tìm trên Live: core phát hiện người/xe trên các kênh này từ `since`, kể cả kênh đang tắt AI, đến khi `ai.live.stop` hoặc kết nối đóng. `notify`: core gửi mỗi kết quả tới các kênh thông báo như một luật cảnh báo, kể cả camera không có luật (tối đa 1 tin/60 giây mỗi camera và loại). Không đổi cài đặt AI đã lưu. Kết quả là sự kiện AI bình thường (`events.new`, `source: "ai"`); client tự lọc theo kênh và loại. Lỗi: `1200` tham số sai, `1003` không có camera, `1104` máy không có AI |
| `ai.live.stop` | `{watchId}` | `{}`. Chỉ kết nối đã tạo mới dừng được; `1003` nếu không có |
| `ai.scan.notify` | `{jobId, notify}` | `{sent}`: gửi (hay thôi gửi) một tin Telegram/Zalo/webhook khi lượt quét kết thúc. `sent` là true nếu lượt quét đã xong từ trước và tin vừa được gửi. `1003` nếu không có job |
| `ai.live.list` | `{}` | `{watchIds}`: việc theo dõi của kết nối này còn chạy (core khởi động lại thì rỗng) |
| `ai.appearance.picture` | `{id}` | `{mime, data}`: ảnh của một kết quả (khung hình gốc). `1003` nếu không có |
| `ai.rules.types` | `{}` | `{types: [{type, group: "behaviour"\|"traffic", zone: "area"\|"line", classes, choices?, params: [{name, kind: "number"\|"enum", unit?, min?, max?, step?, default?, options?, defaultStr?}], ready}]}` — các loại quy tắc AI; loại `ready: false` chưa dùng được. Quy tắc của kênh đặt qua `ai.settings.set {rules}` (tối đa 16, sai → `1200`) |
| `ai.violations.list` | `{channels?: [{deviceId, channel}] (≤ 64), from?, to?, status?: "new"\|"confirmed"\|"dismissed", types?, before?, limit? (≤ 200)}` | `{violations: Violation[], unreviewed}` — mới nhất trước; `before`: id để lấy trang sau; `unreviewed`: số vi phạm "new" của cả truy vấn. `Violation {id, deviceId, channel, eventId?, objectId?, ruleId, ruleType, ruleName?, class?, start, at, zone?, detail, pictures, status, reviewedBy?, reviewedAt?, note?}`. Lỗi: `1200` tham số sai, `1003` kênh không có, `1104` máy không có AI |
| `ai.violations.review` | `{id, status, note? (≤ 500)}` | `Violation` sau khi duyệt; `status: "new"` đưa lại hàng chờ. Ghi nhật ký kiểm toán `ai.violation.review`. `1003` nếu không có |
| `ai.violations.picture` | `{id}` | `{mime, data}` (base64): ảnh toàn cảnh lúc vi phạm. `1003` nếu không có ảnh |
| `recording.config.get` | `{}` | `{enabled, dir, defaultDir, offline?, fallback?, network?, retentionDays, minFreePercent, free, total, used, paused?, channels, keepAwake, background: "service"\|"login"\|"app"}` — ghi hình trên máy tính này, song song với đầu ghi. `enabled` là công tắc tổng, mặc định tắt: chưa bật thì không kênh nào ghi, dù đã bật ghi cho kênh. `keepAwake` khi máy đang được giữ không ngủ (có kênh đang ghi). `background`: dịch vụ Windows, LaunchAgent chạy khi đăng nhập (macOS, chỉ với core trong VNVR.app), hoặc chỉ chạy tiếp sau khi đóng app. `offline`: thư mục đã chọn không trả lời, bản ghi vào `fallback` cho tới khi nối lại được. `network`: thư mục nằm trên máy khác. `dir` mặc định `VNVR/Recordings` trong thư mục Movies (macOS) hoặc Videos. `retentionDays` 0 là giữ đến khi ổ sắp đầy. `free`/`total` là ổ chứa `dir`, `used` là dung lượng bản ghi VNVR. `paused` khi ổ còn dưới 10% hoặc dưới 10 GB. `1104` nếu core không có bộ ghi |
| `recording.config.set` | `{enabled?, dir?, login?: {username, password}, retentionDays?, minFreePercent?}` | Như `recording.config.get`. `dir` phải là đường dẫn tuyệt đối, ghi được; `1200` kèm câu báo nếu không dùng được. `retentionDays` 0–3650, `minFreePercent` 5–90. File đã ghi giữ nguyên chỗ cũ và vẫn phát lại được. `login` dùng cho thư mục mạng trên Windows, lưu trong vault, không bao giờ trả lại |
| `recording.folder.check` | `{dir, login?}` | `{dir, network, free, total, speed}` — thử một thư mục (ghi rồi xoá file thử, `speed` tính bằng byte/s) mà chưa chọn |
| `recording.settings.get` | `{deviceId, channel}` | `{enabled, stream: "main"\|"sub", mode: "continuous"\|"schedule"\|"events", schedule, eventKinds, preSeconds, postSeconds, state: "off"\|"starting"\|"recording"\|"retrying"\|"paused"\|"waiting"\|"idle", error?, bitrate?}` — mặc định tắt, luồng `main`, `continuous`, đệm trước 5 s, sau 10 s, loại sự kiện người, xe, chuyển động, vượt hàng rào, xâm nhập. `schedule` là chuỗi 168 ký tự, mỗi ký tự một giờ từ thứ Hai 00:00 tới Chủ nhật 24:00 theo giờ địa phương của máy: `-` tắt, `c` ghi liên tục, `e` chỉ ghi khi có sự kiện. `waiting`: đang trong khung chỉ-sự-kiện, chưa có sự kiện; `idle`: lịch tắt giờ này. `bitrate` tính bằng bit/s trong ~10 s gần nhất |
| `recording.settings.set` | `{deviceId, channel, enabled, stream?, mode?, schedule?, eventKinds?, preSeconds?, postSeconds?}` | Như `recording.settings.get`; trường bỏ trống giữ giá trị cũ. `preSeconds` 0–30, `postSeconds` 0–120, `eventKinds` là các loại của `events.list` (cả sự kiện thiết bị và AI). Core lấy luồng của kênh qua go2rtc (dùng chung với Live và AI), cắt tại keyframe thành file MP4 ~10 phút (`<dir>/<device>/<kênh>/<ngày>/<giờ>-<main\|sub>.mp4`), thời gian media mỗi file bắt đầu từ 0. Ghi theo sự kiện: trong khung chỉ-sự-kiện core giữ luồng trong bộ nhớ (từ một keyframe, tối đa 48 MiB); khi sự kiện thuộc loại đã chọn bắt đầu, file bắt đầu từ phần đệm đó và ghi tới `postSeconds` sau khi sự kiện cuối kết thúc, các sự kiện chồng nhau nối vào cùng file. Mất kết nối thì thử lại, chờ tăng dần tới 1 phút |
| `recording.list` | `{deviceId, channel, from, to}` | `{files: [{id, start, end, size, stream, trigger: "continuous"\|"event"}]}` — file giao với `[from, to)`, cũ trước. `trigger` là `event` cho file ghi quanh sự kiện. Khoảng tối đa 31 ngày |
| `recording.open` | `{id}` | `{url, mime}` — URL trên gateway localhost cho thẻ `<video>`, có token, nhận Range, dùng được nhiều lần trong 1 giờ |
| `storage.get` | `{refresh?}` | `{measuring, measuredAt?, error?, pictures: [{kind, count, bytes, kept: {count, bytes}, ages: [{days, count, bytes}]}], recordings: [{trigger, count, bytes}], saved: {count, bytes}, disk: {free, total}, recordingDisk?, clearing?, cleared?}` — dung lượng ảnh và bản ghi. Core đo ở nền và trả lời ngay; còn `measuring` thì gọi lại. `ages` là số ảnh sẽ xóa khi chọn ảnh cũ hơn `days` ngày (0 là tất cả), `kept` là ảnh luôn được giữ. `recordingDisk` chỉ có khi bản ghi nằm trên ổ khác |
| `storage.folder.get` | `{}` | `{dir, defaultDir, inUse, offline?, network?, free, total, away?}` — nơi lưu ảnh tự động; `away` là các thư mục cũ đang không kết nối |
| `storage.folder.set` | `{dir, login?}` | Như `get`; `dir: ""` là thư mục mặc định. Ảnh mới vào `VNVR-pictures-<id>` trong đó, hoặc vào thư mục mặc định khi nó mất kết nối. Không chuyển ảnh cũ. Ghi nhật ký `pictures.folder` |
| `storage.folder.check` | `{dir, login?}` | Như `recording.folder.check` |
| `storage.pictures.clear` | `{kinds, before}` | Như `storage.get`, xóa ở nền, tiến độ trong `clearing`, kết quả trong `cleared`. `kinds`: `events`, `objects`, `plates`, `violations`, `scan`, `people`. Bản ghi dữ liệu vẫn còn, chỉ mất ảnh. Giữ ảnh vi phạm đã xác nhận, khuôn mặt đang chờ trả lời và ảnh đã thêm để nhận diện. Chỉ dùng trên máy này; giao diện web hỏi lại mật khẩu. Ghi nhật ký `pictures.clear` |
| `image.save` | `{deviceId, channel, data}` (JPEG/PNG base64, ≤ 10 MB) | `{path, sha256}` — lưu vào `Pictures/VNVR` (SHA-256 ghi vào nhật ký kiểm tra), tên file `<thiết bị>-<kênh>-<thời gian>` |
| `notify.config.get` | `{}` | `{identities: NotifyIdentity[], webhook: WebhookConfig, ready: string[]}` — các **tài khoản gửi tin** và webhook (xem dưới). `ready`: id đang bật và đủ thông tin để gửi (`webhook` cho webhook); rỗng thì mọi mục cảnh báo hiện "chưa cài đặt". Token, phiên đăng nhập, địa chỉ webhook và khóa ký không bao giờ được trả lại: chỉ có `tokenMasked` (`<bot id>:••••<4 ký tự cuối>`), `hasUrl`/`urlMasked` (`https://host/…`), `hasSecret` |
| `notify.config.set` | `{webhook?: {enabled, url?, secret?, quietStart?, quietEnd?}}` | Như `notify.config.get`. `url`/`secret` vắng mặt: giữ giá trị đã lưu; `""`: xóa; giá trị khác: thay, lưu vào vault. `url` http(s) tối đa 2048 ký tự, không chứa user:pass; `secret` 8–256 ký tự. `quietStart`/`quietEnd` dạng `HH:MM` giờ máy, cả hai hoặc không có; khoảng có thể qua nửa đêm. Sai thì `1200`. Camera nào cảnh báo, loại gì, lúc nào: theo quy tắc cảnh báo (`alerts.*`), không cấu hình ở đây |
| `notify.identity.set` | `{id?, provider?, name, enabled, chats: [{id, name?}], quietStart?, quietEnd?, token?}` | `NotifyIdentity`. Không có `id`: thêm bot mới (`provider` là `telegram` hoặc `zalo`, bắt buộc có `token`); Zalo Chat được thêm bằng `notify.signin.start`. `token` được kiểm tra với nhà cung cấp trước khi lưu; vắng mặt: giữ token cũ. Telegram: chat là số (nhóm/kênh âm) hoặc `@tenkenh`; Zalo Bot: `[A-Za-z0-9_.-]{1,64}`; Zalo Chat: `user:<số>` hoặc `group:<số>`. Tối đa 10 chat mỗi tài khoản. Lỗi: `1200` tham số sai, `1003` không có tài khoản, `1101` token sai |
| `notify.identity.remove` | `{id, accept?}` | `{}` — xóa tài khoản cùng token hoặc phiên đăng nhập. Đang có kịch bản dùng (`usedBy`) mà không có `accept: true` thì `1200` |
| `alerts.rules.list` | `{}` | `{rules: [{deviceId, channel, rule: {camera?: AlertPart, ai?: AlertPart}}]}` — quy tắc cảnh báo. `channel: 0` là mặc định của cả thiết bị. Mỗi phần (`camera`: sự kiện của thiết bị; `ai`: AI của VNVR) tra riêng: phần của kênh nếu có, không thì phần của thiết bị, không có cả hai thì không cảnh báo |
| `alerts.rules.set` | `{deviceId, channel, scope: 'camera' \| 'ai', part: AlertPart \| null}` | `{rules}` của thiết bị đó. Chỉ đổi phần `scope`, phần kia giữ nguyên. `null` xóa phần đó (kênh quay về theo thiết bị); hết cả hai phần thì xóa dòng. `1003` thiết bị hoặc kênh không có; `1200` scope sai, loại không hợp với scope (`ai` chỉ có `person`, `vehicle`, `other`), hoặc vùng không có trong cấu hình AI của kênh (`zones` chỉ ở phần `ai` của quy tắc kênh) |
| `alerts.recent` | `{limit?}` | `{items: AlertCheck[]}` — 50 lần kiểm tra gần nhất (mới nhất trước), chỉ trong bộ nhớ: sự kiện nào, kết quả (`sent`, `no-rule`, `rule-off`, `kind`, `zone`, `schedule`, `stale`, `cooldown`, `no-provider`, `quiet`). `alerts.*` chỉ dùng trong máy |
| `notify.test` | `{id}` (id tài khoản, hoặc `webhook`) | `{sent}` — gửi ngay một tin thử (kể cả khi `enabled` là `false`): mọi chat của tài khoản, hoặc một lần gọi webhook (`type: "vnvr.test"`). Lỗi: `1200` chưa có token, chat hoặc địa chỉ, hoặc webhook trả mã khác 2xx; `1101` token bị từ chối hoặc Zalo đã đăng xuất tài khoản; `1003` không có tài khoản, không có chat đó hoặc bot không được gửi vào; `1103` không kết nối được hoặc bị yêu cầu chờ (429) |
| `notify.verify` | `{provider: 'telegram' \| 'zalo', token}` | `{botId, botName}` — gọi `getMe` với token vừa nhập. Không lưu gì. Lỗi: `1101` token sai, `1200` sai dạng, `1103` không kết nối được |
| `notify.link.start` | `{id, removeWebhook?}` | `NotifyLinkState` với `state: "waiting"`, `code` 6 số, `expiresAt` (10 phút), `botName`. Core đọc tin mới của bot (`getUpdates`); tin chứa mã thì thêm chat đó vào bot và trả lời trong chat. Lần trước của cùng bot dừng. Lỗi như `notify.verify`, thêm `1104` bot đang gắn webhook (gửi lại với `removeWebhook: true` để gỡ) |
| `notify.link.status` | `{id}` | `NotifyLinkState {id, state: "" \| waiting \| linked \| failed \| expired \| stopped, code?, expiresAt?, botName?, chatId?, chatName?, error?: {code, message}}`; UI hỏi mỗi 2 s khi `waiting` |
| `notify.link.cancel` | `{id}` | `{}` — dừng chờ mã |
| `notify.signin.start` | `{id?, enabled, accept}` | `NotifySignInState` — đăng nhập Zalo Chat bằng mã QR. `accept: true`: người dùng đã được báo rủi ro với tài khoản, thiếu thì `1200`. Có `id`: đăng nhập lại đúng tài khoản đó. Mỗi lúc chỉ một lần đăng nhập |
| `notify.signin.status` / `notify.signin.cancel` | `{}` | `NotifySignInState {state, qr?, name?, id?, error?}`. `state`: `""`, `starting`, `qr` (`qr` là PNG base64), `scanned` (chờ xác nhận trên điện thoại), `done` (có `id`), `expired`, `declined`, `other` (quét bằng tài khoản khác với `id`), `failed`, `stopped` |
| `notify.threads` | `{id}` | `{items: [{id, name}]}` — bạn bè (`user:…`) và nhóm (`group:…`) của tài khoản Zalo Chat |
| `security.report` | `{deviceId?}` | `{devices: DeviceSecurity[], lastRunAt?, nextRunAt?}` — kết quả kiểm tra bảo mật gần nhất (không chạy lại), của một hoặc mọi thiết bị; thiết bị chưa kiểm tra lần nào thì không có trong danh sách. `lastRunAt`: lần gần nhất kiểm tra mọi thiết bị; `nextRunAt`: lần kiểm tra hằng ngày tới |
| `security.audit` | `{deviceId?}` | Như `security.report`, sau khi kiểm tra lại ngay (mỗi thiết bị tối đa 40 s, 4 thiết bị cùng lúc). Trả lời sau tối đa 25 s với những thiết bị đã xong; phần còn lại tới qua `security.changed`. Chỉ đọc, không đổi gì trên thiết bị (xem "Kiểm tra bảo mật") |
| `security.fix` | `{deviceId, action: "upnp.off"\|"p2p.off"}` | `{device: DeviceSecurity}` (đã kiểm tra lại). Chỉ gọi khi người dùng bấm sửa và xác nhận. `1104` nếu driver không có, `1200` cho `p2p.off` với thiết bị VNVR đang nối qua P2P của hãng (tắt sẽ mất chính kết nối đó) |
| `security.ack` | `{deviceId, findingId, ack}` | `{device: DeviceSecurity}` — "Giữ nguyên" (`ack: true`) hoặc bỏ (`false`). Ghi nhận theo nội dung của phát hiện: đổi cổng, đổi CVE… thì hiện lại. `1003` nếu không có phát hiện đó |
| `devices.update` | `{deviceId, name?, username?, password?, host?, port?, rtspUrl?, serial?, groupId?, videoKey?}` | `{device}` — `videoKey` được thử với video trước khi lưu (`""` là quên). Sửa thiết bị sau khi thêm: tên (1–100 ký tự), cách kết nối theo loại (`host`/`port` cho thiết bị kết nối trực tiếp, `rtspUrl` cho camera RTSP — tài khoản ghi trong URL chuyển vào vault, `serial` cho thiết bị qua cloud của hãng; trường của loại khác thì `1200`), tài khoản đăng nhập, nhóm camera (`groupId`, `""` là đưa ra khỏi nhóm). Địa chỉ hoặc tài khoản mới được thử với thiết bị trước khi lưu (sai thì `1101`/`1103`, không lưu gì); địa chỉ mới thì đọc lại danh sách kênh; trùng thiết bị khác thì `1200`. Lưu xong core mở lại luồng và kết nối sự kiện. Thiết bị một kênh: kênh mang tên của thiết bị. Chỉ thiết bị cục bộ |
| `devices.events.get` | `{deviceId}` | `{on, recording: [{channel, ai}], alerts: number[], flows: [{id, name}], clips: number[]}` — VNVR có nhận sự kiện của thiết bị không, và những gì đang dựa vào các sự kiện đó. `recording`: kênh ghi theo sự kiện (`ai`: AI của VNVR vẫn kích hoạt ghi); `alerts`: kênh có cảnh báo camera, `0` là chính thiết bị; `clips`: kênh gửi clip sự kiện lên nơi lưu trữ của người dùng. Chỉ thiết bị có `"events"` trong `capabilities` mới báo sự kiện |
| `devices.events.set` | `{deviceId, on}` | `{device}` — có hiệu lực ngay và giữ nguyên sau khi khởi động lại. Tắt thì core đóng kết nối sự kiện và kết thúc các sự kiện còn mở: không lưu, không phát, không chụp ảnh và không kích hoạt gì từ sự kiện của thiết bị. Sự kiện do AI của VNVR tạo vẫn chạy. Thiết bị đang tắt có `eventsOff: true`. Chỉ trên máy này |
| `devices.time.get` | `{deviceId}` | `DeviceTime = {supported, deviceTime?, computerTime, driftSeconds, zoneDiffers?, ok}` — đọc đồng hồ thiết bị. So **giờ tường** (đồng hồ hiện trên thiết bị) với giờ địa phương của máy này, vì đầu ghi gắn giờ đó vào bản ghi; `driftSeconds` = thiết bị − máy, `ok` khi lệch ≤ 60 s. `supported: false` khi driver không đọc được (RTSP, P2P) |
| `devices.time.sync` | `{deviceId}` | `DeviceTime` sau khi đặt — đặt giờ thiết bị theo máy này (Hikvision ISAPI kèm múi giờ của máy, Dahua `setCurrentTime`, ONVIF `SetSystemDateAndTime` thủ công). **Chỉ khi người dùng bấm**, không bao giờ tự đặt. `1104` nếu không hỗ trợ |
| `installer.status` | `{}` | `InstallerStatus = {enabled, name?, sharedUsername?, hasSharedPassword, handedOver?: {at, owner}, bulk?: BulkJob}` |
| `installer.set` | `{enabled, name?}` | `InstallerStatus` — bật/tắt chế độ thợ lắp đặt (khóa cài đặt `installer.mode`, `installer.name`). Tắt thì core xóa mật khẩu dùng chung khỏi bộ nhớ (ghi đè từng byte) |
| `installer.credentials.set` | `{username, password}` | `InstallerStatus` — tài khoản dùng chung cho thêm hàng loạt, **chỉ giữ trong bộ nhớ** của core (không vault, không đĩa, không log); `password` rỗng là xóa. Cần chế độ thợ lắp đặt đang bật. Core khởi động lại thì phải nhập lại |
| `installer.bulkAdd` | `{devices: [{host, port?, vendor?, name?}], namePattern?, startNumber?, username?, password?}` | `BulkJob = {id, running, total, done, added, failed, results: [{host, port?, name?, state, deviceId?, code?, error?}]}` — tối đa 256 thiết bị, 4 thiết bị song song, mỗi thiết bị đi qua `devices.add` (mật khẩu lưu riêng vào vault của từng thiết bị). Không có `username`/`password` thì dùng tài khoản dùng chung. `namePattern`: `{n}` số thứ tự từ `startNumber` (mặc định 1), `{nn}` hai chữ số, `{host}` địa chỉ; rỗng giữ tên của thiết bị. `state`: `pending`, `adding`, `added`, `exists` (đã có), `failed`, `canceled`. Một lần chỉ một đợt (`1200`) |
| `installer.bulk.status` | `{}` | `BulkJob` của đợt gần nhất; `1003` nếu chưa có |
| `installer.checklist` | `{}` | `{at, devices: ChecklistDevice[], recordingOnComputer, hub: {role, relayState?, owners, installer, ready}, security?: {method}}` — kiểm tra công trình: mỗi thiết bị `{deviceId, name, host?, reachable, code?, error?, channelsTotal, channelsOnline, offline?, recordingEnabled, recordingOnComputer, deviceFootage, deviceChecked, time?}`; `deviceFootage`/`deviceChecked`: số kênh (tối đa 32) có bản ghi trên đầu ghi trong 1 giờ qua. `security` chỉ có khi core có kiểm tra bảo mật (`security.report`, `security.audit` hoặc `security.check`; `method` là tên có thật) |
| `handover.receive.start` | `{long?, fresh?}` | `{link, qr, qrSize, fingerprint, exp, long, listening, port?, pending}` — Hiện mã nhận và chờ gói trên mạng nội bộ ([handover.vi.md](handover.vi.md)). `long`: mã mới sống 24 giờ thay vì 10 phút. `fresh`: thay mã còn hạn. Cổng đóng khi `stop`, ngắt kết nối hoặc hết hạn. Các phương thức `handover.*` chỉ dùng trong máy |
| `handover.receive.stop` | `{}` | `{}` — Đóng cổng; mã vẫn còn hạn |
| `handover.receive.open` | `{data}` | `HandoverPreview` — Mở liên kết `vnvr://handover` hoặc nội dung tệp `.vnvrh`. `1200` khi chưa có mã nhận hoặc không mở được bằng mã đó |
| `handover.receive.preview` | `{}` | `{preview?}` — Gói đang chờ xác nhận |
| `handover.receive.apply` | `{importId, plan, include?}` | `{added, changed, removed, needPassword}` — Không nhập gì nếu chưa gọi. `include`: khóa của mục `duplicate` hoặc `readd` vẫn muốn thêm. `1200` khi danh sách đã đổi |
| `handover.receive.discard` | `{}` | `{}` — Bỏ gói đang chờ |
| `audit.list` | `{from?, to?, kinds?, actor?, before?, limit?}` | `{entries: AuditEntry[], next?}` — mới nhất trước. `kinds`: đúng loại (`device.add`) hoặc nhóm (`device`). `actor`: `local`, `system` hoặc id thiết bị đã ghép. `limit` mặc định 100, tối đa 500; trang sau: `before = next` |
| `audit.verify` | `{}` | `{ok, checked, firstId?, lastId?, badId?, problem?}` — kiểm chuỗi băm. `problem`: `edited` (mục bị sửa), `missing` (mất mục ở giữa), `start` (mất mục đầu ngoài lần dọn của VNVR), `truncated` (mất các mục mới nhất) |
| `audit.export` | `{from?, to?, kinds?, actor?}` | `{path, count}` — ghi CSV `VNVR-audit-YYYYMMDD-HHMMSS.csv` vào `Documents/VNVR`; cột `id,time,kind,actor_kind,actor_id,actor_name,target,detail,prev_hash,hash`. Ô bắt đầu bằng `= + - @` được thêm `'` để bảng tính không chạy công thức. Bản thân việc xuất được ghi nhật ký (`export.audit`) |
| `notifications.list` | `{limit?}` | `{items: NoticeItem[], unread}` — trung tâm thông báo, mới nhất trước; `limit` mặc định 100, tối đa 200 |
| `notifications.add` | `{kind, level, params?, link?, key?}` | `{item}` — thêm một thông báo (vỏ Tauri dùng cho cập nhật). `kind` dạng `a.b` chữ thường, `level` thuộc `info`/`ok`/`warn`/`error`, `params` tối đa 16 cặp chuỗi ngắn, `link` là tên trang (`settings/about`, `hub`…), không phải URL. Có `key` và thông báo cùng `key` còn chưa đọc thì thay nó (đưa lên đầu) thay vì thêm mới. Sai thì `1200` |
| `notifications.markRead` | `{ids?}` | `{unread}` — đánh dấu đã đọc các `ids`, hoặc tất cả khi không có `ids` |
| `notifications.clear` | `{}` | `{unread: 0}` — xoá hết |
| `outages.get` | `{}` | `{config, status}` — theo dõi mất kết nối. `config`: `{enabled, waitSec (60–3600), send, to: [{account, chat}] (`{account: "webhook"}` là webhook; khi bật `send` phải có ít nhất một), quietStart?, quietEnd?, offDevices, offCameras: [{deviceId, channel}]}`. `status`: `{checked?, devices: [{id, name, state, since?, unstable?, refused?, cameras}], other}`; `state`: `ok`, `failing` (chưa đủ lâu để báo), `lost`, `unknown`, `off`, `skipped` |
| `outages.history` | `{before? (id), limit? (≤ 200)}` | `{items: [{id, kind, deviceId?, channel?, device?, camera?, cameras?, start, end?, reason?}], more}`; `kind`: `device`, `camera`, `recording`, `diskFull`, `diskAway`, `vnvr`. Giữ 365 ngày |
| `outages.config.set` | `config` | Như `outages.get` |
| `system.info` | `{}` | `{coreVersion, go2rtcVersion?, clipBoxes?}` — phiên bản core và go2rtc (vắng khi go2rtc chưa chạy); `clipBoxes`: máy này vẽ được khung AI lên clip |

PTZ chỉ áp dụng cho kênh có `hasPtz: true`. Driver không hỗ trợ thì trả `1104`.

Notification từ core: `devices.changed` (không tham số: gọi lại `devices.list`), `stream.state {trackId, state: "playing"|"reconnecting"|"offline"|"closed", reason?}` và `events.new {event}` — gửi khi sự kiện bắt đầu (`end` vắng mặt) và gửi lại với cùng `id` khi sự kiện kết thúc; `ai.download {state, received, total, error?}` — tiến độ tải tệp AI, khoảng 4 lần mỗi giây khi đang tải; `handover.receive.changed` (không tham số: có gói đến hoặc mã hết hạn); `security.changed {devices}` sau mỗi lần kiểm tra bảo mật (kể cả `security.ack`); `security.alert {deviceId, deviceName, finding}` khi lần kiểm tra hằng ngày thấy một phát hiện mức `warn`/`critical` mới; `ai.result {jobId, appearance}` cho mỗi kết quả mới của một job quét bản ghi; `ai.scan.progress` (`ScanProgress`) tối đa 1 lần/giây mỗi job, và luôn gửi khi job bắt đầu, xong hoặc bị dừng.

**Sự kiện từ thiết bị:** core giữ một kết nối nhận sự kiện cho mỗi thiết bị có driver hỗ trợ (Dahua: `eventManager.cgi?action=attach`, Hikvision: ISAPI `alertStream`), mở khi thêm thiết bị hoặc khi core khởi động, đóng khi xóa thiết bị. Rớt kết nối thì nối lại sau 1 s, gấp đôi tới 1 phút; sai mật khẩu hoặc thiết bị không hỗ trợ thì chờ 15 phút để không làm thiết bị khóa tài khoản. `start`/`end` là giờ core nhận được tín hiệu (không dùng đồng hồ thiết bị). Sự kiện còn mở khi core tắt được đóng lúc core khởi động lại.

**Tài khoản gửi tin:** thêm bao nhiêu cũng được cho mỗi loại `telegram` (bot), `zalo` (Zalo Bot), `zalochat` (tài khoản Zalo cá nhân, qua thư viện không chính thức zca-js); webhook chỉ có một. Mỗi sự kiện mới (thiết bị hoặc AI của VNVR) được kiểm theo phần quy tắc tương ứng của kênh (`alerts.*`); khớp thì core gửi tới **mọi tài khoản đang bật, sẵn sàng và không trong giờ yên lặng của chính nó**, cùng webhook. Không có provider nào sẵn sàng: kết quả `no-provider`; tất cả đang yên lặng: `quiet`. Telegram: Bot API, `sendPhoto` kèm ảnh sự kiện nếu có (chờ ảnh tối đa 8 s), không thì `sendMessage`. Zalo: Zalo Bot API (`https://bot-api.zaloplatforms.com/bot<token>/<method>`, thân JSON), `sendPhoto` tải ảnh lên (multipart) như Telegram, ảnh bị từ chối (400/424) thì gửi chữ. Zalo Chat: zca-js chạy trong core bằng goja, chỉ được kết nối https tới `zalo.me`, `zaloapp.com`, `zadn.vn`, `zdn.vn`; core chỉ gửi, không nghe tin nhắn. Token bị từ chối hoặc Zalo đăng xuất tài khoản: `state` thành `lost` và báo một lần (`identity.lost`). Webhook: `POST` JSON `{type: "vnvr.alert", version: 1, event: {id, kind, source, deviceId, deviceName, channel, camera, start}, text, picture?}` (`picture` là JPEG base64), header `X-VNVR-Signature: sha256=<HMAC-SHA256 của thân bằng secret>` khi có secret; mã 2xx là thành công. Nội dung: loại sự kiện, tên camera, tên thiết bị, giờ máy; theo `ui.language` (`vi` hoặc tiếng Anh). Mỗi kênh chỉ một cảnh báo **mỗi phần** (camera, AI) trong `cooldownSec` của phần đó; trạng thái sau của cùng sự kiện (có ảnh, kết thúc) không gửi lại, trừ `videoloss` và `tamper`: gửi thêm một tin khi đã hết, kèm thời lượng (webhook: `vnvr.alert.over`); `videoloss` chờ 20 s trước khi báo; sự kiện bắt đầu quá 5 phút trước thì bỏ. Gửi bất đồng bộ qua hàng đợi 32 tin, không bao giờ chặn việc nhận sự kiện; đầy thì bỏ và ghi log. Lỗi mạng hoặc 5xx thử lại tối đa 4 lần, chờ 2 s rồi gấp đôi; 429 thì chờ đúng `retry_after`/`Retry-After` (tối đa 5 phút). Token, địa chỉ webhook và secret chỉ nằm trong vault (`notify/<id>/token` cho token hoặc phiên đăng nhập, `notify/webhook/url`, `notify/webhook/secret`), không ghi log, không đưa vào thông báo lỗi; phần còn lại lưu ở khóa cài đặt `notify.identities`, `notify.webhook`. Bot của bản cũ (`notify.telegram`, `notify.zalo`) được chuyển sang tự động, giữ id `telegram` và `zalo`; khóa `notify.*` không ghi được bằng `settings.set`.

**Kiểm tra bảo mật:** P2P/cloud của hãng đang bật là `info`. Mỗi thiết bị:

| `id` | Mức | Kiểm tra |
|---|---|---|
| `p2p` | info | Driver đọc P2P của hãng: Dahua `configManager.cgi?action=getConfig&name=T2UServer` (Easy4IP), Hikvision `GET /ISAPI/System/Network/EZVIZ` (Hik-Connect). `action: "p2p.off"` trừ khi VNVR nối thiết bị qua P2P |
| `upnp` | warn | Dahua `name=UPnP` (+ `netApp.cgi?action=getUPnPStatus`), Hikvision `/ISAPI/System/Network/UPnP` (+ `/ports/status`); `params.ports` là các cổng đã mở trên router. `action: "upnp.off"` |
| `password.default` / `password.weak` | critical / warn | So **mật khẩu đã lưu** (thiết bị vừa chấp nhận nó) với danh sách mặc định của hãng và mật khẩu dễ đoán. Không thử mật khẩu nào khác |
| `firmware.<CVE>` | theo CVE | Ngày build của firmware so với danh sách đi kèm `core/internal/security/vulns.json` (nguồn: NVD, CISA, cảnh báo của hãng). `uncertain: true` khi hãng chỉ liệt kê theo model: UI ghi "có thể bị ảnh hưởng"; `links` là nguồn |
| `telnet` / `ssh` | warn / info | Chỉ mở kết nối TCP tới cổng 23 / 22 rồi đóng, không gửi gì |
| `http` | info | Cổng 443 không mở và core nói chuyện với thiết bị bằng HTTP |
| `onvif.anonymous` | warn | `GetDeviceInformation` không kèm tài khoản tới `/onvif/device_service` mà thiết bị vẫn trả lời |

Thiết bị nối qua P2P của hãng không có địa chỉ để kiểm tra cổng, nên bỏ qua ba dòng cuối. `title`, `detail`, `fix` là câu tiếng Anh làm key cho `t()`, `{tên}` lấy từ `params`. Lần kiểm tra lỗi (sai mật khẩu, mất kết nối) có `error` và giữ phát hiện của lần trước. Core kiểm tra mọi thiết bị 2 phút sau khi khởi động (hoặc một ngày sau lần trước, lấy mốc muộn hơn), rồi mỗi 24 giờ; phát hiện `warn`/`critical` mới (chưa có lần trước, chưa "Giữ nguyên") được ghi log và gửi `security.alert`. Các phương thức `security.*` chỉ dùng cục bộ, không có trong ACL từ xa. Kết quả lưu trong khóa cài đặt `security.*`, `settings.set` không ghi được.
Notification thêm: `installer.changed` (`InstallerStatus`), `installer.bulk` (`BulkJob`, mỗi khi một thiết bị đổi trạng thái), `audit.new` (`AuditEntry`).
**Nhật ký kiểm tra:** bảng `audit_log` chỉ thêm, không sửa. `AuditEntry = {id, time, kind, actor: {kind: "local"|"remote"|"system", id?, name?}, target?, detail?, hash}`. `actor.local` là giao diện trên máy này, `remote` là thiết bị đã ghép (qua Hub), `system` là core tự làm (dọn nhật ký, hết hạn bảo trì). `hash` = SHA-256 (hex) của `"vnvr-audit-v1"`, `prev_hash`, `id`, thời gian (ms Unix), `kind`, `actor_kind`, `actor_id`, `actor_name`, `target`, `detail` (JSON), mỗi trường viết `<độ dài>:<giá trị>\n` (hàm `audit.Hash`). `prev_hash` của mục đầu tiên là rỗng; sau lần dọn, hash trước của mục cũ nhất còn lại được giữ ở khóa `audit.anchor`. Bản sao `id + hash` của mục mới nhất nằm trong vault (`audit/head`) để phát hiện việc xóa các mục cuối. Loại mục: `device.add/remove/edit/credentials/timeSync`, `recording.config/settings`, `hub.config/pair/clientUpdate/clientRevoke/handover/maintenanceEnd/connect`, `session.start/end`, `security.fix`, `settings.change`, `ptz.remote` (chỉ người dùng từ xa; `ptz.move` tối đa 1 mục/phút/kênh, `ptz.preset.goto` luôn ghi), `export.clip/image/audit`, `installer.mode`, `pictures.clear`, `audit.pruned`. **Không bao giờ ghi bí mật:** khóa nào chứa `password`, `token`, `secret`, `key`, `credential`, `pin`, `url`, `otp` bị bỏ khỏi `detail`, chuỗi dài bị cắt ở 200 ký tự, `settings.change` không ghi giá trị của khóa trông như bí mật và bỏ qua `ui.wall.*`, `ui.window*`. Core dọn mục cũ hơn `audit.retentionDays` (mặc định 365, cho phép 30–3650, đặt bằng `settings.set`) mỗi ngày một lần.
**Trung tâm thông báo:** core lưu thông báo trong SQLite (bảng `notices`), giữ 200 cái mới nhất, nên mọi cửa sổ và khay hệ thống thấy cùng danh sách và cùng số chưa đọc. Core chỉ lưu `kind` và `params`; UI viết câu chữ theo ngôn ngữ đang dùng. Mỗi lần thêm, core đẩy `notification {item, unread}`; khi đánh dấu đã đọc hoặc xoá, core đẩy `notifications.changed {unread}` để cửa sổ khác tải lại. Các loại hiện có:
| `kind` | `level` | `params` | `link` | Nguồn |
|---|---|---|---|---|
| `update.available` | `info` | `version`, `current` | `settings/about` | Vỏ Tauri, một lần cho mỗi phiên bản (trừ bản đã bỏ qua) |
| `update.installed` | `ok` | `version`, `from` | `settings/about` | Vỏ Tauri, sau khi bản mới chạy và core trả lời `hello` |
| `update.failed` | `error` | `from`, `to`, `reason` | `settings/about` | Vỏ Tauri, kiểm tra sau cập nhật thất bại |
| `update.rolledBack` | `warn` | `version` (bản bị bỏ), `from` (bản quay về) | `settings/about` | Vỏ Tauri, sau khi quay lại bản cũ |
| `recording.paused` | `warn` | — | `settings/recording` | Core: đang bật ghi trên máy này và ổ đĩa dưới ngưỡng trống |
| `recording.offline` | `warn` | `folder`, `fallback` | `settings/recording` | Core: thư mục ghi hình (NAS) mất kết nối, đang ghi vào thư mục mặc định |
| `recording.online` | `info` | `folder` | `settings/recording` | Core: thư mục ghi hình đã nối lại |
| `ai.failed` | `error` | `error` | `ai` | Core: sidecar AI báo lỗi liên tục 1 phút |
| `relay.disconnected` | `warn` | `error` | `hub` | Core: máy là Hub, có relay, mất kết nối relay 2 phút |
| `hub.pairRequest` | `info` | `name`, `platform` | `hub` | Core: có thiết bị xin ghép đôi với Hub |
| `outage.lost` | `error` | `what`, `name`, `camera`, `count`, `all?` | `events/outages` | Core: mất thiết bị, camera hoặc bản ghi lâu hơn `waitSec` |
| `outage.back` | `ok` | như trên, `for` (giây) | `events/outages` | Core: đã có lại |
| `outage.unstable` / `outage.steady` | `warn` / `ok` | như trên | `events/outages` | Core: mất 3 lần trong 1 giờ / đã ổn định 30 phút |
Mỗi tình trạng của core chỉ báo một lần cho mỗi đợt (hết rồi lặp lại mới báo lại); kiểm tra mỗi 20 s. Sự kiện chuyển động từ NVR không đi vào đây (đã có trang Sự kiện và Telegram). Các phương thức `notifications.*` và `system.info` chỉ dùng trong máy: phiên từ xa qua Hub không gọi được và không nhận các notification này.

`password` chỉ đi một chiều vào core rồi vào vault; không phương thức nào trả lại mật khẩu hay URL nguồn có mật khẩu.

## Công trình của thợ: kiểm tra tại chỗ (`site.field.*`)

Chỉ dùng trong máy (không có trong ACL từ xa). `deviceId` là id thiết bị trong sổ công trình (`site.*`); core đọc mật khẩu từ sổ, không phương thức nào trả lại hay ghi log mật khẩu. Thiết bị không có mật khẩu đã lưu thì core không thử đăng nhập (đăng nhập sai có thể khoá tài khoản): `code: "no_password"` ở ba phương thức kiểm tra, lỗi `1200` ở các phương thức thay đổi. Logic kiểm tra dùng chung với mobile (`core/internal/field`). Các phương thức gọi tới thiết bị được shell chờ 120 giây.

| Phương thức | Params | Result |
|---|---|---|
| `site.field.check` | `{deviceId}` | `{reachable, code?, channels, online, offline[], footage, searched, clock?: {driftSeconds, zoneDiffers}, password: ""|"weak"|"default"}`. Kiểm tra trước khi về; UI lưu cả lượt bằng `site.doc.save` (`kind: "check"`) |
| `site.field.diagnose` | `{deviceId}` | `{vendor?, model?, firmware?, steps: [{id, status: "ok"|"warn"|"fail"|"skip", data?}]}` |
| `site.field.audit` | `{deviceId}` | `{code?, findings: SecurityFinding[], checked[]}`; không lưu, không sửa gì |
| `site.field.ping` | `{host}` | `{sent, received, ms?}`: mở kết nối TCP, không phải ICMP |
| `site.field.ports` | `{host, ports?}` (tối đa 32) | `{ports: [{port, open}]}` |
| `site.field.trace` | `{host}` | `{supported, reached, hops: [{ttl, ip?, ms?}]}`; chỉ macOS hỗ trợ (`supported: false` trên Windows, Linux) |
| `site.field.wan` | — | `{publicIp}`, hỏi `speed.cloudflare.com/cdn-cgi/trace` |
| `site.field.connect` | `{deviceId}` | `{vendor, info, caps: {password, network, viewer}, network?: NetConfig}`; đăng nhập, không sửa gì |
| `site.field.clockSync` | `{deviceId}` | `{}`: đặt đồng hồ thiết bị theo máy này |
| `site.field.password` | `{deviceId, newPassword}` | `{verified}`. Chỉ lưu mật khẩu mới vào sổ khi thiết bị đăng nhập được bằng nó |
| `site.field.network` | `{deviceId, network: NetConfig}` (IP tĩnh) | `{state: "applied"|"back"|"unchanged"|"lost", host}`. Từ chối khi `devices.config.check` có lỗi hoặc cảnh báo (`1200`, `message` là câu kiểm tra, `data` là tham số) và khi MAC không khớp sổ; sổ chỉ đổi địa chỉ khi `back` |
| `site.field.viewer` | `{deviceId, newUser, newPassword}` | `{}`; `1104` khi driver không tạo được tài khoản chỉ xem (hiện chỉ ONVIF) |

Đổi mật khẩu/IP chỉ cho thiết bị thêm bằng địa chỉ. Nếu máy này cũng đã thêm camera đó (cùng địa chỉ, cổng và tên đăng nhập), core cập nhật luôn vault và địa chỉ của nó. Mọi thay đổi ghi nhật ký kiểm tra (`device.credentials`, `device.edit`, `device.timeSync`).

## Kiểu dữ liệu

```ts
interface NotifyChat { id: string; name?: string }
interface NotifyIdentity {
  id: string; provider: 'telegram' | 'zalo' | 'zalochat'; name: string; enabled: boolean;
  chats: NotifyChat[]; quietStart?: string; quietEnd?: string;
  account?: string; tokenMasked?: string;  // tên bot hoặc tài khoản Zalo
  state: 'ok' | 'chats' | 'token' | 'lost'; usedBy: string[];  // tên kịch bản đang dùng
}
interface WebhookConfig {
  enabled: boolean; hasUrl: boolean; urlMasked?: string; hasSecret: boolean;
  quietStart?: string; quietEnd?: string;
}
interface ZonePoint { x: number; y: number }            // 0–1, gốc ở góc trên trái
interface Zone { id: string; name?: string; points: ZonePoint[] } // id [a-z0-9]{1,16}, 3–12 điểm
interface AIChannelConfig {
  kinds: string[];                                        // rỗng = mọi lớp
  sensitivity: 'low' | 'medium' | 'high'; zones: Zone[];  // tối đa 4 vùng
  cooldownSec: number;                                    // 0–3600, giữa hai sự kiện AI cùng loại
}
interface AlertPart {
  enabled: boolean; kinds: EventKind[];   // phần 'ai': chỉ person, vehicle, other
  zones?: string[];        // id vùng AI của kênh; chỉ ở phần 'ai' của quy tắc kênh
  schedule?: string;       // '' = luôn; hoặc 168 ký tự 'a'/'-', thứ Hai 00:00 trước, giờ máy
  cooldownSec: number;     // 0 → 60, tối đa 86400
}
interface AlertRule { camera?: AlertPart; ai?: AlertPart }
interface AlertCheck { eventId: number; at: string; deviceId: string; channel: number; kind: EventKind; source: 'ai' | 'device'; result: string }
type SecuritySeverity = 'info' | 'warn' | 'critical';
interface SecurityFinding {
  id: string; severity: SecuritySeverity; title: string; detail?: string; fix: string;
  params?: Record<string, string>; links?: { label: string; url: string }[];
  action?: 'upnp.off' | 'p2p.off'; uncertain?: boolean; acknowledged?: boolean;
}
interface DeviceSecurity { deviceId: string; checkedAt: string; findings: SecurityFinding[]; checked: string[]; error?: string }
type Vendor = 'hikvision' | 'dahua' | 'onvif' | 'rtsp';
interface StreamInfo { codec?: 'h264' | 'h265'; width?: number; height?: number }
interface Channel { index: number; name: string; online: boolean; main: StreamInfo; sub: StreamInfo; hasPtz: boolean; hasAudio: boolean }
interface Device {
  id: string; name: string; host: string; port: number;
  info: { vendor: Vendor; model?: string; serial?: string; firmware?: string; channelCount: number; noApi?: true };  // noApi: chỉ đọc được qua RTSP, cổng HTTP không trả lời
  channels: Channel[]; rtspUrl?: string;
}
type EventKind = 'motion' | 'line' | 'intrusion' | 'videoloss' | 'tamper' | 'person' | 'vehicle' | 'other';
// channel từ 1; 0 là sự kiện của cả thiết bị. raw là mã sự kiện gốc của hãng (VideoMotion, VMD…).
// source 'ai': do AI của VNVR phát hiện ; không có: do thiết bị báo.
// snapshot: đã lưu ảnh của sự kiện, lấy bằng events.snapshot.
interface Event { id: number; deviceId: string; channel: number; kind: EventKind; start: string; end?: string; raw?: string; source?: 'ai'; snapshot?: boolean }
interface Found { via: 'onvif' | 'sadp' | 'dhip' | 'port' | 'vnvr'; vendor?: Vendor; host: string; port?: number; mac?: string; model?: string; serial?: string; interface: string; activated?: boolean; hub?: FoundHub }
interface FoundHub { id: string; name: string; verified: boolean; pk?: string; hs?: boolean } // VNVR Hub trong LAN, hub-discovery.vi.md
```

## Phát video trong webview

- Giao diện dùng MSE cho H.264 và H.265: mở WebSocket tới `mseUrl` với `?token=…`, nhận fMP4 theo giao thức `/api/ws` của go2rtc.
- `webrtcUrl` vẫn được trả về (`POST` SDP offer, `Authorization: Bearer <token>`, `Content-Type: application/sdp`).
- Token dùng một lần, sống 60 s. Rớt kết nối thì gọi `live.open` mới.
- Gọi `live.close` khi ô video bị gỡ, đổi trang lưới hoặc đóng cửa sổ.

## Mã lỗi

`1001` sai token · `1002` không có quyền · `1003` không tìm thấy · `1101` sai mật khẩu thiết bị · `1102` thiết bị khóa tài khoản · `1103` không kết nối được thiết bị · `1104` thiết bị không hỗ trợ · `1105` video bị mã hóa, thiếu hoặc sai mật khẩu · `1200` tham số sai. `message` luôn là câu tiếng Anh dùng được làm key cho `t()`.

## Cài đặt (`settings.*`)

`ui.language` (`en`, `vi`, …), `ui.theme` (`system`, `dark`, `light`), `ui.wall.layout` (`1`, `4`, `9`, `16`), `ui.wall.tourSeconds` (`0` là tắt). Ngoài ra: `audit.retentionDays` (30–3650). Khóa `installer.*` và các khóa `audit.*` khác không ghi được bằng `settings.set`.


### Khả năng của thiết bị

Mỗi `Device` trong `devices.list`, `devices.add`, `devices.refresh` có `capabilities: string[]`, do core điền theo interface tùy chọn mà driver có: `"playback"` (`recordings.search`, `playback.open`), `"computer-recordings"` (chỉ thiết bị xem qua Hub: Hub cho xem cả bản ghi trên máy của nó, `source: "computer"`), `"ptz"` (`ptz.*`; từng kênh vẫn có `hasPtz`), `"speed"` (`playback.open` nhận `speed` 2, 4, 8; core cũ bỏ qua `speed` mà không báo lỗi, nên UI chỉ hiện nút tốc độ khi có mục này), `"events"` (thiết bị tự báo sự kiện: `devices.events.*`). UI bật/tắt chức năng theo danh sách này, không đoán theo hãng. Core cũ không gửi trường này: UI coi như có đủ.

**Truy cập từ xa:** phương thức `hub.*` và thiết bị `r-…` của Hub khác: xem [hub-protocol.vi.md](hub-protocol.vi.md).

### VNVR Cloud (`hub.cloud*`)

| Phương thức | Tham số | Kết quả |
|---|---|---|
| `hub.cloud` | `{refresh?: boolean}` | `HubCloud` (dưới). `refresh` nhờ core hỏi Relay số mới; số mới đến qua notification `hub.cloud.changed` |
| `hub.cloud.licence` | `{licence: string}` | `HubCloud`. Lưu licence vào vault (khóa `hub/licence`, không bao giờ trả lại nguyên văn) và nối lại Relay để gửi licence; `""` xóa. `1200` kèm câu báo: "This is not a VNVR Cloud licence key", "Make this computer a Hub first", "This licence key is for another Hub", "This licence key has expired". Chữ ký do Relay kiểm, không phải core |
| `hub.cloud.login` | `{}` | (mọi chế độ relay) `HubCloud` với `account.login {url, code, expires}`: Hub xin trang đăng nhập rồi tự hỏi licence cho tới khi người dùng đăng nhập xong hoặc hết hạn (`hub.cloud.changed`). `1200` nếu bản build không có VNVR Cloud, `1103` nếu không tới được `api.vnvr.app` |
| `hub.cloud.login.cancel` | `{}` | `HubCloud`. Thôi chờ đăng nhập |
| `hub.cloud.signout` | `{delete?: bool}` | `HubCloud`. Gỡ Hub khỏi tài khoản; `delete` xóa luôn tài khoản. `1103` nếu không tới được máy chủ (vẫn còn đăng nhập) |

```ts
HubCloud = {
  relayMode: "cloud" | "self" | "lan",
  relayState: "off" | "connecting" | "online" | "error",
  plan: "free" | "cloud" | "unlimited" | "",      // "" = chưa biết (Relay offline hoặc bản cũ)
  usage?: { metered, turnBytesUsed, turnBytesCap, turnSessions, turnSessionsCap, periodStart, resetAt },  // cap 0 = không giới hạn; thời gian RFC 3339 UTC
  licence?: { id, plan, turnBytes, turnSessions, expires, status: "pending" | "ok" | "invalid" | "expired" | "wrong_hub" | "revoked" | "unsupported" },
  lastLimit?: "turn_quota" | "turn_sessions", lastLimitAt?: string,  // lần gần nhất Relay báo Hub vượt hạn mức (video qua TURN thành chất lượng tiêu chuẩn), và hạn mức nào
  upgradeUrl: "https://vnvr.app/cloud"
}
```

Notification `hub.cloud.changed` (`HubCloud`): khi Relay báo gói/lưu lượng (lúc kết nối, mỗi 5 phút, sau khi Relay báo `limit` cho một phiên) hoặc licence thay đổi. Máy xem từ xa luôn kết nối được; khi Hub vượt hạn mức và video đi qua TURN, `live.open`/`playback.open` cho camera từ xa trả `quality: "standard"` (Hub đã gửi luồng phụ thay luồng chính).

## Cấu hình thiết bị (`devices.config.*`)

Chỉ máy đã thêm thiết bị.

| Phương thức | Việc |
|---|---|
| `devices.config.get {deviceId, channel?, sections?}` | Đọc cấu hình. Mục không đọc được nằm ở `errors[section]`, các mục khác vẫn trả về. |
| `devices.config.check {deviceId, channel?, section, values}` | Kiểm tra, không ghi. Trả `{ok, errors[], warnings[]}`. |
| `devices.config.set {..., force}` | Kiểm tra rồi ghi. Có cảnh báo mà không có `force` thì không ghi, trả lại kết quả kiểm tra. |
| `devices.password.change {deviceId, password}` | Đổi mật khẩu, thử đăng nhập bằng mật khẩu mới (tối đa 3 lần) rồi mới lưu vào kho bí mật. |
| `devices.reboot {deviceId}` | Khởi động lại và theo dõi tới khi thiết bị trả lời. |
| `discovery.network.set {host, vendor, mac, username, password, network}` | Gán mạng cho thiết bị quét được, chưa thêm. |
| thông báo `devices.follow` | Tiến trình theo dõi: `waiting` → `back` / `unchanged` / `lost`. |

Thông báo lỗi và cảnh báo là khóa tiếng Anh (dịch ở `ui/locales`), giao diện gọi `t(message, params)`.

Sau khi đổi IP, cổng HTTP hoặc khởi động lại, core thăm dò tới 3 phút và báo `devices.follow`.

## Sổ xe ra vào (`ai.gates.*`, `ai.visits.*`, `ai.vehicles.*`)

Chỉ trên máy có AI; core không có sổ xe trả `1104`. Webhook của cổng: [webhooks-and-files.vi.md](webhooks-and-files.vi.md).

| Phương thức | Tham số | Kết quả, ghi chú |
|---|---|---|
| `ai.gates.list` | `{utcOffsetMin}` | `{gates: [Gate + status + problems + webhookStatus], paused}`. Không bao giờ trả `webhook.secret`, chỉ `hasSecret`. `status`: `inside, inToday, outToday, unknownInside, unread, overstay, exitOnlyToday, lastPass`. `problems`: `ai_off`, `plates_off`, `no_line` (làn hai chiều chưa có đường đếm), kèm camera |
| `ai.gates.set` | `{gate, turnOnPlates?}` | Gate đã lưu kèm `problems`. Kiểm tra: id `[a-z0-9_-]{1,32}`, tên ≤ 60, 1–8 làn, camera tồn tại và chưa thuộc cổng khác, tối đa 32 cổng. `turnOnPlates` bật AI và đọc biển trên các làn (giao diện chỉ gửi sau khi người dùng xác nhận). Ghi kiểm toán `ai.gate` |
| `ai.gates.delete` | `{id}` | Xóa cổng và mọi lượt của cổng. Ghi kiểm toán `ai.gate` |
| `ai.gates.rollcall` | `{gateId, from, to}` (≤ 32 ngày) | `{vehicles: [{vehicle, inside, firstIn, lastOut, visits}]}` cho mọi xe trong danh sách |
| `ai.visits.list` | `{gateId, from, to, plate?, states?, unknown?, inside?, limit ≤ 500, pictures?}` | Mới nhất trước. `plate` tìm mờ (khoảng cách ≤ 1). `inside` bỏ qua thời gian. `pictures`: ảnh biển và ảnh xe lúc vào và lúc ra (base64) |
| `ai.visits.update` | `{id, plate}` hoặc `{id, close: true, note ≤ 200}` | Sửa biển (ghép lại danh sách xe) hoặc đóng lượt còn trong bãi (`closed`, ghi người đóng). Ghi kiểm toán `ai.visit` |
| `ai.visits.export` | bộ lọc như `list` (limit ≤ 50 000) + `utcOffsetMin`, `format` (`csv` mặc định, `xlsx`), `labels?`, `words?` | `{filename, csv?, xlsx?, rows}`. CSV UTF-8 có BOM để Excel đọc đúng tiếng Việt; ô bắt đầu bằng `= + - @` được thêm `'` để bảng tính không chạy như công thức. CSV giữ tiêu đề tiếng Anh cố định cho phần mềm khác đọc. `xlsx` là tệp Excel (base64): tiêu đề theo `labels` (13 cột, ngôn ngữ người dùng), mã loại xe và trạng thái theo `words`, số là số, hàng tiêu đề đậm và cố định, có bộ lọc. Chữ luôn ghi dạng chữ, không bao giờ thành công thức |
| `ai.vehicles.list` | `{query?}` | Tìm theo biển, tên, nhóm |
| `ai.vehicles.set` | `{vehicles: [{plate, name, group, note}]}` (≤ 5000 xe) | `{added, updated}`; cập nhật theo biển. Giao diện dán được từ bảng tính. Ghi kiểm toán `ai.vehicles` |
| `ai.vehicles.delete` | `{id}` | Ghi kiểm toán `ai.vehicles` |
| `ai.vehicles.export` | `{format, labels?, template?}` | Danh sách xe (biển, tên, nhóm, ghi chú) thành Excel hoặc CSV; `template` chỉ có tiêu đề và 2 dòng ví dụ để điền rồi nhập lại |
| `ai.vehicles.parse` | `{name, data}` (base64, ≤ 8 MB) | Chỉ đọc, không lưu: `{rows: [{line, plate, name, group, note}], bad?, header?}`. Đọc `.xlsx` (trang đầu, mọi phần mềm bảng tính), `.csv`/`.tsv`/`.txt` (tự nhận `,` `;` hay tab, bỏ BOM). Dòng đầu không phải biển số là tiêu đề, chữ trong tiêu đề chọn cột (tiếng Việt hoặc Anh, ví dụ "Biển kiểm soát", "Tên xe"), nên tệp có thứ tự cột riêng vẫn nhập được. Biển lặp giữ dòng sau cùng. `.xls` cũ bị từ chối kèm lời nhắn lưu lại thành `.xlsx` hoặc `.csv` |
| `ai.gates.webhook.test` | `{gateId?, webhook}` | Gửi ngay một tin `test` tới địa chỉ, chờ tối đa 10 s. Bỏ trống `secret` thì dùng khóa đã lưu của `gateId`. `{code, ms, error?}` (lỗi tiếng Anh, giao diện dịch) |
| `ai.pause` | `{paused}` | `ai.status` mới. Ghi kiểm toán `ai.pause` |

Thông báo `ai.gates.changed` (không tham số) mỗi khi có lượt mới hoặc sửa đổi; giao diện đọc lại sau 0,4 s.

Cảnh báo xe lạ: cổng bật `alertUnknown` và xe vào có biển đọc được nhưng không khớp danh sách (khoảng cách > 0,3) thì tạo sự kiện `violation`, `raw = "unknown_vehicle"`, kèm ảnh xe và một vi phạm `ruleId = "gate:<id>"`, `ruleName` = tên cổng, `detail = {plate, gate, visit}`. Quy tắc cảnh báo và thông báo xử lý như mọi vi phạm khác.

## Phân tích video (`ai.lab.*`)

| Phương thức | Tham số | Kết quả |
|---|---|---|
| `ai.lab.open` | `{path}` hoặc `{url}`, `startSec?`, `seconds?` | `AILabStatus` |
| `ai.lab.preview` | `{id}` | `{mime, data, videoUrl}`: khung đầu (JPEG base64) và địa chỉ phát video |
| `ai.lab.start` | `{id, kinds, sensitivity, zones, fps}` | `AILabStatus` |
| `ai.lab.stop` / `cancel` / `close` | `{id}` | `{}` |
| `ai.lab.status` | `{id}` | `AILabStatus` |
| `ai.lab.list` | `{}` | `{jobs: AILabStatus[]}` (để giao diện khôi phục phiên) |
| `ai.lab.result` | `{id}` | `AILabResult` (+ `videoUrl`) |
| `ai.lab.frames` | `{id, from?, to?}` | `{frames}`: `{t, k:[{i,c,s,b,l?}], m?}` |
| `ai.lab.picture` | `{id, object, n}` | `{mime, data}`: ảnh cắt thứ n (đầu, rõ nhất, cuối) |
| `ai.lab.save` | `{name, text?, data?, folder?}` | `{path}`: ghi tệp xuất `.csv`/`.json` (`text`) hoặc `.xlsx` (`data`, base64) vào `Movies/VNVR/AI lab/`, hay `Movies/VNVR/Vehicle log/` khi `folder` là `gates`, hay `Movies/VNVR/Scenarios/` khi là `scenarios`, hay `Movies/VNVR/Device lists/` khi là `devices` (nhận thêm tệp `.xml`) (webview không tải tệp xuống được) |
| thông báo `ai.lab.progress` | | `AILabStatus`, tối đa 4 lần/giây |

Lỗi: tham số sai → `Invalid`; không có phiên → `NotFound`; đang bận một phiên khác → `Invalid` ("Another video is being analysed"); dịch vụ cũ không có lab → `Unsupported`.

Kết quả (`AILabResult`): `totals` theo loại `{in, out, pass}` (mỗi đối tượng tính một lần theo hướng cuối của nó), `lines[]` theo từng vạch (từ các lượt qua), `objects[]` (`id, class, kind, start, end, score, dir, crossings[{line, dir, at}], pictures`), `timing` (số khung, ms nhận diện, ms mỗi khung, thời gian phân tích, thời gian khởi động bộ nhận diện, thời gian chuẩn bị, provider, model). Thời gian tính bằng giây từ đầu `video.mp4`.

**Nguồn được nhận:**

**Tệp:** đường dẫn tuyệt đối, không có NUL, giải symlink rồi mới kiểm tra; phải là tệp thường; đuôi (của đường dẫn đã giải) thuộc `mp4 m4v mov mkv ts mts m2ts 3gp h264 264 h265 265 hevc`; tối đa 64 GB. 

**URL:** chỉ `rtsp`, `rtsps`, `http`, `https`, có host, không khoảng trắng hay ký tự điều khiển, tối đa 2048 ký tự. Mọi thứ khác bị từ chối, kể cả nguồn kiểu go2rtc `exec:`, `echo:`, `ffmpeg:`, và `file:`. http(s) được tải bằng Go (ffmpeg đi kèm không có TLS và HLS); HLS: chọn biến thể tốt nhất ≤ 8 Mbps, playlist trực tiếp bắt đầu cách cuối 3 đoạn; **HLS mã hoá bị từ chối**. RTSP qua ffmpeg với `-protocol_whitelist tcp,udp,rtp,rtsp,rtsps,tls` và TCP.

**Mã hoá video:** H.264 và H.265 được sao chép, không mã hoá lại. AV1 (thường gặp ở video tải từ mạng) được chuyển sang H.264 lúc mở, bằng bộ mã hoá của hệ điều hành (VideoToolbox, Media Foundation) ở khoảng 12 Mbps với 1080p, vì webview chỉ phát AV1 trên máy có bộ giải mã phần cứng. Mã khác bị từ chối với lời giải thích.

**Giới hạn:** phân tích tối đa 600 s (10 phút) mỗi video; ghi luồng 5–600 s, mặc định 60 s; tệp tải về tối đa 4 GB; một phiên bận (ghi, chuẩn bị, phân tích) tại một thời điểm; giữ tối đa 4 phiên.

**Bảo mật thông tin:** tên hiển thị của URL bỏ user, mật khẩu, query và fragment; lỗi trả về không chứa URL hay đường dẫn tệp.


## Các phương thức khác

| Phương thức | Tham số | Kết quả |
|---|---|---|
| `devices.exportQr` | `{deviceId}` | `{qr, qrSize, serial, name}`: mã để app điện thoại quét thêm đầu ghi Dahua/KBVision |
| `stats.get` / `stats.set` | — / `{enabled}` | `{available, asked, enabled}`: thống kê cài đặt ẩn danh |
| `ai.stats` | `{channels, from, to, bucket?, utcOffsetMin?, classes?}` | Số đếm theo giờ hoặc ngày |
| `ai.counts.adjust` | `{deviceId, channel, from, vehicle?, person?, clear?}` | Sửa tay số vào/ra hôm nay |
| `ai.objects.list` | `{channels, from, to, kinds?, classes?, colors?, colors2?, exactColor?, dirs?, confidence?, cursor?, limit?}` | Người và xe đã đi qua |
| `ai.watch` | `{deviceId, channel, on}` | Gửi thông báo `ai.tracks` `{deviceId, channel, boxes}` để vẽ lên hình trực tiếp |
| `ai.background.set` | `{on}` | Tiếp tục giám sát khi đóng app |
| `ai.visits.alerts.get` / `set` | `{in, out, unknown, overstay, notice, message, picture, schedule?}` | Cảnh báo xe vào ra |
| `tools.speed.start` / `cancel` | — | Đo tốc độ internet qua `speed.cloudflare.com`; tiến độ qua thông báo `tools.speed` |

Bộ phát hiện AI: [ai-detectors.vi.md](ai-detectors.vi.md). Phương thức `hub.*`: [hub-protocol.vi.md](hub-protocol.vi.md). Sổ công trình `site.*`: [handover.vi.md](handover.vi.md).
