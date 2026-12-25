[English](testing-windows.md) · **Tiếng Việt**

# Chạy thử trên Windows

Windows là nền tảng phát hành chính. Kho công khai build trên máy do GitHub cung cấp (GitHub-hosted runner).
Có hai lớp kiểm tra: tự động, và bằng tay với bộ cài và thiết bị thật.

## 1. Kiểm tra tự động

```sh
gh workflow run ci.yml --ref <nhánh> -f runners=github
gh workflow run release.yml --ref <nhánh> -f mac=github -f windows=github   # build bộ cài, artifact vnvr-windows_amd64
```

Phải truyền các cờ: mặc định khi chạy tay là runner self-hosted riêng của người bảo trì.

Muốn chạy trên máy Windows của mình, cần Git, Visual Studio 2022 **Build Tools** (workload *Desktop development
with C++*), WebView2 Runtime (Windows 11 có sẵn), Go, Node.js với pnpm, Rust:

```powershell
cd core; go vet ./...; go test ./...
cd ../ui; pnpm install --frozen-lockfile; pnpm check; pnpm test; node scripts/i18n-extract.mjs --strict
pnpm sidecars
cd src-tauri; cargo check --locked; cargo test --locked
cd ..; pnpm bundle --bundles nsis
```

## 2. Kiểm tra bằng tay với bộ cài

Cài bộ cài (cùng mạng LAN với đầu ghi nếu muốn thử thiết bị thật), rồi kiểm tra:

- [ ] Bộ cài đăng ký dịch vụ `vnvr-core` (*services.msc*: Running, Automatic), gỡ cài thì dịch vụ biến mất.
- [ ] Mở app: kết nối dịch vụ qua named pipe, không hỏi quyền quản trị.
- [ ] Quét LAN thấy đầu ghi (cả đầu ghi không trả lời multicast, hiện dạng TCP).
- [ ] Thêm đầu ghi: mật khẩu lưu bằng DPAPI, khởi động lại máy vẫn kết nối được.
- [ ] Live: lưới, phóng to, toàn màn hình, HD/SD, không bị bóp hình khi đổi camera.
- [ ] Xem lại: timeline, tốc độ 1–8×, lưu clip MP4 mở được bằng trình phát của Windows.
- [ ] PTZ và preset.
- [ ] AI người/xe dùng GPU (DirectML), xem mức dùng CPU/GPU trong Task Manager.
- [ ] Ghi trên máy: bật công tắc ghi, lịch, ghi theo sự kiện; máy không ngủ khi đang ghi.
- [ ] Hub: bật Hub, ghép một máy khác, xem từ xa.
- [ ] Dùng bình thường thì Windows Firewall không hỏi mở cổng (core chỉ nghe 127.0.0.1; nhận bàn giao qua mạng mới mở tạm một cổng LAN).
- [ ] Khởi động lại Windows: dịch vụ tự chạy trước khi đăng nhập.

## Bộ cài build trên Mac

Bộ cài từ `scripts/build-windows-on-mac.sh` chưa từng chạy trên Windows. Trước khi công bố phải cài thử,
nâng cấp từ bản cũ và gỡ cài trên máy Windows thật.
