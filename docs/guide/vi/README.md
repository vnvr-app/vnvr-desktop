# Hướng dẫn sử dụng VNVR

VNVR là ứng dụng mã nguồn mở (AGPL-3.0) để xem trực tiếp, xem lại, điều khiển và ghi hình camera, đầu ghi (NVR) của nhiều hãng trên Windows và macOS. Ứng dụng gồm hai phần: giao diện bạn đang dùng và **dịch vụ VNVR** (`vnvr-core`) chạy nền, giữ kết nối tới thiết bị, mật khẩu và bản ghi. Giao diện chỉ nói chuyện với dịch vụ trên chính máy này.

## Mục lục

1. [Bắt đầu](getting-started.md): cài đặt, thiết lập lần đầu, các trang chính, trợ giúp
2. [Thêm thiết bị](adding-devices.md): quét mạng, nhập tay, qua cloud của hãng, webcam và thiết bị ghi hình, và mỗi cách có ý nghĩa gì về bảo mật
3. [Xem trực tiếp và phím tắt](live-view.md)
4. [Nhóm camera](camera-groups.md): gom camera của nhiều đầu ghi để xem cùng nhau
5. [Xem lại và clip](playback.md)
6. [Sự kiện và AI](events-and-ai.md)
7. [Chọn AI cho từng camera](ai-models.md)
8. [Kịch bản: camera thấy, VNVR tự làm](scenarios.md)
9. [Ghi hình trên máy tính này](recording.md)
10. [Truy cập từ xa với Hub](hub.md)
11. [Dùng điện thoại làm camera](phone-camera.md)
12. [Tài khoản gửi thông báo: Telegram, Zalo Bot, Zalo Chat](telegram.md)
13. [Cảnh báo mất kết nối](lost-connections.md)
14. [Kết nối AI Agent (MCP) và nhà thông minh](agents.md)
15. [Sao lưu và khôi phục](backup.md)
16. [Sao lưu bản ghi lên kho lưu trữ của bạn](recording-backup.md)
17. [Cài VNVR Server trên Linux](server.md) (beta): Proxmox, Debian, Ubuntu, Docker
18. [Khắc phục sự cố](troubleshooting.md)

## Quy ước

- Tên nút và mục menu được in **đậm**, đúng như trong ứng dụng khi chọn tiếng Việt.
- "Đầu ghi" là NVR/DVR; "kênh" là một camera trên đầu ghi; "luồng chính / luồng phụ" là HD / SD.
- Đổi ngôn ngữ ở biểu tượng quả địa cầu trên thanh trên cùng, hoặc **Cài đặt › Chung**.
