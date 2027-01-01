[English](hub-protocol.md) · **Tiếng Việt**

# Giao thức Hub v1

Giữa **Hub** (VNVR Desktop ở vai trò Hub), **Client** (VNVR Desktop "Kết nối Hub khác" hoặc app điện thoại) và **Relay**.
Mã nguồn: `core/internal/hub/proto` (test vector ở `testdata/vectors.json`), `core/internal/rpc/hub.go`, `ui/src/core/types.ts`. Đổi giao thức thì chạy `go test ./internal/hub/proto -update`.

## 1. Tổng quan

```
Client ──WSS──► Relay ◄──WSS── Hub ──LAN──► NVR/camera
   ╰──────── WebRTC (DTLS/SCTP, host → STUN → TURN) ────────╯
```

- Hub chỉ có **một kết nối đi ra** (WSS tới Relay) và các luồng ICE do chính nó khởi tạo. Hub không mở cổng nào ra WAN; cổng ghép HTTPS chỉ mở 5 phút trên địa chỉ private.
- Relay chỉ chuyển gói đã niêm phong và cấp thông tin TURN. Relay không đọc được nội dung, không sửa được gói (có chữ ký), và không có quyền cấp phép.
- Sau khi WebRTC kết nối, mọi thứ đi qua DataChannel: `rpc` (JSON-RPC) và `media:<trackId>` (fMP4).

## 2. Khóa và định danh

| Khóa | Loại | Nơi lưu |
|---|---|---|
| Khóa Hub | Ed25519 | vault, khóa `hub/key` (seed 32 byte) |
| Khóa Client | Ed25519 | vault của máy Client, khóa `hub/client-key` |

- `ID(pub) = lower(base32_nopad(sha256(pub)))[:16]`. `hub_id` và id của Client đều tính như vậy.
- Mọi trường nhị phân trong giao thức mã hóa **base64url không padding** (`B64`).
- Khóa X25519 để niêm phong gói **phái sinh từ khóa Ed25519** (RFC 8032 §5.1.5 cho khóa riêng, dạng Montgomery cho khóa công khai), nên mỗi bên chỉ cần một khóa.

## 3. Liên kết ghép

```
vnvr://pair?v=1&hub=<hub_id>&pk=<B64 hub_pub>&t=<B64 token 16 byte>&lan=<ip:port>[&lan=…]&n=<tên Hub>
```

- `t`: 128 bit ngẫu nhiên, **dùng một lần**, hết hạn sau **5 phút**.
- `lan`: địa chỉ cổng ghép HTTPS, chỉ IP private/link-local (tối đa 8). Client từ chối liên kết có `lan` công khai.
- Client kiểm tra `hub == ID(pk)`; sai thì liên kết không hợp lệ. `v` lớn hơn bản đang chạy: báo "cần cập nhật VNVR".
- Hub hiện liên kết (nút Sao chép), mã QR của liên kết và sau đó mã SAS.
- Liên kết **bàn giao** (mục 13) thêm `&ho=1`, `&md=<7|30|90>` khi thợ xin giữ quyền bảo trì, và `&in=<tên thợ>`. Bản VNVR cũ bỏ qua các tham số này và ghép như thường; Hub coi việc thiếu câu trả lời là **không cho** giữ quyền bảo trì.

**SAS:** `HKDF-SHA256(ikm = hub_pub ‖ client_pub ‖ token, info = "vnvr-sas-v1", 4 byte)` → số big-endian `mod 10^6`, hiện dạng `123 456`. Hai màn hình phải hiện cùng một mã.

## 4. API HTTPS ghép

Cổng ghép là HTTPS (TLS 1.3) trên mỗi địa chỉ private của Hub, cổng ngẫu nhiên, **chỉ mở khi người dùng bấm "Ghép thiết bị"** và tự đóng sau 5 phút hoặc khi ghép xong.

- Chứng chỉ tự ký, **khóa của chứng chỉ chính là khóa Hub** (Ed25519). Client không kiểm tra CA, chỉ chấp nhận khi khóa công khai trong chứng chỉ bằng đúng `pk` trong liên kết (pin).
- `POST /v1/pair`, thân JSON `PairRequest`:

```json
{ "token": "<B64>", "clientPub": "<B64>", "name": "MacBook của Lan", "platform": "desktop", "sig": "<B64>" }
```

`sig = Ed25519(client_key, "vnvr-pair-v1\n" ‖ token ‖ hub_id ‖ client_pub)`.

- Hub kiểm tra chữ ký và token (so sánh thời gian hằng). Token sai, đã dùng hay hết hạn đều trả **cùng một lỗi** `401 {code: "token"}`.
- Token đúng: Hub giữ yêu cầu, hiện tên thiết bị + mã SAS cho chủ Hub và **chờ chủ Hub bấm Chấp nhận** (tối đa 2 phút; request HTTP chờ trong lúc đó). Client hiện cùng mã SAS trong lúc chờ.
  - Chấp nhận → `200 PairResponse`. Từ chối → `403 {code: "rejected"}`. Hết giờ → `408 {code: "timeout"}`. Đang có yêu cầu khác chờ → `409 {code: "busy"}`.
  - Token bị tiêu ngay khi yêu cầu hợp lệ đến, dù kết quả là gì: muốn thử lại phải tạo liên kết mới.
- `PairResponse = {body, sig}`: `body` là JSON `PairGrant` dạng chuỗi, `sig = Ed25519(hub_key, "vnvr-grant-v1\n" ‖ body)`.

```json
{ "v": 1, "hubId": "…", "hubPub": "…", "hubName": "Nhà", "clientId": "…", "role": "viewer",
  "channels": [{"deviceId": "ab12cd", "channel": 1}], "relay": "wss://relay.vnvr.app", "direct": ["192.168.1.10:41234"], "ts": 1765900000 }
```

- Client kiểm tra chữ ký bằng `pk` đã pin rồi lưu `{hubId, hubPub, hubName, relay, direct, role}` (khóa cài đặt `hub.remote`, không bí mật).
- Giới hạn: thân ≤ 4 KB; tối đa 10 yêu cầu/phút mỗi IP.

## 5. Gói niêm phong

Mọi gói signaling giữa Client và Hub là một `Packet`:

```json
{ "v": 1, "to": "<ID người nhận>", "from": "<ID người gửi>", "pk": "<B64 Ed25519 người gửi>",
  "eph": "<B64 X25519 tạm>", "nonce": "<B64 24 byte>", "ct": "<B64>", "sig": "<B64>" }
```

- `shared = X25519(eph_priv, X25519(recipient_ed_pub))`; `key = HKDF-SHA256(shared, salt = eph_pub ‖ recipient_x_pub, info = "vnvr-seal-v1", 32)`.
- `ct = XChaCha20-Poly1305(key, nonce, payload, aad = H)`, với `H = "vnvr-seal-v1\n" ‖ to ‖ "\n" ‖ from ‖ "\n" ‖ eph ‖ nonce`.
- `sig = Ed25519(sender_key, H ‖ ct)`. Bên nhận kiểm `from == ID(pk)`, chữ ký, `to == ID(khóa mình)`, rồi giải mã.
- Hub chỉ nhận gói có `pk` là Client đã ghép. Client chỉ nhận gói có `pk` đúng bằng `hub_pub` đã pin.
- `payload` là JSON `Signal`: `{type, session, ts, sdp?, reason?, client?, ownTurn?, ice?}`. Bên nhận từ chối khi `|ts − giờ máy| > 60 s` hoặc `nonce` đã gặp trong 2 phút.

| `type` | Chiều | Nội dung |
|---|---|---|
| `connect` | Client → Hub | `session` (16 byte ngẫu nhiên, B64), `client` (phiên bản), `ownTurn: true` (nhận `ice` trong `accept`) |
| `accept` | Hub → Client | Hub nhận phiên; `ice?` ([TURN riêng của chủ Hub](#turn-riêng-của-chủ-hub)) |
| `reject` | Hub → Client | `reason`: `not_paired`, `clock`, `busy`, `disabled`, `bad_request` |
| `offer` | Client → Hub | `sdp` đã thu thập đủ ICE (không trickle) |
| `answer` | Hub → Client | `sdp` đã thu thập đủ ICE |

Hub trả `reject` (đã niêm phong, đã ký) cả cho Client chưa ghép, vì gói mang sẵn `pk` của người gửi. Client nhận `not_paired` thì coi như **đã bị thu hồi** và phải ghép lại trong LAN.

Lệch đồng hồ: Hub trả `reject {reason: "clock"}`, Client báo "Đồng hồ hai máy lệch quá 60 giây". Client thấy `ts` của Hub lệch thì báo cùng lỗi.

## 6. Relay (WSS)

Một WebSocket `wss://<relay>/v1/ws`, bản tin JSON dạng text, mỗi bản tin ≤ 64 KB (`RelayMsg`, trường `t` cho biết loại).

| Bản tin | Chiều | Trường |
|---|---|---|
| `challenge` | Relay → bất kỳ (ngay khi mở) | `nonce` (32 byte B64), `proto: 1`, `relay` (phiên bản) |
| `auth` | Hub → Relay | `pk`, `sig = Ed25519(hub_key, "vnvr-relay-auth-v1\n" ‖ nonce)`, `licence?` (xem [relay-licence.vi.md](relay-licence.vi.md)) |
| `client` | Client → Relay | (không có) |
| `ready` | Relay → | `hub` + `usage` (Hub) hoặc `conn` (id kết nối của Client) |
| `signal` | Client → Relay | `to: hub_id`, `session`, `packet` |
| `signal` | Relay → Hub | `from: conn`, `session`, `packet` |
| `signal` | Hub → Relay | `to: conn`, `session`, `accept?`, `packet` |
| `signal` | Relay → Client | `from: hub_id`, `session`, `packet`, `ice?`, `limit?` |
| `ice` | Relay → Hub | `session`, `ice` (sau `accept`), `limit?` |
| `usage` | Hub → Relay | (không có): hỏi gói và lưu lượng TURN |
| `usage` | Relay → Hub | `usage {plan, licence?, licenceId?, licenceExp?, metered, turnBytesUsed, turnBytesCap, turnSessions, turnSessionsCap, periodStart, resetAt}` |
| `error` | Relay → | `code`, `session?` |

- Mỗi kết nối phải gửi `auth` hoặc `client` trong 10 giây. Hub đăng nhập trùng `hub_id`: kết nối cũ nhận `error {code: "replaced"}` rồi bị đóng.
- `hub_id` không tồn tại hay đang offline đều trả **cùng** `error {code: "unavailable"}`.
- Relay chỉ đọc `to`, `session`, `accept` ở lớp ngoài; `packet` đi nguyên vẹn. Relay chuyển gói của Hub tới đúng `conn` đã gửi `session` đó trước (Hub không gửi được tới conn lạ).
- Hub ping mỗi 25 giây (WebSocket ping); rớt thì nối lại với backoff 1 s → 60 s, jitter ±30%.
- Mã lỗi: `unavailable`, `rate_limited`, `bad_request`, `auth`, `replaced`.
- Giới hạn mặc định: 30 gói/phút/IP, 120 gói/phút/hub_id. Người tự host có thể tắt.

**TURN**: khi chuyển một `signal` của Hub có `accept: true`, Relay gắn `ice` cho Client (trong `signal`) và gửi `ice` cho Hub, cùng `session`:

```
username   = "<unix hết hạn = now + 600>:<hub_id>.<session>"
credential = base64(HMAC-SHA1(static_auth_secret, username))
```

`ice` gồm STUN và TURN (`turn:…:3478?transport=udp`, `…?transport=tcp`, `turns:…:443?transport=tcp` nếu có). Relay không cấp TURN khi Hub chưa chấp nhận. `hub_id` trong username để đếm lưu lượng TURN theo Hub (coturn chỉ đọc phần trước dấu `:` đầu tiên).

`ice` kèm `limit: "turn_quota"` hoặc `"turn_sessions"` khi Hub vượt hạn mức; xem [relay-licence.vi.md](relay-licence.vi.md).

### TURN riêng của chủ Hub

Chủ Hub có thể lưu khóa Cloudflare Realtime TURN của riêng mình (`hub.turn.set`). Khi `connect` có `ownTurn: true`, Hub xin mã tạm từ Cloudflare (`POST https://rtc.live.cloudflare.com/v1/turn/keys/<key ID>/credentials/generate-ice-servers`, tối đa 3 s) rồi đặt danh sách ICE vào gói `accept` đã niêm phong, nên Relay không đọc và không sửa được. Cả hai bên dùng danh sách này, bỏ qua `ice` và `limit` của Relay: video không tốn gì của Relay nên giữ nguyên chất lượng.

- API token nằm trong vault của Hub và chỉ gửi tới Cloudflare. Client nhận mã tạm có hạn 24 giờ; thu hồi Client không làm mã hết hạn sớm hơn. Cloudflare ngắt phiên khi mã hết hạn và Client tự nối lại.
- Khi Cloudflare từ chối hoặc không trả lời, `accept` không có `ice`, hai bên dùng máy chủ của Relay, và Hub không hỏi lại trong 30 s.
- Client không gửi `ownTurn` vẫn nhận máy chủ của Relay như trước. Phiên qua cổng trực tiếp của Hub không cần TURN.

## 7. Mở phiên

1. Client mở WSS tới Relay của Hub (`relay` trong grant), nhận `challenge`, gửi `client`.
2. Client gửi `connect`. Hub kiểm tra: Client đã ghép, chưa thu hồi, đồng hồ, số phiên (tối đa 8 phiên mỗi Hub). **Mỗi thiết bị một phiên**, nhận diện theo khóa đã ghép chứ không theo mạng: phiên mới nối xong thì Hub đóng phiên cũ của thiết bị đó. Hub trả `accept` (lớp ngoài `accept: true`) hoặc `reject`.
3. Cả hai nhận `ice` và hỏi thử TURN qua UDP (tối đa 0,7 s): có máy trả lời thì chỉ dùng địa chỉ đó, không thì giữ nguyên danh sách. Client tạo PeerConnection với `ice`, mở DataChannel `rpc`, tạo offer, chờ có candidate relay (hoặc srflx nếu không có TURN) cộng 0,3 s, tối đa 5 s, gửi `offer`.
4. Hub tạo PeerConnection với `ice` của mình, đặt offer, tạo answer, chờ thu thập xong, gửi `answer`.
5. DTLS hoàn tất: hai bên đã xác minh fingerprint trong SDP có chữ ký, nên Relay/TURN không chen vào được.
6. Phiên chưa kết nối trong 20 giây thì Hub hủy.

Đường đi (`lan` / `p2p` / `relay`) lấy từ cặp candidate được chọn: có `relay` ở bất kỳ phía nào → `relay`; cả hai là `host` → `lan`; còn lại `p2p`.

Client đã ghép ở cùng LAN hoặc cùng mạng riêng mở phiên qua cổng signaling trực tiếp của Hub, không qua Relay, với cùng các gói ở trên: [hub-discovery.vi.md](hub-discovery.vi.md). Client thử đường này trước, rồi mới dùng Relay.

Client có thể buộc đi TURN (`iceTransportPolicy: relay`) để kiểm thử: biến môi trường `VNVR_HUB_FORCE_RELAY=1` khi chạy core.

## 8. DataChannel

### 8.1 `rpc`

- Tin cậy, có thứ tự. Nội dung là **dòng JSON-RPC 2.0** như RPC cục bộ, coi kênh như luồng byte: mỗi bản tin DataChannel ≤ 16 KiB, một dòng có thể nằm trên nhiều bản tin. Một dòng tối đa 16 MB.
- Lời gọi đầu tiên phải là `hello {proto: 1, client, caps}`. Hub trả `{proto, hubId, hubName, version, clientId, role, channels?, perms, caps, direct?}`. `direct`: địa chỉ cổng signaling trực tiếp trong LAN ([hub-discovery.vi.md](hub-discovery.vi.md)). `caps` có `media-fmp4`.
- Hub chuyển các notification cục bộ cho phiên nếu Client được xem: `devices.changed`, `stream.state` (chỉ track của phiên), `events.new` (chỉ sau `events.subscribe`, chỉ kênh trong ACL). `ai.result` và `ai.scan.progress` chỉ cho job do phiên tạo. Hub có tìm kiếm AI từ xa thì `caps` có `ai-search`; Client có quyền khi `perms` có `search`.
- Trước khi đóng phiên vì thu hồi hoặc chủ Hub ngắt, Hub gửi `session.closed {reason: "revoked" | "closed" | "disabled"}`.

### 8.2 `media:<trackId>`

`live.open`/`playback.open` từ xa trả `{trackId, codec}` (không có URL). Client mở DataChannel `media:<trackId>` cho track đó. Mỗi bản tin bắt đầu bằng một byte loại:

| Byte | Chiều | Nội dung |
|---|---|---|
| `o` | Client → Hub | JSON `{codecs}`: danh sách codec MSE trình phát hỗ trợ (bản tin duy nhất của Client) |
| `m` | Hub → Client | chuỗi mime MSE, trước mọi dữ liệu |
| `c` | Hub → Client | một phần của fragment, còn tiếp |
| `e` | Hub → Client | phần cuối của fragment (hoặc nguyên fragment) |
| `x` | Hub → Client | lý do lỗi (UTF-8); Hub đóng kênh |

- Hub lấy luồng từ go2rtc bằng **giao thức MSE của go2rtc** (`/api/ws?src=<stream>`, gửi `{type: "mse", value: codecs}`), chỉ chạy trên loopback. Fragment đầu là init segment (`ftyp`+`moov`), sau đó mỗi fragment là `moof`+`mdat`. Mỗi bản tin ≤ 16 KiB dữ liệu; fragment ghép lại tối đa 32 MB.
- **Nghẽn:** khi bộ đệm gửi của kênh vượt 2 MB, Hub bỏ nguyên các fragment tới keyframe kế tiếp và chỉ gửi lại khi bộ đệm dưới 512 KB. Client không bao giờ nhận nửa GOP.
- Đóng track: `live.close` hoặc đóng DataChannel. Phiên đóng thì mọi track đóng.

Phía Client, core phát lại kênh này cho webview qua **gateway MSE cục bộ** với đúng giao thức WebSocket của go2rtc, nên trình phát hiện có không cần đổi.

## 9. Phương thức từ xa và quyền

Chỉ các phương thức dưới đây đi được từ xa; mọi phương thức khác trả `1002 Forbidden` **trước khi tới handler**. Không có đường từ xa nào tới `settings.*`, `devices.add/remove/refresh`, `discovery.*`, vault, `recording.*`, `ai.*` (trừ các phương thức tìm kiếm AI trong bảng), `notify.*`, `clip.*`, `image.save` hay `hub.*`.

Khi chủ Hub đổi vai trò hoặc danh sách kênh của một client đang kết nối, Hub gửi `devices.changed {role, perms}` cho riêng client đó để nó gọi lại `devices.list` và ẩn/hiện chức năng. `devices.changed` thường không có tham số; Hub cũ không gửi hai trường này.

| Phương thức | Quyền | Ghi chú |
|---|---|---|
| `hello` | — | |
| `devices.list` | view | Chỉ thiết bị/kênh trong ACL; bỏ `host`, `port`, `rtspUrl`, `serial`. `groups?` và `order?` (như [local-rpc.vi.md](local-rpc.vi.md)) cũng lọc theo ACL: client chỉ thấy một phần camera thì chỉ nhận nhóm có camera nó thấy, `channels` của nhóm chỉ gồm kênh nó được xem, và thứ tự chỉ gồm camera đó. Hub cũ không gửi hai trường này |
| `live.open` / `live.close` | view | Kênh phải trong ACL. Kết quả `{trackId, codec}` |
| `snapshot.get` | view | |
| `events.list` / `events.snapshot` | view | Chỉ sự kiện của kênh trong ACL |
| `events.subscribe` / `events.unsubscribe` | view | Bật/tắt `events.new` cho phiên |
| `recordings.search` / `playback.open` | playback | Thêm `source: "computer"` thì lấy bản ghi trên chính máy tính của Hub (thư mục ghi hình, ổ đĩa hoặc NAS) thay cho đầu ghi. Hub có thì `caps` có `computer-recordings`; Hub cũ bỏ qua `source` và trả bản ghi của đầu ghi, nên chỉ gửi khi có mục này. Track kết thúc ở chỗ ngắt quãng đầu tiên của file (`x`); mở lại tại bản ghi kế tiếp |
| `ptz.move` / `ptz.stop` / `ptz.preset.goto` | ptz | |
| `talk.open` / `talk.data` / `talk.close` | talk | Nói qua loa camera, như RPC cục bộ: PCM 16 bit mono, mỗi lần một lời gọi `talk.data`. Mỗi thiết bị một phiên; chỉ phiên đã mở mới gửi và đóng được; tự đóng sau 5 giây không có tiếng, hoặc khi mất kết nối. Nghe camera chỉ cần `view`: tiếng nằm trong luồng trực tiếp. Hub cũ không có quyền `talk`: client không hiện nút |
| `phonecam.open` / `phonecam.data` / `phonecam.close` | devices | Điện thoại gọi trở thành một camera của Hub (hãng `phone`, mỗi client một camera; lần `open` đầu tiên thêm vào danh sách). `open {name}` → `{camId, deviceId, name}`; `data {camId, frames?: [{t, d}]}` → `{wanted, key}`: `t` là ms theo đồng hồ đều, `d` là một hình H.264 (Annex B, base64, tối đa 2 MiB; hình tự đứng được kèm SPS, PPS). Mỗi lần một lời gọi, ít nhất 5 giây một lần; chỉ gửi hình khi `wanted: true`; `key: true` là cần một hình tự đứng được. Tự đóng sau 12 giây không có lời gọi, khi mất phiên hoặc khi bị xoá khỏi Hub. Hub có thì `caps` có `phone-camera` |
| `access.list` | admin | `{clients: AccessEntry[]}`: mọi thiết bị đã ghép (`id, name, platform, role, access?, expiresAt?` (Unix giây), `pairedAt, lastSeen?, online, self?`) |
| `access.revoke` | admin | `{id}` → `{}`: gỡ một thiết bị đã ghép và đóng phiên của nó; không gỡ được chính mình (`1200`) |
| `ai.status` | search | Chỉ trả `{state}` (không lộ detector, plugin, cài đặt kênh) |
| `ai.live.start` / `ai.live.stop` / `ai.live.list` | search | Mọi kênh trong `channels` phải trong ACL. Việc theo dõi gắn với phiên: phiên đóng thì dừng. Kết quả là `events.new` (`source: "ai"`) |
| `ai.search` | search | Mọi kênh trong `channels` phải trong ACL. Ghi nhật ký kiểm toán như trên máy (người gọi là thiết bị đã ghép) |
| `ai.scan.status` / `ai.scan.cancel` / `ai.scan.notify` | search | Chỉ job do chính phiên này tạo; job khác trả `1003` |
| `ai.appearance.picture` | search | Chỉ kết quả đã gửi cho phiên này (từ `ai.search` hoặc `ai.result`) |
| `ai.stats` | view | Số đếm theo giờ/ngày cho màn Tổng quan, không có ảnh; mọi kênh trong `channels` phải nằm trong ACL. Hub có thì `caps` có `ai-stats` |
| `ai.rules.types` / `ai.violations.list` | search | Vi phạm của quy tắc AI. Kênh trong `channels` phải trong ACL; danh sách chỉ trả vi phạm của kênh trong ACL, `unreviewed` là `-1` khi đã lọc bớt. Hub có thì `caps` có `ai-violations` |
| `ai.violations.review` / `ai.violations.picture` | search | Chỉ vi phạm của kênh trong ACL (khác thì `1003`). Duyệt ghi nhật ký kiểm toán, người duyệt là tên thiết bị đã ghép |
| `ai.plates.classes.get` | search | Loại biển theo màu đang dùng. Chỉ đọc: `ai.plates.classes.set` không đi qua Hub |
| `ai.plates.search` | search | Ảnh biển và ảnh xe; mọi kênh phải trong ACL |
| `ai.objects.list` | search | Danh sách người và xe đã đi qua, kèm màu và ảnh nhỏ; tìm trắng ra cả bạc (`near`), trừ khi `exactColor`. Mọi kênh trong `channels` phải trong ACL. Ghi nhật ký kiểm toán như `ai.search`. Hub có thì `caps` có `ai-objects` |

| Vai trò | Quyền |
|---|---|
| `owner` | view, playback, ptz, talk, admin, search |
| `operator` | view, playback, ptz, talk |
| `viewer` | view |

ACL có thể giới hạn theo danh sách kênh `[{deviceId, channel}]` (rỗng: mọi kênh). Hub kiểm ACL ở mọi lời gọi và khi mở kênh `media:`. `owner` khác `operator` ở quyền `admin`: xem và gỡ thiết bị đã ghép từ xa (`access.*`), để chủ nhận bàn giao (mục 13) tự gỡ thợ lắp đặt. Các việc quản trị khác vẫn chỉ làm trên Hub. Client đã hết hạn (`expiresAt` đã qua) bị từ chối như chưa ghép.

## 10. RPC cục bộ `hub.*` (UI ⇄ core trên cùng máy)

| Phương thức | Tham số | Kết quả |
|---|---|---|
| `hub.status` | — | `HubStatus` |
| `hub.config.set` | `{role?, relayMode?, relayUrl?, name?, discoverable?}` | `HubStatus`. `discoverable`: cho VNVR khác trong LAN tìm thấy Hub ([hub-discovery.vi.md](hub-discovery.vi.md)). `role`: `standalone`/`hub`/`client`; `relayMode`: `cloud`/`self`/`lan`. URL tự host phải là `wss://`, hoặc `ws://` tới `localhost`/`127.0.0.1` (dev) |
| `hub.turn.set` | `{keyId, token}` | `HubStatus` có `ownTurn {keyId, state?}`. Thử khóa với Cloudflare rồi mới lưu; cả hai rỗng là gỡ. Không bao giờ trả lại token. `state`: `ok`, `refused`, `unreachable` (lần hỏi gần nhất) |
| `hub.pair.start` | `{role, channels?}` | `PairingState` (liên kết, QR, hạn). Chỉ ở vai trò Hub. Mở cổng ghép 5 phút |
| `hub.pair.confirm` | `{accept}` | `{}`: chấp nhận/từ chối thiết bị đang chờ (sau khi so SAS) |
| `hub.pair.cancel` | — | `{}`: đóng cổng ghép |
| `hub.clients.list` | — | `{clients: HubClient[]}` |
| `hub.clients.update` | `{id, role, channels}` | `{}` |
| `hub.clients.revoke` | `{id}` | `{}`: xóa khóa Client, đóng mọi phiên của nó trong ≤ 2 s |
| `hub.sessions.list` | — | `{sessions: HubSession[]}` |
| `hub.sessions.close` | `{id}` | `{}`: ngắt phiên (Client vẫn ghép, có thể mở lại) |
| `hub.connect.preview` | `{link}` | `{hubId, hubName, sas, handover?: {installer?, maintenanceDays}}`: kiểm liên kết, tính SAS để hiện trước khi gửi; `handover` khi là liên kết bàn giao |
| `hub.connect.pair` | `{link, allowMaintenance?}` | `HubStatus`: ghép (chờ chủ Hub chấp nhận, tối đa 2 phút), lưu Hub, chuyển vai trò `client`. `allowMaintenance` là câu trả lời của chủ cho liên kết bàn giao; vắng mặt là không cho. Sau bàn giao `remote.handover = {at, installer?, maintenanceUntil?}` |
| `hub.handover.start` | `{maintenanceDays: 0\|7\|30\|90, installer?}` | `PairingState` với `role: "owner"` và `handover: {maintenanceDays, installer?, maintenanceAllowed?, done?, removed?, maintenanceUntil?}`. Mở cổng ghép như `hub.pair.start`; chấp nhận bằng `hub.pair.confirm` |
| `hub.remote.access.list` | — | `{clients: AccessEntry[]}`: gọi `access.list` trên Hub đang xem (cần vai trò owner ở đó) |
| `hub.remote.access.revoke` | `{id}` | `{}`: gọi `access.revoke` trên Hub đang xem |
| `hub.remote.devices.scan` | như `discovery.scan` | Như `discovery.scan`, do Hub đang xem quét |
| `hub.remote.devices.add` | như `devices.add`, không có `groupId` (có thì `1200`) | `{device}` với id `r-…`. Luôn thêm vào Hub, không bao giờ thêm vào máy này |
| `hub.connect.forget` | — | `HubStatus`: bỏ Hub đã ghép, về `standalone` |
| `hub.cloud` | `{refresh?}` | `HubCloud`: gói của Relay, lưu lượng TURN tháng này, licence đã lưu. `refresh: true` hỏi Relay số mới, kết quả đến qua `hub.cloud.changed` |
| `hub.cloud.licence` | `{licence}` | `HubCloud`: lưu licence vào vault (`hub/licence`) rồi nối lại Relay; `""` xóa. `1200` nếu không phải licence, máy chưa là Hub, licence của Hub khác hoặc đã hết hạn |

Notification: `hub.changed` (`HubStatus`), `hub.clients.changed`, `hub.sessions.changed`, `hub.cloud.changed` (`HubCloud`).

Cài đặt: `hub.role`, `hub.relay` (`{mode, url}`), `hub.name`, `hub.remote` (Hub đã ghép, phía Client), `hub.discoverable` (`"false"` thì không trả lời tìm Hub trong LAN; mặc định bật). `settings.set` không ghi được khóa `hub.*`. Bảng `hub_clients` (SQLite) giữ Client đã ghép: `id, pub, name, platform, role, channels, paired_at, last_seen, access, expires_at`. `HubClient` có thêm `access` (`"installer"`: ghép khi đang bật chế độ thợ lắp đặt; `"maintenance"`: quyền bảo trì sau bàn giao) và `expiresAt`. Đổi vai trò Hub → Độc lập giữ nguyên danh sách nhưng không nhận phiên nào.

## 11. Thiết bị của Hub trên máy Client

- `devices.list` cục bộ trả thêm thiết bị của Hub đã ghép: `id = "r-" + <id trên Hub>`, `remote: {hubId, hubName}`, `host` rỗng. Không trùng id cục bộ vì id cục bộ không có `-`.
- `live.open`, `playback.open`, `snapshot.get`, `recordings.search`, `ptz.*`, `events.list`, `events.snapshot` với thiết bị `r-…` được chuyển tới Hub. `live.open`/`playback.open` trả ticket của **gateway cục bộ** (`mseUrl` có token, `webrtcUrl` rỗng): UI dùng trình phát MSE.
- `events.new` của Hub được đổi `deviceId` sang `r-…` và `id` sang số âm (riêng cho máy này) rồi phát lại cục bộ.
- `devices.update` và `devices.remove` với id `r-…` thay đổi thiết bị trên Hub.
- Khi Hub trực tuyến, `HubStatus.remote.manage` cho biết Client có quản lý được thiết bị của Hub không: `ok`, `role` (không phải owner), `cameras` (owner chỉ được xem một số camera) hoặc `version` (VNVR trên Hub quá cũ, chưa có quyền `devices`). Vắng mặt khi Hub ngoại tuyến. Khác `ok` thì Client tự từ chối bốn lệnh trên với `1002` hoặc `1104`; Hub vẫn kiểm tra lại.
- Các phương thức không hỗ trợ cho thiết bị từ xa (`devices.refresh`, `recording.*`, `ai.*`, `clip.start` với track từ xa) trả `1104`.
- Rớt mạng: core tự nối lại (1 s → 60 s, jitter); track đang phát nhận `stream.state {state: "reconnecting"}` rồi `closed`; UI mở lại như với camera mất kết nối.

## 12. Lỗi

| Mã | Khi |
|---|---|
| `1002` | Phương thức không được phép từ xa, hoặc vai trò/ACL không cho |
| `1003` | Thiết bị/kênh/track không có (hoặc ngoài ACL — trả như không có) |
| `1103` | Không tới được Hub hoặc Relay |
| `1200` | Liên kết sai, hết hạn hoặc đã dùng; URL Relay không hợp lệ |

## 13. Bàn giao của thợ lắp đặt

Thợ dựng Hub cho khách rồi giao quyền chủ cho máy của khách, trên nền ghép LAN ở mục 3–4.

1. Trên Hub (thường đang bật chế độ thợ lắp đặt, nhưng không bắt buộc), thợ gọi `hub.handover.start {maintenanceDays, installer}`. Liên kết có `ho=1`, `md`, `in`; vai trò cấp là `owner`, mọi kênh.
2. Máy khách đọc liên kết (`hub.connect.preview`), hiện tên thợ và câu hỏi "Cho thợ giữ quyền bảo trì N ngày?" (mặc định **không**). `PairRequest` mang thêm `maintenance: true|false`; ký như cũ.
3. Hub hiện tên máy khách, mã SAS và câu trả lời của khách; thợ (đang ở Hub) bấm chấp nhận sau khi so mã.
4. Trước khi ký `PairGrant`, Hub xử lý quyền cũ: mọi Client khác là `owner` hoặc có `access` khác rỗng (ghép trong chế độ thợ lắp đặt) thì
   - khách cho phép và `md > 0`: thành `operator`, `access = "maintenance"`, `expiresAt = bây giờ + md ngày`;
   - ngược lại: bị xóa và phiên của chúng đóng ngay.
   Client `viewer`/`operator` thường (người nhà, bảo vệ) giữ nguyên. Lỗi khi xử lý → `500`, không ký grant, khách thử lại.
5. `PairGrant` có thêm `handover: {maintenanceUntil?, removed}`. Client chỉ chấp nhận grant bàn giao khi `role = owner`; lưu vào `hub.remote.handover`.
6. Hub quét mỗi phút, xóa Client hết hạn (ghi nhật ký `hub.maintenanceEnd`). Khách gỡ thợ bất cứ lúc nào bằng `access.revoke` từ máy mình, hoặc trên Hub.

Mọi bước được ghi vào nhật ký kiểm tra của Hub (`hub.pair`, `hub.handover`, `hub.clientRevoke`, `hub.maintenanceEnd`, `session.start/end`), xem [local-rpc.vi.md](local-rpc.vi.md).

