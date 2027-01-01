# Giao diện web của VNVR Server (`vnvr-core --web`)

[English](server.md)

Cho máy không có màn hình (LXC, máy ảo, mini PC, NAS). **Tắt** trừ khi chạy
với `--web`; bản desktop không đổi.

## Cờ

| Cờ | Ý nghĩa |
|---|---|
| `--web :8480` | Bật giao diện web |
| `--web-cert`, `--web-key` | Chứng chỉ riêng; mặc định tự ký, lưu ở `<data>/web` |
| `--web-http` | HTTP không TLS, chỉ cho chính máy đó và `--web-trusted-proxy` |
| `--web-trusted-proxy` | Proxy được tin `X-Forwarded-For` |
| `--web-host` | Thêm tên máy được chấp nhận trong `Host` |
| `--web-allow` | Thêm mạng được phép ngoài mạng riêng (ví dụ Tailscale `100.64.0.0/10`) |
| `--web-root` | Thêm thư mục được chọn để ghi hình, sao lưu, tải về |
| `--web-dir` | Đọc giao diện từ thư mục (khi phát triển) |

Lệnh `vnvr-core web-reset --data-dir <dir>` xóa mật khẩu và in mã thiết lập mới.

## Đường dẫn

| Đường | Việc |
|---|---|
| `GET /` | Giao diện (nhúng vào chương trình khi build với tag `webui`) |
| `GET /api/status`, `POST /api/setup`, `/api/login`, `/api/logout`, `/api/password`, `/api/confirm` | Đăng nhập |
| `POST /api/upload?name=….vnvrbak` | Gửi tệp sao lưu lên để phục hồi; giữ 3 tệp mới nhất trong `<media-dir>/VNVR Uploads` (chỉ xóa tệp `upload-*.vnvrbak`), mỗi lúc một lượt gửi |
| `GET /rpc` | WebSocket, JSON-RPC giống [local-rpc.vi.md](local-rpc.vi.md), mỗi dòng một thông điệp |
| `GET /media/{mse,file}/…` | Chuyển tiếp cổng media (vé của từng luồng vẫn áp dụng) |
| `GET /files?path=` | Tải tệp đã lưu trong các thư mục cho phép |
| `GET /health` | Kiểm tra sống, không cần đăng nhập |

## Bảo mật

- Không có mật khẩu mặc định. Lần đầu cần mã thiết lập in trong log.
- Mật khẩu: tối thiểu 10 ký tự, Argon2id (64 MiB, 3 vòng), `<data>/web/password.json` 0600.
- Phiên: 32 byte ngẫu nhiên, cookie `HttpOnly`, `Secure`, `SameSite=Strict`;
  nằm trong bộ nhớ (khởi động lại phải đăng nhập lại); hết hạn sau 7 ngày không
  dùng, tối đa 30 ngày; đổi hoặc xóa mật khẩu là đăng xuất mọi nơi.
- Thử sai: khóa theo địa chỉ (IPv6 theo /64) từ lần thứ 5 (30 giây, gấp đôi,
  tối đa 15 phút). Khi có 50 lần sai trong 10 phút thì khóa chung 5 phút các
  địa chỉ lạ; địa chỉ đã từng đăng nhập đúng không bị khóa chung.
- Một địa chỉ giữ tối đa 128 kết nối (tổng 512); thân yêu cầu đăng nhập phải
  gửi xong trong 10 giây.
- Trình phát đang mở bị cắt trong 5 giây sau khi đăng xuất hoặc đổi mật khẩu.
- Chỉ địa chỉ mạng riêng; `Host` phải là địa chỉ IP hoặc tên đã biết;
  `POST` và WebSocket phải cùng `Origin`; CSP chặn mã ngoài.
- Mỗi lệnh RPC được phân loại trong `core/internal/web/policy.go`: cho phép,
  phải nhập lại mật khẩu, còn lại bị từ chối. Test bắt buộc mọi lệnh mới phải
  được phân loại.
- Phải nhập lại mật khẩu khi: mã QR thiết bị, ghép điện thoại, bàn giao, sao
  lưu và phục hồi, đổi mật khẩu camera, liên kết kênh cảnh báo, thêm bộ phát
  hiện HTTP, đổi quyền máy khách Hub, đăng nhập tài khoản; và khi lệnh sẽ gửi
  mật khẩu đã lưu hay ảnh tới nơi mới (đổi địa chỉ camera, thêm hàng loạt
  bằng mật khẩu chung, chat hoặc webhook mới, relay mới).
- `settings.set` từ trình duyệt chỉ ghi được `ui.*` và `audit.retentionDays`.
- Thư mục và tệp do trình duyệt chỉ định phải nằm trong `--media-dir` hoặc
  `--web-root` (đã giải hết liên kết mềm).
- Nhật ký ghi người dùng web là `web` kèm địa chỉ trình duyệt.

## Giới hạn

- Khóa giải mã mật khẩu camera nằm cùng thư mục dữ liệu: ai chép được cả thư
  mục (hoặc snapshot máy ảo) đọc được mật khẩu.
- Không mở cổng này ra internet; xem từ xa đi qua Hub.
- Trình duyệt phát qua MSE (không WebRTC); H.265 tùy trình duyệt.
- Từ trình duyệt chỉ kết nối được WebDAV và S3 ([cloud-backup.vi.md](cloud-backup.vi.md)); chưa dùng được
  Google Drive, OneDrive, Dropbox và chưa khôi phục được thẳng từ kho lưu trữ.
- Sau khi khởi động lại, máy chủ không còn nhớ địa chỉ nào từng đăng nhập, nên
  người đang đoán mật khẩu liên tục có thể làm chủ máy tạm không vào được.
