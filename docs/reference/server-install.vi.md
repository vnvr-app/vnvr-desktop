# VNVR Server: cài đặt (bản beta)

[English](server-install.md)

VNVR Server là VNVR không cần màn hình: chạy trên Proxmox, mini PC hoặc NAS,
ghi hình suốt ngày đêm và quản lý bằng trình duyệt trong mạng nhà bạn. Miễn
phí như app desktop. Hỗ trợ máy Intel/AMD 64-bit (amd64); arm64 (ví dụ TV box
cài Armbian) đang thử nghiệm. AI nhận diện chạy
bằng CPU, chưa dùng card đồ họa.

## Trước khi cài

Ghi hình dừng khi ổ chứa bản ghi còn trống dưới 10 GB, nên cấp cho máy ổ đĩa
dư nhiều hơn mức đó.

- **Chỉ để trong mạng của bạn.** Đừng mở cổng này ra internet. Muốn xem từ xa,
  dùng Hub (ghép điện thoại) hoặc VPN.
- **Mật khẩu camera** được mã hóa, nhưng khóa nằm ngay trong thư mục dữ liệu
  của máy chủ. Ai chép được thư mục đó, ổ máy ảo, snapshot hoặc bản sao lưu
  Proxmox thì đọc được mật khẩu. Hãy giữ kỹ các bản chép đó.
- Sau này bạn mở máy chủ theo địa chỉ IP: nên đặt IP cố định cho nó trong
  router hoặc pfSense (DHCP reservation).

## Cài bằng một lệnh

Không cần tải file trước. Trên máy Proxmox (địa chỉ thứ hai có số phiên bản):

```bash
wget -q https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/create-lxc.sh && sh create-lxc.sh https://github.com/vnvr-app/vnvr-desktop/releases/download/v0.7.0/vnvr-server_0.7.0_amd64.deb
```

Trên Debian hoặc Ubuntu:

```bash
wget -qO- https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/install.sh | sudo sh
```

Với Docker Compose:

```bash
mkdir -p vnvr && cd vnvr && wget -q https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/compose.yaml && docker compose up -d
```

## Proxmox (khuyên dùng): container LXC

1. Từ trang phát hành, tải `vnvr-server_<phiên bản>_amd64.deb` và
   `create-lxc.sh` về máy Proxmox (mục Shell của máy chủ).
2. Chạy:

   ```bash
   sh create-lxc.sh vnvr-server_<phiên bản>_amd64.deb
   ```

   Script tạo container Debian 12, cài VNVR rồi in địa chỉ và mã thiết lập.

Tùy chọn đặt trước lệnh, ví dụ IP cố định, ổ lớn hơn, hoặc thư mục trên máy
Proxmox để chứa bản ghi:

```bash
IP=192.168.1.50/24 GATEWAY=192.168.1.1 DISK=64 RECORDINGS=/mnt/disk/vnvr sh create-lxc.sh vnvr-server_<phiên bản>_amd64.deb
```

Các tùy chọn khác: `CTID`, `NAME`, `CORES`, `MEMORY`, `BRIDGE`, `STORAGE`,
`TEMPLATE_STORAGE` (giải thích ở đầu script). Bridge phải thông tới mạng có
camera.

## Debian hoặc Ubuntu (máy ảo, mini PC, Armbian)

```bash
sudo apt install ./vnvr-server_<phiên bản>_amd64.deb
```

Bản ghi nằm ở `/srv/vnvr`; nên gắn ổ ghi hình vào đó trước khi cài, hoặc thêm
sau (xem "Thêm ổ đĩa"). Xem mã thiết lập:

```bash
sudo cat /var/lib/vnvr/web/setup-code
```

Hoặc để script làm: tải `install.sh` từ trang phát hành rồi chạy. Script tự
chọn gói hợp với máy, kiểm tra tệp tải về và cài; chạy lại là nâng cấp.

```bash
sudo sh install.sh
```

## Docker Compose

Chỉ dùng trên máy Linux (máy chủ dùng mạng của máy). Tải `compose.yaml` từ
trang phát hành, sửa múi giờ trong tệp nếu cần, rồi:

```bash
docker compose up -d
```

```bash
docker compose logs vnvr
```

Mã thiết lập nằm trong nhật ký.

## Đăng nhập lần đầu

1. Trên máy tính cùng mạng, mở `https://<địa chỉ máy chủ>:8480`.
2. Trình duyệt cảnh báo về chứng chỉ vì máy chủ tự ký. Nếu muốn đối chiếu,
   nhật ký máy chủ có dấu vân tay SHA-256; sau đó bấm tiếp tục.
3. Gõ mã thiết lập và đặt mật khẩu quản trị (từ 10 ký tự). Không có mật khẩu
   mặc định.
4. Thêm camera, bật ghi hình, và nếu muốn thì ghép điện thoại ở mục Hub.

## Cài đặt của máy chủ

Debian và LXC: sửa dòng `VNVR_ARGS=` trong `/etc/default/vnvr`, rồi
`sudo systemctl restart vnvr`. Docker: dòng `command:` trong `compose.yaml`.

| Cờ | Dùng khi |
|---|---|
| `--web-allow=100.64.0.0/10` | mở qua Tailscale |
| `--web-host=camera.nha.vn` | mở bằng tên riêng của bạn |
| `--web-root=/mnt/disk2` | thêm thư mục cho bản ghi hoặc sao lưu |
| `--web-cert=… --web-key=…` | dùng chứng chỉ riêng |
| `--web-http --web-trusted-proxy=192.168.1.5` | đặt sau reverse proxy ở địa chỉ đó |
| `--scan-subnets=192.168.1.0/24,192.168.10.0/24` | quét TCP camera xuyên subnet định tuyến (chỉ RFC1918 `/24`, tối đa 8 dải) cho VM NAT / L3 Mesh |
| `--ai-threads=2 --ai-fps=2 --ai-model=nano` | giới hạn luồng ONNX CPU (`0`: tự động theo cgroup `cpu.max`, tối đa `2`) và giảm FPS AI cho VM |
| `--min-free-gb=10` | ngưỡng dung lượng trống tối thiểu (`1..100` GiB) để tạm dừng ghi hình, có hysteresis chống bật/tắt liên tục |
| `--vault-passphrase-file=/etc/vnvr/vault.passphrase` | bọc khóa chính Vault vào `vault.key.sealed` (hoặc dùng `CREDENTIALS_DIRECTORY/vault-passphrase`). Lưu ý: nếu VM **không có vTPM**, khóa giải mã của `systemd-creds` vẫn nằm trên ổ đĩa ảo `.vhdx` — chỉ an toàn thật sự trước lộ snapshot khi có vTPM hoặc nạp mật khẩu từ nguồn ngoài |

Giới hạn cgroup v2 tùy chọn cho VM chia sẻ RAM/CPU được cung cấp tại `/usr/share/doc/vnvr-server/vnvr-vm.conf` (sao chép vào `/etc/systemd/system/vnvr.service.d/10-vm.conf` rồi `systemctl daemon-reload && systemctl restart vnvr`).

Nếu không có cờ cuối, máy chủ chỉ trả lời địa chỉ mạng riêng và chỉ qua HTTPS.

### Thêm ổ đĩa

Gắn ổ, giao cho máy chủ (`sudo chown vnvr:vnvr /mnt/disk2`; Docker:
`chown 10001:10001` và gắn vào trong `compose.yaml`), thêm
`--web-root=/mnt/disk2`, khởi động lại, rồi chọn thư mục ở Cài đặt, mục Ghi
hình.

## Sao lưu, và chuyển từ app trên máy tính

Cài đặt, mục Sao lưu: chọn một thư mục của máy chủ (tốt nhất ở ổ khác), đặt
mật khẩu sao lưu, thỉnh thoảng tải một bản về. Muốn chuyển từ VNVR trên máy
tính sang: sao lưu ở máy đó, rồi trên máy chủ chọn "Phục hồi từ tệp…" và chọn
tệp vừa tạo. Bản ghi hình không nằm trong bản sao lưu; điện thoại phải ghép lại.

Đẩy bản sao lưu lên Google Drive, OneDrive, Dropbox, WebDAV hoặc S3
([cloud-backup.vi.md](cloud-backup.vi.md)) chưa có trên giao diện trình duyệt.

## AI nhận diện

Bật cho từng camera. Lần đầu máy chủ tải bộ chạy AI và mô hình, nên lúc đó
cần có internet. AI chạy bằng CPU: cấp cho container hoặc máy ảo ít nhất 2
nhân và 2 GB RAM, bật vài camera trước rồi theo dõi tải CPU.

## Nâng cấp

- Debian và LXC: `apt install ./vnvr-server_<bản mới>_amd64.deb` (Proxmox:
  đưa tệp vào container bằng `pct push` trước). Cài đặt, mật khẩu, thiết bị đã
  ghép và bản ghi được giữ nguyên.
- Docker: `docker compose pull && docker compose up -d`.

## Quên mật khẩu

Lệnh sau xóa mật khẩu web và in mã thiết lập mới; camera và bản ghi giữ nguyên.

```bash
sudo runuser -u vnvr -- /opt/vnvr/vnvr-core web-reset --data-dir /var/lib/vnvr
```

Trên Proxmox, thêm `pct exec <số container> --` ở đầu và bỏ `sudo`. Docker:

```bash
docker compose exec vnvr /opt/vnvr/vnvr-core web-reset --data-dir /data
```

## Khi có trục trặc

- Nhật ký: `journalctl -u vnvr` (Docker: `docker compose logs vnvr`).
- Báo "Unknown server name": mở bằng địa chỉ IP, hoặc thêm tên bằng
  `--web-host`.
- Video không phát: trình duyệt có thể không phát được H.265; đặt luồng phụ
  của camera là H.264 hoặc dùng trình duyệt khác.

## Gỡ cài đặt

`sudo apt remove vnvr-server` gỡ chương trình. Cài đặt (`/var/lib/vnvr`) và bản
ghi (`/srv/vnvr`) còn lại cho tới khi bạn tự xóa.
