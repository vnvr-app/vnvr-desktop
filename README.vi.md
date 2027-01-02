[English](README.md) · **Tiếng Việt**

# VNVR Desktop

**Một ứng dụng cho mọi camera.** Xem, điều khiển và xem lại camera, đầu ghi (NVR) trên Windows và macOS: hỗ trợ trực tiếp Hikvision, Dahua và KBVision; Imou, EZVIZ, XMeye và các hãng khác trong mạng nội bộ qua giao diện tương thích Hikvision hoặc Dahua, ONVIF hoặc RTSP, tuỳ thiết bị hỗ trợ gì.

Tải về: [bản phát hành mới nhất](https://github.com/vnvr-app/vnvr-desktop/releases/latest) · Trang web: [vnvr.app](https://vnvr.app)

[![Facebook](https://img.shields.io/badge/Facebook-VNVR%20Vietnam-0866FF?logo=facebook&logoColor=white)](https://www.facebook.com/groups/vnvrapp) [![Discord](https://img.shields.io/badge/Discord-Tham%20gia-5865F2?logo=discord&logoColor=white)](https://discord.gg/Akb7XrJgYg)

## Ảnh màn hình

*Dữ liệu minh hoạ.*

| Trang chủ | Xem trực tiếp |
|---|---|
| ![Trang chủ](docs/images/vi/home.webp) | ![Xem trực tiếp](docs/images/vi/live-wall.webp) |

| Xem lại | Sự kiện |
|---|---|
| ![Xem lại](docs/images/vi/playback.webp) | ![Sự kiện](docs/images/vi/events.webp) |

| Vùng và vạch đếm AI | Đếm xe |
|---|---|
| ![Vùng và vạch đếm AI](docs/images/vi/ai-setup.webp) | ![Đếm xe](docs/images/vi/ai-counting.webp) |

<p><img src="docs/images/phone-live.webp" width="260" alt="Xem trực tiếp trên điện thoại"></p>

## Tính năng

- Tường xem trực tiếp có nhóm, phóng to và đàm thoại hai chiều; xem lại bản ghi của đầu ghi và ghi hình trên máy này.
- Thêm camera bằng quét mạng LAN, địa chỉ, số serial (P2P Dahua/KBVision) hoặc mã QR.
- AI chạy trên máy của bạn: sự kiện đối tượng, biển số và khuôn mặt. Tắt cho đến khi bạn bật.
- Công cụ cho thợ lắp đặt: khách hàng, công trình, sơ đồ mặt bằng, công cụ tính, báo giá, bàn giao.
- **Hub**: điện thoại hoặc máy tính khác xem camera của bạn thông qua máy này.

| Vai trò | Làm gì |
|---|---|
| Độc lập (mặc định) | Camera trên máy này và trong mạng của nó |
| Hub | Cho xem từ xa qua Relay |
| Kết nối Hub khác | Xem camera của một VNVR Hub khác |

Video được mã hóa giữa Hub và thiết bị của bạn. Relay chỉ giúp hai bên tìm nhau hoặc chuyển tiếp các gói đã mã hóa.

## VNVR Cloud và Relay của riêng bạn

Bản chính thức dùng được VNVR Cloud (`relay.vnvr.app`), cần đăng nhập miễn phí. Hub chưa đăng nhập chỉ hoạt động trong mạng nội bộ.

Bản build từ mã nguồn này không có địa chỉ VNVR Cloud. Hãy chạy [Relay của riêng bạn](relay/README.md), ví dụ sau một Cloudflare Tunnel.

## Camera không thêm được?

Trong hộp thoại thêm thiết bị hoặc menu của camera, mở **Thông tin lỗi**, sao chép báo cáo và dán vào một [issue mới](https://github.com/vnvr-app/vnvr-desktop/issues/new/choose). Báo cáo đã bỏ mật khẩu, tên đăng nhập, địa chỉ và số serial. Hãy đọc lại trước khi gửi. Cần hỏi thêm, mời bạn vào [nhóm Facebook](https://www.facebook.com/groups/vnvrapp) hoặc [Discord](https://discord.gg/Akb7XrJgYg).

## VNVR Server cho Linux (beta)

VNVR không cần màn hình, chạy trên Proxmox, mini PC, NAS hoặc Docker, quản lý bằng trình duyệt trong
mạng nhà bạn. Trên Debian hoặc Ubuntu:

```bash
wget -qO- https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/install.sh | sudo sh
```

Proxmox và Docker có trong [hướng dẫn](docs/guide/vi/server.md). Xem thêm [cài đặt](docs/reference/server-install.vi.md) và
[giao diện web](docs/reference/server.vi.md).

## Build từ mã nguồn

Cần Go, Node.js kèm pnpm và Rust.

```sh
cd ui
pnpm install
pnpm sidecars
pnpm bundle --bundles app   # macOS
pnpm bundle --bundles nsis  # Windows
```

Chi tiết: [docs/release.md](docs/release.md).

## Tài liệu

- [Hướng dẫn sử dụng](docs/guide/README.vi.md)
- [Kiến trúc](docs/architecture.vi.md) · [Tài liệu tra cứu](docs/reference/README.vi.md)
- [Đóng góp](CONTRIBUTING.vi.md) · [Bảo mật](SECURITY.vi.md)

## Giấy phép

[GNU AGPL v3](LICENSE): bạn được dùng, sửa và chia sẻ VNVR; nếu phân phối bản đã sửa, hoặc cho người khác dùng qua mạng, bạn phải công khai mã nguồn của bản đó theo cùng giấy phép. Tên và logo "VNVR" là nhãn hiệu, không thuộc phạm vi giấy phép (xem [NOTICE](NOTICE)). Thành phần của bên thứ ba: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
