[English](camera-brands.md) · **Tiếng Việt**

# Hãng camera: thông số kết nối trong mạng nội bộ

Có RTSP/ONVIF hay không tùy mẫu và firmware. Trong app: *Thêm thiết bị › Nhập thủ công › Hãng* (`LAN_BRANDS` trong `ui/src/lib/device-form.ts`).

| Hãng | Driver / cổng trong VNVR | Đường dẫn luồng chính / phụ | Tên đăng nhập | Mật khẩu | Bật trước |
|---|---|---|---|---|---|
| Dahua / KBVision | Dahua | `/cam/realmonitor?channel=1&subtype=0` / `subtype=1` | admin | đặt lúc cài | — |
| Imou | Dahua (lùi về ONVIF) | như Dahua | admin | mã an toàn trên nhãn, hoặc đặt trong app điện thoại | RTSP/ONVIF trong app điện thoại |
| Hikvision / HiLook | Hikvision | `/Streaming/Channels/101` / `102` | admin | đặt khi kích hoạt | — |
| EZVIZ | RTSP `rtsp://<ip>:554/Streaming/Channels/101` (một số mẫu có ONVIF) | `/Streaming/Channels/101` / `102` | admin | mã 6 chữ cái trên nhãn | bật RTSP, tắt mã hóa video |
| XMeye / iCSee | ONVIF, 8899 | `/user=U_password=P_channel=1_stream=0.sdp` / `stream=1` | admin | mật khẩu thiết bị (có thể trống khi xuất xưởng) | — |
| Yoosee | RTSP `rtsp://<ip>:554/onvif1` | `/onvif1` / `/onvif2` | admin | mật khẩu RTSP đặt trong app | RTSP |
| TP-Link Tapo | ONVIF, 2020 | `/stream1` / `/stream2` | tài khoản camera | tài khoản camera | tạo tài khoản camera; mẫu chạy pin không có |
| Tuya / Smart Life | RTSP `rtsp://<ip>:554/live/ch00_0` | tùy mẫu | admin | đặt trong app | công tắc ONVIF/RTSP, nếu có |
| Xiaomi | không | — | — | — | firmware gốc không có luồng cục bộ |

Thiết bị quét được có mã mẫu bắt đầu bằng `CS-` được coi là EZVIZ: các camera này trả lời SADP của Hikvision. EZVIZ chỉ công bố hỗ trợ ONVIF cho một số mẫu và phiên bản firmware ([FAQ](https://support.ezviz.com/faq/article/Whether-EZVIZ-devices-support-ONVIF-protocol)).

## Cổng nhận diện

Quét cổng trong LAN: 37777 (Dahua, Imou, KBVision), 8000 (Hikvision, HiLook, EZVIZ), 34567 (XMeye), 2020 (Tapo). Thêm hãng: thêm mục vào `LAN_BRANDS`, câu gợi ý vào `ui/locales/vi.json`, cổng dịch vụ vào `servicePorts` (`core/internal/discovery/portscan.go`).
