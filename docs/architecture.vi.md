[English](architecture.md) · **Tiếng Việt**

# Kiến trúc mã nguồn

Repo này chứa lõi `vnvr-core` (Go), giao diện desktop, Relay và API tài khoản.

```
vnvr-desktop/
├── core/                  Go module: github.com/vnvr-app/vnvr-desktop/core
│   ├── cmd/               vnvr-core (dịch vụ Windows / tiến trình do app khởi động), vnvr-ai, công cụ phát triển
│   ├── internal/
│   │   ├── app/           cài đặt các method RPC nội bộ
│   │   ├── rpc/, ipc/     JSON-RPC; named pipe (Windows) hoặc Unix socket
│   │   ├── discovery/     ONVIF WS-Discovery, SADP, DHIP, quét cổng
│   │   ├── drivers/       hikvision/, dahua/, onvif/, rtsp/
│   │   ├── link/          P2P của hãng (Dahua)
│   │   ├── stream/        go2rtc sidecar + media gateway (docs/reference/media.vi.md)
│   │   ├── hub/           ghép nối, phân quyền, client relay, phiên từ xa
│   │   ├── cloud/         các lệnh gọi tới api.vnvr.app (bản chính thức)
│   │   ├── vault/         bí mật thiết bị (DPAPI trên Windows, Keychain trên macOS)
│   │   ├── recorder/      ghi hình trên máy này
│   │   ├── ai/            phát hiện, biển số, khuôn mặt, đếm và quy tắc (ONNX Runtime)
│   │   ├── security/      kiểm tra bảo mật thiết bị
│   │   ├── installer/     khách hàng, công trình, gói bàn giao
│   │   └── …              alerts, notify, audit, backup, store và các gói khác
│   └── testdata/          phản hồi thiết bị đã ẩn thông tin, dùng làm fixture
├── ui/                    giao diện desktop: Tauri 2 (src-tauri/, lớp vỏ Rust mỏng) + web UI
│   ├── design/            hệ thống thiết kế: tokens.json (nguồn duy nhất) + README
│   ├── src/               component Svelte, style, i18n
│   ├── locales/           bản dịch: vi.json (key là câu tiếng Anh)
│   ├── preview/           trang xem các thành phần ở cả hai giao diện
│   └── scripts/           build-tokens.mjs, i18n-extract.mjs và các script khác
├── relay/                 máy chủ Relay (Go module riêng, xem relay/README.md)
├── api/                   Cloudflare Worker cho api.vnvr.app (cập nhật, đăng nhập, licence)
├── models/                manifest các model AI (file được tải về, không commit)
├── scripts/               build sidecar, tải go2rtc và model, CI trên máy
└── docs/                  hướng dẫn, tài liệu tra cứu, ghi chú phát hành
```

## Giao diện desktop (Tauri 2)

- **Rust chỉ là lớp vỏ mỏng:** cửa sổ, tích hợp hệ thống, cập nhật và cầu nối tới `vnvr-core`. Không có logic camera trong Rust.
- **Video:** webview phát luồng WebRTC (H.264) và MSE (H.265) từ go2rtc do `vnvr-core` chạy.
- **Thiết kế:** [ui/design/README.md](../ui/design/README.md). Token trong `ui/design/tokens.json` là nguồn duy nhất; `node ui/scripts/build-tokens.mjs` sinh `tokens.css` (`--check` để kiểm tra). **Dark mặc định** và **Light**, theo hệ điều hành cho đến khi người dùng chọn. Mọi màu đều qua token.
- **Đa ngôn ngữ:** giao diện viết bằng tiếng Anh, câu tiếng Anh chính là key: `t("Add device")`. Bản dịch là file JSON phẳng trong `ui/locales/`, nạp lúc chạy, nên thêm hay sửa bản dịch **không cần build lại**. Hỗ trợ biến `{name}`, số nhiều/lựa chọn kiểu ICU và ngữ cảnh (`Record|verb`). `node ui/scripts/i18n-extract.mjs` liệt kê chuỗi chưa dịch; `--write` thêm key mới vào mọi file ngôn ngữ.

## Ranh giới quan trọng

- **Giao diện không lưu mật khẩu thiết bị hay khóa riêng.** Giao diện gọi RPC như một client; bí mật do `vnvr-core` lưu.
- **Một giao thức RPC cho mọi client.** Giao diện desktop, app điện thoại và Desktop kết nối tới Hub khác dùng cùng các method ([local-rpc.md](reference/local-rpc.vi.md), [hub-protocol.md](reference/hub-protocol.vi.md)); chỉ khác đường truyền.
- **Driver tách biệt và kiểm thử bằng fixture.** Mỗi giao thức một gói, test chạy trên phản hồi đã ghi lại, để người đóng góp không có NVR vẫn chạy được test.
