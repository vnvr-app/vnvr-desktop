# Cài VNVR Server trên Linux

VNVR Server là VNVR không cần màn hình: chạy trên Proxmox, mini PC hoặc NAS, ghi hình suốt ngày đêm và quản lý bằng trình duyệt trong mạng nhà bạn. Miễn phí như bản cho máy tính.

> **Bản beta**, có từ phiên bản 0.6.1. Máy Intel/AMD 64-bit (amd64) được hỗ trợ; arm64 (ví dụ TV box cài Armbian) đang thử nghiệm. Gặp lỗi, hãy [báo cho chúng tôi](https://github.com/vnvr-app/vnvr-desktop/issues).

## Trước khi cài

- Máy chạy Linux 64-bit: **Debian 12, Ubuntu 22.04 trở lên**, Proxmox, hoặc máy có Docker. Docker chỉ chạy được trên máy Linux.
- Ổ đĩa rộng: **ghi hình dừng khi ổ chứa bản ghi còn trống dưới 10 GB**.
- Đặt **IP cố định** cho máy trong router (DHCP reservation) để lần sau mở đúng địa chỉ.
- **Chỉ để trong mạng của bạn.** Đừng mở cổng của VNVR ra internet. Muốn xem từ xa, dùng [Hub](hub.md) hoặc VPN.

Các file cài đặt nằm ở [trang phát hành](https://github.com/vnvr-app/vnvr-desktop/releases/latest). Trong các lệnh dưới, thay `<phiên bản>` bằng số phiên bản trong tên file bạn tải.

## Cài đặt

Chọn một trong ba cách.

### Proxmox (khuyên dùng)

Tải `vnvr-server_<phiên bản>_amd64.deb` và `create-lxc.sh` về máy Proxmox, rồi chạy trong Shell của máy chủ:

```bash
sh create-lxc.sh vnvr-server_<phiên bản>_amd64.deb
```

Script tạo một container Debian 12, cài VNVR rồi in ra **địa chỉ** và **mã thiết lập**. Muốn đặt IP, dung lượng ổ hoặc thư mục chứa bản ghi thì ghi trước lệnh:

```bash
IP=192.168.1.50/24 GATEWAY=192.168.1.1 DISK=64 RECORDINGS=/mnt/disk/vnvr sh create-lxc.sh vnvr-server_<phiên bản>_amd64.deb
```

### Debian hoặc Ubuntu

Tải `install.sh` từ trang phát hành rồi chạy:

```bash
sudo sh install.sh
```

Script chọn đúng gói cho máy, kiểm file tải về rồi cài. Chạy lại lệnh này để nâng cấp. Xem mã thiết lập:

```bash
sudo cat /var/lib/vnvr/web/setup-code
```

Bản ghi nằm ở `/srv/vnvr`; nên gắn ổ ghi hình vào đó trước khi cài.

### Docker Compose

Tải `compose.yaml` từ trang phát hành, sửa múi giờ `TZ` nếu cần, rồi chạy trong thư mục đó:

```bash
docker compose up -d
```

Xem mã thiết lập trong nhật ký:

```bash
docker compose logs vnvr
```

## Mở lần đầu và đặt mật khẩu

Trên một máy cùng mạng, mở `https://<địa chỉ máy chủ>:8480`. Trình duyệt sẽ cảnh báo về chứng chỉ vì máy chủ tự ký; kiểm đúng địa chỉ rồi chọn tiếp tục.

1. Nhập **Mã thiết lập** lấy ở bước cài.
2. Đặt **Mật khẩu quản trị** từ 10 ký tự trở lên và nhập lại. Không có mật khẩu mặc định.
3. Bấm **Đặt mật khẩu và tiếp tục**.

Sau đó trình thiết lập ngắn hiện ra như trên bản máy tính; bạn có thể **Bỏ qua thiết lập**.

## Thêm camera

Ở trang chủ bấm **Thêm bằng IP hoặc RTSP**.

1. Chọn **Hãng**, hoặc để **Khác hoặc không rõ** để VNVR tự nhận diện.
2. Nhập **Địa chỉ IP hoặc tên máy** của camera hay đầu ghi.
3. Nhập **Tên đăng nhập** và **Mật khẩu** của thiết bị.
4. Bấm **Thêm thiết bị**.

Quét mạng và thêm qua đám mây của hãng cũng có ở hai thẻ bên cạnh, xem [Thêm thiết bị](adding-devices.md).

## Xem trực tiếp

Mở **Trực tiếp** rồi chọn camera hoặc đầu ghi ở danh sách bên trái.

Video phát theo khả năng của trình duyệt. Camera nào không hiện hình thì có thể do H.265: đặt luồng phụ của camera sang H.264 hoặc dùng trình duyệt khác.

Để ghi hình, xem [Ghi hình](recording.md). Để xem từ điện thoại, mở **Hub** và ghép điện thoại.

## Khác gì so với bản máy tính

- Một số thao tác (hiện mã QR thiết bị, ghép điện thoại, đổi mật khẩu camera, sao lưu…) sẽ hỏi lại mật khẩu quản trị.
- Sao lưu vào thư mục trên máy chủ được; **tải lên Google Drive, OneDrive, Dropbox, WebDAV, S3 chưa làm được trên trình duyệt**.
- AI nhận diện chạy bằng CPU. Lần đầu bật cần internet để tải mô hình; nên cấp ít nhất 2 nhân, 2 GB RAM và bật thử vài camera trước.
- **Mật khẩu camera** được mã hóa nhưng khóa nằm trong thư mục dữ liệu của máy chủ. Ai chép được thư mục đó, ổ máy ảo hoặc snapshot thì đọc được mật khẩu, nên hãy giữ kỹ các bản chép.

## Nâng cấp

| Cách cài | Lệnh |
|---|---|
| Debian, Ubuntu | `sudo sh install.sh` |
| Proxmox | `pct push` file `.deb` mới vào container rồi `apt install` |
| Docker | `docker compose pull && docker compose up -d` |

Cài đặt, mật khẩu, ghép nối và bản ghi được giữ nguyên.

## Khi gặp lỗi

| Hiện tượng | Cách xử lý |
|---|---|
| Quên mật khẩu quản trị | `sudo runuser -u vnvr -- /opt/vnvr/vnvr-core web-reset --data-dir /var/lib/vnvr` (Docker: `docker compose exec vnvr /opt/vnvr/vnvr-core web-reset --data-dir /data`). Camera và bản ghi không mất. |
| Báo "Unknown server name" | Mở bằng địa chỉ IP, hoặc thêm tên máy bằng `--web-host`. |
| Không mở được trang | Kiểm máy đang xem cùng mạng nội bộ. Xem nhật ký: `journalctl -u vnvr` (Docker: `docker compose logs vnvr`). |

Các tùy chọn nâng cao (Tailscale, reverse proxy, chứng chỉ riêng, thêm ổ đĩa) có trong [tài liệu cài đặt](https://github.com/vnvr-app/vnvr-desktop/blob/main/docs/reference/server-install.vi.md).
