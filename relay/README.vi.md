[English](README.md) · **Tiếng Việt**

# VNVR Relay

Máy chủ trung gian cho truy cập từ xa của VNVR (vai trò Hub). Giao thức: [docs/reference/hub-protocol.vi.md](../docs/reference/hub-protocol.vi.md).

Relay chỉ làm bốn việc:
- giữ kết nối WSS của các Hub (Hub chứng minh khóa bằng challenge–response);
- chuyển **gói đã niêm phong** giữa Client và Hub theo `hub_id` (Relay không đọc, không sửa được);
- cấp thông tin TURN ngắn hạn **sau khi Hub đã chấp nhận phiên** (coturn đi kèm, hoặc [TURN của Cloudflare](#turn-của-cloudflare));
- đếm lưu lượng TURN của từng Hub theo tháng và áp hạn mức gói Free / VNVR Cloud ([docs/reference/relay-licence.vi.md](../docs/reference/relay-licence.vi.md)). Tự host thì mặc định không giới hạn.

Relay không giữ danh sách thiết bị đã ghép và không có quyền cho ai xem camera. Relay bị chiếm thì kẻ tấn công cũng không xem được gì: Client chỉ tin gói có chữ ký của khóa Hub đã ghép trong LAN.

Module Go riêng (`github.com/vnvr-app/vnvr-desktop/relay`).

## Tự host bằng Docker Compose

Cần: một máy chủ Linux có IP công khai (VPS), Docker + Docker Compose, hai tên miền trỏ về IP đó (ví dụ `relay.example.com` cho signaling, `turn.example.com` cho TURN).

Máy chủ đã chạy web, Redis hay dịch vụ khác: xem [Cài trên máy chủ đang chạy dịch vụ khác](#cài-trên-máy-chủ-đang-chạy-dịch-vụ-khác).

1. Mở tường lửa: `80/tcp`, `443/tcp`, `3478/udp`, `3478/tcp`, `5349/tcp`, `49152-49999/udp`.
2. Lấy mã nguồn và cấu hình:

   ```bash
   cd relay
   cp .env.example .env
   openssl rand -hex 32        # dán vào TURN_SECRET trong .env
   ```

   Điền `RELAY_DOMAIN`, `TURN_DOMAIN`, `ACME_EMAIL`, `PUBLIC_IP`. Dùng cho riêng mình thì có thể đặt các `LIMIT_*` về `0`.
3. Chạy:

   ```bash
   docker compose up -d --build
   curl https://relay.example.com/healthz     # trả "ok"
   ```

   Caddy tự xin chứng chỉ Let's Encrypt cho cả hai tên miền; coturn dùng chứng chỉ của `TURN_DOMAIN` cho `turns:`.
4. Trên máy Hub: **Hub › Hub của máy này › Relay › Tự host**, nhập `wss://relay.example.com`. Thiết bị đã ghép tự nhận địa chỉ mới, không phải ghép lại.

Cập nhật: `git pull && docker compose up -d --build`. Relay chỉ lưu một file: lưu lượng TURN theo Hub trong tháng (`/data/usage.json`, volume `relay_data`); mất file chỉ là "xóa nợ" tháng đó. Khởi động lại thì các Hub tự nối lại sau vài giây.

### Đếm lưu lượng TURN và hạn mức (VNVR Cloud)

Thông tin TURN có username `<hết hạn>:<hub_id>.<phiên>`, nên mọi byte đi qua TURN của một phiên đều quy về Hub đó (cả hai đầu dùng chung thông tin).

coturn gửi báo cáo lưu lượng lên Redis (`redis-statsdb`, dịch vụ `stats` trong `docker-compose.yml`, chỉ mở trên `127.0.0.1`, mật khẩu = `TURN_SECRET`). Relay đăng ký kênh `turn/realm/*/user/*/allocation/*/traffic` (delta, khoảng mỗi 4096 gói và khi allocation đóng), cộng `rcvb + sentb` theo `hub_id`, lưu theo tháng UTC. Không dùng Prometheus exporter của coturn: nó chỉ cập nhật khi allocation kết thúc, và coturn ghi rõ nhãn username gây rò bộ nhớ với username tạm thời.

Mặc định Relay **luôn cấp TURN** cho phiên Hub đã chấp nhận (trừ khi bật `TURN_REQUIRE_LICENCE`, xem dưới): người xem luôn xem được. Khi một Hub đã dùng hết `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` (hoặc có đủ `LIMIT_TURN_SESSIONS_PER_GW` phiên TURN), phiên mới nhận TURN kèm `limit: "turn_quota"` (hoặc `"turn_sessions"`), và Hub gửi luồng phụ thay luồng chính cho phiên đi qua TURN. Hạn mức là "mềm": phiên đang chạy không đổi giữa chừng.

Licence VNVR Cloud: đặt `LICENCE_PUBLIC_KEY` (khóa công khai). Hub gửi licence khi kết nối; Relay kiểm chữ ký, hub id, hạn dùng **ngay trên máy** (không gọi đi đâu), rồi áp hạn mức trong licence. Tạo khóa và licence bằng công cụ phát triển:

```bash
go run ./cmd/vnvr-licence keygen -out ~/secure/licence.key     # in LICENCE_PUBLIC_KEY=...
go run ./cmd/vnvr-licence issue -key ~/secure/licence.key -hub <hub_id> -days 31 -turn-gb 100 -turn-sessions 8
go run ./cmd/vnvr-licence verify -pub <khóa công khai> -hub <hub_id> <licence>
```

**Không bao giờ** đặt khóa riêng lên máy chủ Relay hay vào kho mã.

### Lưu lượng của một tài khoản (trang tài khoản trên vnvr.app)

Đặt `USAGE_API_TOKEN` (từ 32 ký tự) thì Relay mở `GET /v1/usage?account=<acct>` với
`Authorization: Bearer <token>`, trả `{metered, bytes, cap, periodStart, resetAt}` của tháng này:
tổng mọi Hub có licence mang `acct` đó. `cap` là `LIMIT_TURN_BYTES_PER_GW_PER_MONTH`. Để trống thì
đường dẫn không tồn tại (404). Tự host không cần.

### Chỉ cấp TURN cho Hub có licence (Relay công khai)

Khi Relay mở cho người lạ, ai tự tạo một khóa Ed25519 cũng là "Hub". `TURN_REQUIRE_LICENCE=1` chặn việc đó ([relay-licence.vi.md](../docs/reference/relay-licence.vi.md)):
- Hub không có licence hợp lệ chỉ nhận **STUN** (vẫn nối trực tiếp được, không đi vòng qua máy chủ).
- `FREE_LICENCE_PUBLIC_KEY`: khóa của licence miễn phí (do dịch vụ tài khoản của người vận hành cấp). Licence ký bằng khóa này **luôn** là gói Free, dù trong licence ghi gì; hạn mức không vượt `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` và `LIMIT_TURN_SESSIONS_PER_GW` (khi khác 0). Licence có `acct` (tài khoản đã đăng nhập) thì mọi Hub của tài khoản đó dùng chung hạn mức byte trong tháng.
- Với gói Free, hạn mức thành **cứng**: hết byte tháng hoặc đủ số phiên TURN thì không cấp TURN, vẫn kèm `limit`. Gói trả phí (`LICENCE_PUBLIC_KEY`) vẫn mềm như trên.
- Cloudflare TURN cũng theo đúng quy tắc này.

Không bật (mặc định) thì Relay chạy như trước; tự host không cần đặt gì.

### Bảo mật của coturn

`turnserver.conf` (dùng chung cho cả hai bản cài):
- `use-auth-secret`: chỉ nhận thông tin do Relay cấp.
- Giới hạn phiên và thời gian: `user-quota`, `max-allocate-lifetime` 30 phút.
- **Chặn mọi dải IP nội bộ và 127.0.0.1** (`denied-peer-ip`) để TURN không thành cửa vào mạng của máy chủ.
- `no-tcp-relay`: chỉ relay UDP (WebRTC chỉ cần UDP); xin allocation TCP bị từ chối (lỗi 442).
- coturn 4.19 chỉ nhận TLS 1.2/1.3 và tắt CLI quản trị theo mặc định; không ghi log chi tiết.

### Chặn TURN gõ vào dịch vụ khác trên máy

coturn **tự miễn chặn IP của chính nó**, để hai phía cùng phải qua TURN vẫn nối được với nhau. Hệ quả (đã thử): client TURN gửi được gói UDP tới **dịch vụ khác đang nghe trên IP công khai của máy** (DNS, WireGuard, HTTP/3...), và gói hiện ra như đến từ chính máy chủ; `denied-peer-ip` không chặn được.

Cách chặn: coturn khởi động bằng root để đọc chứng chỉ, rồi chuyển sang user riêng `vnvr-turn` (uid 10666, `deploy/coturn/Dockerfile`, `--proc-user`). `scripts/turn-firewall.sh` thêm chuỗi iptables `VNVR-TURN`: gói UDP **của uid 10666** tới bất kỳ địa chỉ nào của máy bị bỏ, trừ dải cổng relay 49152–49999 (TURN–TURN trên cùng máy vẫn chạy). Chương trình khác không bị ảnh hưởng.

```bash
sudo sh scripts/turn-firewall.sh add       # chạy lại nhiều lần không sao; status / remove
# tự bật lại sau khi khởi động máy:
sudo install -m 755 scripts/turn-firewall.sh /usr/local/sbin/vnvr-turn-firewall
sudo cp deploy/vnvr-turn-firewall.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now vnvr-turn-firewall
```

Dùng cho cả hai bản cài. Máy chủ dành riêng không chạy dịch vụ UDP nào khác thì có thể bỏ qua, nhưng nên bật.

Trần băng thông đặt trong file compose: tối đa `TURN_TOTAL_QUOTA` × `TURN_MAX_BPS` byte/giây cho mọi allocation cộng lại, nhưng mỗi người xem chỉ có một allocation chở video. Cách tính và cách đổi: [Chỉnh tham số](#chỉnh-tham-số-trên-máy-đang-chạy).

## Relay qua Cloudflare Tunnel (không cần IP công khai)

Cho người tự chạy hoặc fork: Relay chạy trên máy ở nhà hay văn phòng, ra internet qua Cloudflare Tunnel, không mở cổng nào. Cần một tên miền đã đưa vào Cloudflare (tài khoản miễn phí là đủ).

1. Cloudflare Zero Trust → Networks → Tunnels → tạo tunnel kiểu Cloudflared, chép token.
2. Trong tunnel, thêm public hostname (ví dụ `relay.example.com`) trỏ tới `http://relay:8080`.
3. `cp .env.tunnel.example .env.tunnel`, điền `TUNNEL_TOKEN`.
4. `docker compose -f docker-compose.tunnel.yml --env-file .env.tunnel up -d --build`
5. Kiểm tra `https://relay.example.com/healthz` trả `ok`, rồi trong app chọn Hub → Relay → Tự host, nhập `wss://relay.example.com`.

Tunnel chỉ chuyển signaling (WebSocket), không chuyển UDP của TURN. Thiết bị nối thẳng nhờ STUN; nơi nào không nối thẳng được thì cần thêm TURN key Cloudflare của bạn (`CF_TURN_KEY_ID`, `CF_TURN_KEY_SECRET`), Cloudflare tính tiền cho tài khoản của bạn. Relay này mở cho ai biết địa chỉ; dùng riêng thì đừng công bố tên miền.

`relay.vnvr.app` chỉ dành cho người dùng VNVR Cloud, không nhập làm relay tự host được.

## Cài trên máy chủ đang chạy dịch vụ khác

Dùng khi VPS đã có web (nginx), Redis, cơ sở dữ liệu... và **không được đụng** tới chúng. File: `docker-compose.shared.yml`, `.env.shared.example`, `deploy/nginx-relay.conf`, `scripts/check-host.sh`.

Bản này khác bản máy chủ riêng ở chỗ:

| | Máy chủ riêng (`docker-compose.yml`) | Dùng chung (`docker-compose.shared.yml`) |
|---|---|---|
| Cổng 80/443 | Caddy chiếm | **Không đụng**; nginx sẵn có chuyển `RELAY_DOMAIN` về `127.0.0.1:8090` |
| Chứng chỉ | Caddy tự xin | certbot sẵn có; coturn chỉ thấy thư mục của `TURN_DOMAIN`, chỉ đọc |
| Redis thống kê | `127.0.0.1:6379` | `127.0.0.1:6390` (`STATS_PORT`), không đụng Redis đang chạy; tắt lệnh quản trị |
| coturn nghe trên | Mọi IP | Chỉ `TURN_LISTEN_IP` (không 127.0.0.1, không mạng Docker) |
| coturn chạy bằng | uid 10666, không capability nào | uid 10666, không capability nào |
| Trần băng thông TURN | ~không trần | ~100 Mbps (chỉnh trong `.env.shared`) |
| Trần CPU/RAM | Không | coturn 1 nhân/512 MB, Relay 0,5/256 MB, Redis 0,25/128 MB |
| Khi máy quá tải | | Nhường CPU (`cpu_shares`), và bị hệ điều hành bỏ trước khi hết RAM (`oom_score_adj`) |
| Container | | Tên dự án riêng `vnvr-relay`, bỏ mọi capability, `no-new-privileges`, file hệ thống chỉ đọc (Relay, Redis), log tối đa 30 MB mỗi container |

Trước khi cài: sao lưu cấu hình và chứng chỉ của máy chủ.

**Cài Docker mà không khởi động lại dịch vụ đang chạy.** Ubuntu 24.04 tự khởi động lại các dịch vụ dùng thư viện cũ mỗi khi chạy `apt` (needrestart). Xem trước danh sách gói rồi tắt việc đó cho lần cài này:

```bash
apt-get install -s docker.io docker-compose-v2 docker-buildx | grep -E '^(Inst|Remv)|upgraded'
# chỉ cài tiếp khi "0 upgraded", không có dòng Remv
sudo NEEDRESTART_SUSPEND=1 apt-get install -y docker.io docker-compose-v2 docker-buildx
systemctl is-active nginx                    # và các dịch vụ khác: phải vẫn active
```

**Chép bộ cài từ máy phát triển.** Máy chủ thường không có sẵn `rsync`; `tar` qua SSH thì luôn chạy được (`--no-xattrs` chỉ dành cho macOS). Không chép `.env*` thật:

```bash
COPYFILE_DISABLE=1 tar --no-xattrs --exclude .env --exclude .env.shared -C relay -czf - . \
  | ssh USER@MAY_CHU 'mkdir -p ~/vnvr-relay && tar -xzf - -C ~/vnvr-relay && ls -A ~/vnvr-relay'
```

Các bước:

1. **Tên miền:** trỏ `relay.example.com` và `turn.example.com` (bản ghi A) về IP máy chủ. Trên Cloudflare chọn **DNS only**: proxy không chuyển được TURN và che mất IP người dùng. Không tạo AAAA.

   Nếu `check-host.sh` báo "chưa trỏ về" dù bản ghi đã đúng: máy chủ còn nhớ kết quả "không có" từ lúc chưa tạo bản ghi. Chạy `sudo resolvectl flush-caches` rồi thử lại; vẫn sai thì đợi hết 30 phút (thời gian nhớ của vùng DNS).
2. **Chứng chỉ và nginx:** xin **hai chứng chỉ riêng** (coturn tìm `live/<TURN_DOMAIN>/`), rồi thêm file nginx mẫu. File chỉ thêm server block mới, không sửa trang đang chạy; giữ đúng tên `vnvr-relay.conf` (script gỡ tìm theo tên này).

   ```bash
   sudo certbot certonly --nginx -d relay.example.com
   sudo certbot certonly --nginx -d turn.example.com
   # đổi tên miền trong deploy/nginx-relay.conf, rồi (Debian/Ubuntu):
   sudo cp deploy/nginx-relay.conf /etc/nginx/sites-available/vnvr-relay.conf
   sudo ln -s ../sites-available/vnvr-relay.conf /etc/nginx/sites-enabled/
   # bản khác: sudo cp deploy/nginx-relay.conf /etc/nginx/conf.d/vnvr-relay.conf
   sudo nginx -t && sudo systemctl reload nginx
   ```

3. **Cấu hình và kiểm tra trước khi cài** (script chỉ đọc, không sửa gì):

   ```bash
   cd relay
   cp .env.shared.example .env.shared        # .env.shared nằm trong .gitignore
   openssl rand -hex 32                      # dán vào TURN_SECRET
   sudo sh scripts/check-host.sh .env.shared
   ```

   Script báo cổng đang bị dịch vụ khác dùng, IP, tên miền, chứng chỉ, uid 10666 và trần băng thông. Sửa hết **LỖI** rồi mới cài.
4. **Tường lửa:** chỉ mở thêm `3478/udp`, `3478/tcp`, `5349/tcp`, `49152-49999/udp`. **Không** mở `8090` hay `6390`. Bật quy tắc chặn TURN gõ vào dịch vụ khác trên máy (mục [Chặn TURN gõ vào dịch vụ khác trên máy](#chặn-turn-gõ-vào-dịch-vụ-khác-trên-máy)):

   ```bash
   sudo install -m 755 scripts/turn-firewall.sh /usr/local/sbin/vnvr-turn-firewall
   sudo cp deploy/vnvr-turn-firewall.service /etc/systemd/system/
   sudo systemctl daemon-reload && sudo systemctl enable --now vnvr-turn-firewall
   ```

5. **Chạy:**

   ```bash
   docker compose -f docker-compose.shared.yml --env-file .env.shared up -d --build
   ```

6. **Gia hạn chứng chỉ:** coturn đọc chứng chỉ lúc khởi động, nên khởi động lại coturn khi chứng chỉ của `TURN_DOMAIN` được gia hạn (phiên TURN đang chạy bị ngắt, ứng dụng tự nối lại). certbot chạy hook này cho **mọi** chứng chỉ trên máy, nên phải lọc theo tên, nếu không trang khác gia hạn cũng làm ngắt người đang xem:

   ```bash
   sudo mkdir -p /etc/letsencrypt/renewal-hooks/deploy
   sudo tee /etc/letsencrypt/renewal-hooks/deploy/vnvr-coturn.sh >/dev/null <<'EOF'
   #!/bin/sh
   case "$RENEWED_LINEAGE" in
   */turn.example.com) docker restart vnvr-relay-coturn-1 ;;
   esac
   EOF
   sudo chmod +x /etc/letsencrypt/renewal-hooks/deploy/vnvr-coturn.sh
   ```

7. **Kiểm tra sau khi cài, trên máy chủ** (chỉ đọc):

   ```bash
   sudo sh scripts/verify-install.sh .env.shared
   ```

   Kiểm tra container chạy, coturn chạy bằng uid 10666 không capability, cổng nghe đúng chỗ (Relay và Redis chỉ trên 127.0.0.1, CLI coturn đóng), `/healthz` trả lời trực tiếp và qua nginx, Relay nhận thống kê của coturn, tường lửa `VNVR-TURN` đã bật và tự bật lại sau khởi động.
8. **Kiểm tra cổng từ bên ngoài**, chạy trên **máy khác, mạng khác** (laptop, 4G), cần Go hoặc file đã build:

   ```bash
   cd relay
   go run ./cmd/vnvr-turncheck -turn turn.example.com -relay relay.example.com -secret <TURN_SECRET>
   # hoặc: go build -o vnvr-turncheck ./cmd/vnvr-turncheck  rồi chép đi
   ```

   Dùng client TURN thật để kiểm tra:
   - STUN/TURN trên `3478/udp`, TURN trên `3478/tcp` và `5349/tcp` (TLS, chứng chỉ hợp lệ, in số ngày còn hạn).
   - **Dải `49152-49999/udp` mở thật từ internet**: gửi gói từ ngoài vào địa chỉ relay và chờ coturn chuyển về.
   - Từ chối relay tới IP nội bộ (403) và allocation TCP (442).
   - `https://RELAY_DOMAIN/healthz`.
   - **`8090`, `6390`, `5766` đóng từ bên ngoài.**

   Thoát mã 1 nếu có mục không đạt. Username TURN dùng hub id `turncheckzzzzzz2`, nên vài KB lưu lượng của lần kiểm tra hiện dưới id đó.

Cập nhật: `git pull && docker compose -f docker-compose.shared.yml --env-file .env.shared up -d --build`.

### Gỡ sạch

```bash
sudo sh scripts/uninstall.sh --dry-run     # xem sẽ xóa gì, chưa xóa
sudo sh scripts/uninstall.sh               # hỏi lại rồi gỡ (bản máy chủ riêng: thêm --dedicated)
```

Chỉ xóa những gì bản cài VNVR tạo ra:
- Container, mạng, volume (gồm thống kê lưu lượng TURN) và image tự build của dự án.
- Unit `vnvr-turn-firewall`, chuỗi iptables `VNVR-TURN`, `/usr/local/sbin/vnvr-turn-firewall`.
- Hook gia hạn `vnvr-coturn.sh`.
- File nginx `vnvr-relay.conf`: xóa rồi `nginx -t`; nếu nginx báo lỗi (ví dụ file khác include file này) thì **trả file lại**, nginx không đổi.
- Luật ufw đã mở cho TURN (nếu dùng ufw).

Tùy chọn: `--delete-certs` (xóa chứng chỉ của hai tên miền, mặc định giữ), `--purge-images` (xóa image coturn/redis/caddy tải về, **bỏ qua image còn container khác dùng**), `--yes` (không hỏi). Chạy lại nhiều lần không sao. Mã nguồn và `.env.shared` giữ lại.

### Chỉnh tham số trên máy đang chạy

Sửa `.env.shared`, rồi chạy trong thư mục bộ cài:

```bash
sudo sh scripts/check-host.sh .env.shared        # Relay đang chạy thì các dòng "cổng đang dùng" là bình thường
sudo docker compose -f docker-compose.shared.yml --env-file .env.shared up -d
sudo sh scripts/verify-install.sh .env.shared
```

Chỉ container có tham số đổi được tạo lại. Đổi tham số TURN thì người đang xem qua TURN bị ngắt và tự nối lại. Sửa `turnserver.conf` thì phải thêm `--force-recreate coturn`, vì compose không thấy nội dung file thay đổi.

**Số người xem và băng thông.** Một người xem có thể giữ tới khoảng 6 allocation (một ở mỗi đầu khi UDP chạy được). Sáu chỗ đó là UDP, TCP, TLS ở cả hai đầu (điện thoại có cả Wi-Fi và 4G thì nhiều hơn, tối đa `user-quota` = 12), nhưng chỉ một chở video. coturn giữ chỗ `TURN_MAX_BPS` cho **mọi** allocation, nên `TURN_BPS_CAPACITY` phải bằng `TURN_TOTAL_QUOTA` × `TURN_MAX_BPS`.

| Đường truyền dành cho TURN | `TURN_TOTAL_QUOTA` | `TURN_MAX_BPS` | `TURN_BPS_CAPACITY` | Người xem qua TURN cùng lúc |
|---|---|---|---|---|
| ~50 Mbps | `60` | `625000` | `37500000` | ~10 |
| ~100 Mbps (mặc định) | `120` | `625000` | `75000000` | ~20 |
| ~200 Mbps | `240` | `625000` | `150000000` | ~40 |
| ~300 Mbps | `360` | `625000` | `225000000` | ~60 |

Trần của một máy là 848 allocation (dải cổng 49152–49999), khoảng 140 người xem. Từ ~200 Mbps trở lên đặt `TURN_CPUS=2.0`.

Con số "đường truyền" là ước tính cho lúc mọi người cùng xem luồng chính, không phải trần cứng. **Không đặt `TURN_TOTAL_QUOTA` dưới 60**: máy đổi từ Wi-Fi sang 4G không trả lại được allocation cũ, chúng nằm lại tới 10 phút. Với mức 20, khoảng năm lần kết nối là hết chỗ. Hết chỗ thì người ở 4G không kết nối được, còn web và dịch vụ khác không bị ảnh hưởng.

**Tham số khác hay đổi:** `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` (ví dụ `5GB`) trước khi cho người ngoài dùng; `TURN_CPUS`, `TURN_MEM` khi coturn chạm trần (`docker stats`). Đổi `TURN_SECRET`: mọi phiên TURN đang mở phải nối lại, Hub không cần ghép lại.

### Khi người dùng 4G không xem được

1. Từ một mạng khác: `vnvr-turncheck` (bước 8). Đạt hết thì cổng và chứng chỉ không phải nguyên nhân.
2. Trên máy chủ, tìm lỗi hết chỗ (486) và xem số allocation:

   ```bash
   sudo docker logs --since 1h vnvr-relay-coturn-1 2>&1 | grep -c 'error 486'
   sudo docker stats --no-stream
   ```

   Khác 0 thì nâng `TURN_TOTAL_QUOTA` và `TURN_BPS_CAPACITY`.
3. Trên máy Hub, đọc `logs/core.log`, các dòng `component=hub-peer`:
   - `remote session connected ... path=relay`: kết nối được, đi qua TURN.
   - `did not connect in time`: hai bên gặp nhau qua Relay nhưng không có đường cho video.
   - `replaced by a newer one of the same device`: điện thoại đổi mạng, bình thường.
   - Không có dòng nào: Hub không nối tới Relay, xem `relay connection ended`.

## TURN của Cloudflare

Không bắt buộc. Khi bật, video của phiên không nối thẳng được sẽ đi vòng qua Cloudflare thay vì qua máy chủ này; máy chủ chỉ còn làm signaling. coturn vẫn chạy để dự phòng.

- Cloudflare tính phí: xem [TURN FAQ](https://developers.cloudflare.com/realtime/turn/faq/) của họ.
- **Riêng tư:** video vẫn mã hóa đầu cuối (DTLS). Cloudflare thấy IP hai đầu, thời gian, dung lượng và `hub_id` (nhãn để đếm).
- **Tự quay về coturn** khi Cloudflare lỗi hoặc không trả lời trong 3 giây (thử lại sau 30 giây), và khi chạm `CF_TURN_BYTES_PER_MONTH`. Chỉ phiên mới đổi đường; phiên đang xem không bị ngắt.
- **Trần tháng là trần mềm:** số liệu đọc 5 phút một lần, và phiên đã mở vẫn chạy tiếp qua Cloudflare. Vì vậy đặt thấp hơn 1.000 GB. Trần tính theo tháng UTC, kỳ hóa đơn của Cloudflare có thể khác; nên đặt thêm cảnh báo chi phí trong trang Cloudflare.
- **Hạn thông tin TURN là 48 giờ** (mức cao nhất). Cloudflare ngắt phiên khi hết hạn, nên một màn hình mở liên tục sẽ nối lại mỗi hai ngày.

**Bật:**

1. Trong [Cloudflare › Realtime › TURN Server](https://dash.cloudflare.com/?to=/:account/realtime/turn), tạo một TURN key. Secret chỉ hiện một lần.
2. Tạo API token chỉ có quyền **Account › Account Analytics › Read**, giới hạn đúng tài khoản này.
3. Điền `CF_TURN_KEY_ID`, `CF_TURN_KEY_SECRET`, `CF_ACCOUNT_ID`, `CF_ANALYTICS_TOKEN` vào `.env.shared` (hoặc `.env`) trên máy chủ. Không gửi hai secret này qua chat hay đưa vào kho mã.
4. Thử trước khi bật. Lệnh này không đụng tới Relay đang chạy và không in secret:

   ```bash
   sudo docker compose -f docker-compose.shared.yml --env-file .env.shared build relay
   sudo docker compose -f docker-compose.shared.yml --env-file .env.shared run --rm --no-deps relay check-cloudflare
   ```
5. Đạt hết thì bật (chỉ Relay khởi động lại, Hub tự nối lại sau vài giây):

   ```bash
   sudo docker compose -f docker-compose.shared.yml --env-file .env.shared up -d relay
   sudo docker logs vnvr-relay-relay-1 2>&1 | grep -i cloudflare
   ```

**Tắt:** xóa giá trị `CF_TURN_KEY_ID` và `CF_TURN_KEY_SECRET`, chạy lại lệnh `up -d relay`. Lộ secret: tạo key mới, thay cả ID lẫn secret, rồi xóa key cũ trong trang Cloudflare.

`vnvr-turncheck` chỉ kiểm tra coturn; phần Cloudflare dùng `check-cloudflare`.

## Cấu hình (biến môi trường)

| Biến | Mặc định | |
|---|---|---|
| `LISTEN_ADDR` | `127.0.0.1:8090` | Địa chỉ HTTP (WSS do Caddy lo TLS) |
| `TURN_SECRET` | — | Secret chung với coturn (`static-auth-secret`) |
| `TURN_URLS` | — | Danh sách `stun:`/`turn:`/`turns:`, cách nhau bằng dấu phẩy |
| `TURN_TTL_SECONDS` | `600` | Hạn của thông tin TURN |
| `LIMIT_SIGNAL_PER_IP_PER_MIN` | `30` | Gói signaling mỗi IP mỗi phút (0 = không giới hạn). IPv6 tính theo dải /64 |
| `LIMIT_SIGNAL_PER_GW_PER_MIN` | `120` | Gói signaling **Client gửi tới** mỗi Hub mỗi phút. Địa chỉ Hub từng chấp nhận có ngân sách riêng cùng cỡ, người lạ không làm cạn được; một IP chỉ được 1/8 (ít nhất 5) của một Hub. Hub tự gửi: tối đa 4 lần số này |
| `LIMIT_TURN_SESSIONS_PER_GW` | `4` | Số phiên TURN chất lượng gốc cùng lúc mỗi Hub; phiên thêm vẫn có TURN, ở chất lượng tiêu chuẩn (gói Free khi bật `TURN_REQUIRE_LICENCE`: phiên thêm không có TURN). Relay chỉ đếm phiên mà Client còn giữ kết nối signaling |
| `LIMIT_CONN_PER_IP_PER_MIN` | `60` | Kết nối WebSocket mới mỗi IP mỗi phút |
| `LIMIT_TURN_BYTES_PER_GW_PER_MONTH` | `0` | Byte TURN mỗi Hub mỗi tháng UTC (`5GB`, `500MB` cũng được); vượt thì vẫn cấp TURN, Hub gửi chất lượng tiêu chuẩn. 0 = không giới hạn. Cần nguồn đếm (`TURN_STATS_REDIS` hoặc `DEV_TURN`) |
| `CF_TURN_KEY_ID`, `CF_TURN_KEY_SECRET` | — | TURN key của Cloudflare. Có thì phiên dùng TURN của Cloudflare, `TURN_URLS` là dự phòng |
| `CF_ACCOUNT_ID`, `CF_ANALYTICS_TOKEN` | — | Đọc lưu lượng theo Hub. Thiếu thì hạn mức theo Hub không có tác dụng khi dùng Cloudflare |
| `CF_TURN_BYTES_PER_MONTH` | `0` | Tổng byte Cloudflare mỗi tháng, tới mức thì phiên mới dùng `TURN_URLS`. 0 = không trần (`.env` mẫu: `950GB`) |
| `CF_TURN_TTL_SECONDS` | `172800` | Hạn của thông tin TURN Cloudflare (tối đa 48 giờ) |
| `USAGE_FILE` | — (chỉ trong bộ nhớ) | File JSON lưu lưu lượng theo tháng (Docker: `/data/usage.json`) |
| `TURN_STATS_REDIS` | — | `host:port` của Redis nhận `redis-statsdb` từ coturn |
| `TURN_STATS_REDIS_PASSWORD` | — | Mật khẩu Redis đó |
| `LICENCE_PUBLIC_KEY` | — | Khóa công khai Ed25519 (base64url) kiểm licence; nhiều khóa cách nhau bằng dấu phẩy. Trống = bỏ qua licence |
| `FREE_LICENCE_PUBLIC_KEY` | — | Khóa công khai của licence gói Free, cách nhau bằng dấu phẩy |
| `TURN_REQUIRE_LICENCE` | — | `1`: chỉ Hub có licence hợp lệ mới có TURN; hạn mức gói Free thành cứng |
| `SIGNAL_REQUIRE_LICENCE` | — | `1`: Hub không có licence hợp lệ (hoặc đã bị thu hồi) không kết nối được Relay, kể cả signaling. Bản app cũ chưa biết đăng ký sẽ mất xem từ xa qua Relay, nên chỉ bật khi người dùng đã cập nhật |
| `LICENCE_REVOKED` | — | Mã licence (`id`) bị thu hồi trước hạn, cách nhau bằng dấu phẩy |
| `USAGE_API_TOKEN` | — | Từ 32 ký tự: mở `GET /v1/usage` (xem [Lưu lượng của một tài khoản](#lưu-lượng-của-một-tài-khoản-trang-tài-khoản-trên-vnvrapp)) |
| `TRUST_PROXY` | — | `1`: lấy IP thật từ `X-Forwarded-For` (khi đứng sau Caddy) |
| `DEV_TURN` | — | Chỉ để phát triển: chạy kèm một TURN server (Pion) tại địa chỉ này |
| `DEV_TURN_IP` | IP private đầu tiên | Địa chỉ relay của TURN phát triển |

Biến chỉ dành cho file compose (coturn và container), không phải của chương trình Relay:

| Biến | Máy chủ riêng | Dùng chung | |
|---|---|---|---|
| `TURN_TOTAL_QUOTA` | `2000` | `120` | Số allocation TURN tối đa cả máy chủ (≈ 6 mỗi người xem) |
| `TURN_MAX_BPS` | `625000` | `625000` | Byte/giây tối đa mỗi allocation (≈ 5 Mbps) |
| `TURN_BPS_CAPACITY` | `0` (không trần) | `75000000` | Tổng byte/giây coturn được giữ chỗ; bằng `TURN_TOTAL_QUOTA` × `TURN_MAX_BPS` |
| `TURN_LISTEN_IP` | — | bắt buộc | IP trên card mạng mà coturn nghe và relay |
| `RELAY_PORT`, `STATS_PORT` | — | `8090`, `6390` | Cổng trên 127.0.0.1 của Relay và Redis thống kê |
| `CERT_ROOT` | — | `/etc/letsencrypt` | Thư mục certbot |
| `TURN_CPUS`/`TURN_MEM`, `RELAY_CPUS`/`RELAY_MEM`, `STATS_CPUS`/`STATS_MEM` | — | `1.0`/`512m`, `0.5`/`256m`, `0.25`/`128m` | Trần CPU và RAM của từng container |

## Chạy trên máy phát triển (không cần Docker)

```bash
cd relay
TURN_SECRET=dev DEV_TURN=0.0.0.0:3478 go run ./cmd/vnvr-relay
```

Thử hạn mức: thêm `LIMIT_TURN_BYTES_PER_GW_PER_MONTH=2MB USAGE_FILE=/tmp/usage.json`; TURN phát triển tự đếm byte như coturn.

Trên Hub chọn Relay **Tự host** `ws://127.0.0.1:8090` (`ws://` chỉ được chấp nhận với `localhost`/`127.0.0.1`). TURN phát triển không chặn IP nội bộ, **không dùng trên máy chủ thật**.

## Kiểm thử

```bash
go test -race ./...
```
