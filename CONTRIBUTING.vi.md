[English](CONTRIBUTING.md) · **Tiếng Việt**

# Đóng góp cho VNVR Desktop

Cách đóng góp hữu ích nhất lúc này:

1. **Gửi báo cáo camera không chạy được:** trong app mở *Thông tin lỗi*, sao chép báo cáo, dán vào mẫu issue *Camera report*.
2. **Báo thiết bị chạy được:** model NVR/camera, firmware, tính năng đã thử. Dùng mẫu issue *Device compatibility*.
3. **Chia sẻ phản hồi API đã ẩn thông tin** (XML/JSON từ ISAPI, Dahua CGI, ONVIF) để làm dữ liệu test cho driver.

## Quy ước

- Commit ký theo DCO: thêm `Signed-off-by: Tên <email>` (`git commit -s`).
- Đóng góp được cấp phép theo AGPL-3.0. Khi gửi, bạn đồng thời cho phép người duy trì VNVR phân phối nó theo điều khoản giấy phép khác (cần cho kho ứng dụng và giấy phép thương mại).
- Mỗi pull request làm một việc, có mô tả và cách kiểm thử.
- **Không bao giờ** đưa mật khẩu, số serial, địa chỉ IP công khai hay hình ảnh camera thật vào issue, log hay fixture.
- **Thao tác quan trọng luôn có cảnh báo**: mọi thao tác thay đổi thiết bị, tài khoản, mạng hay dữ liệu (đổi tên, IP, cổng, mật khẩu, giờ, video, khởi động lại, kích hoạt, làm hàng loạt, xoá…) phải mở hộp thoại xác nhận trước khi chạy. Hộp thoại ghi rõ đối tượng (thiết bị, địa chỉ), giá trị cũ → mới và rủi ro bằng lời dễ hiểu (sai thì mất gì, khôi phục thế nào). Không bao giờ lưu âm thầm. Thao tác có thể làm mất truy cập còn phải tích ô "Tôi đã…" thì nút mới bấm được. Áp dụng cho cả desktop lẫn mobile.
- Lỗ hổng bảo mật: **không mở issue công khai**, xem [SECURITY.vi.md](SECURITY.vi.md).

## Kiểm tra trước khi gộp

CI trên GitHub không tự chạy. Chạy trên máy mình trước khi mở PR: `scripts/ci-local.sh` (macOS/Linux; thêm `core` hoặc `ui` để chạy một phần). Trên Windows, chạy `go test ./...` trong `core/` và `pnpm check && pnpm test` trong `ui/`.
