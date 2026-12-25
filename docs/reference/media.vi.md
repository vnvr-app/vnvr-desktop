[English](media.md) · **Tiếng Việt**

# Lõi media: go2rtc trong vnvr-core

go2rtc (MIT, ghim phiên bản và SHA-256 ở `core/third_party/go2rtc.lock`) chạy là tiến trình con của `vnvr-core`, kéo RTSP từ đầu ghi và camera rồi phát trên localhost, không chuyển mã.

```
NVR / camera ──RTSP──► go2rtc (127.0.0.1, cổng ngẫu nhiên) ◄── vnvr-core ── cổng media (127.0.0.1) ◄── webview
```

## Cấu hình go2rtc

Truyền JSON trực tiếp qua `-config`, không ghi tệp (`core/internal/stream/config.go`).

| Mục | Giá trị |
|---|---|
| `api.listen` | `127.0.0.1:<ngẫu nhiên>` |
| `api.username` / `password` | ngẫu nhiên mỗi lần chạy |
| `api.local_auth` | `true` |
| `api.origin` | `""` |
| `api.allow_paths` | `/api`, `/api/streams`, `/api/webrtc`, `/api/ws`, `/api/stream.mp4` |
| `rtsp`, `rtmp`, `srtp` | tắt |
| `webrtc.listen` | `127.0.0.1:<ngẫu nhiên>/udp` |
| `webrtc` candidates, ICE server | không có |
| `webrtc.filters` | loopback, `127.0.0.1`, `udp4` |
| `log.level` | `warn` (`debug` ở chế độ gỡ lỗi) |

- Stream thêm lúc chạy qua `/api/streams`, nên URL có mật khẩu chỉ nằm trong bộ nhớ.
- Phiên WebRTC của go2rtc còn mở mDNS và socket UDP trên mọi card, nên giao diện phát bằng MSE.

## Cổng media

1. Giao diện gọi `live.open {deviceId, channel, stream}`.
2. Core kiểm quyền, thêm stream, cấp vé cho stream đó, sống 60 s, dùng một lần.
3. Kết quả: `{trackId, webrtcUrl, mseUrl, token, expiresAt, codec}`.
4. `mseUrl`: WebSocket fMP4 (giao thức `/api/ws` của go2rtc). `webrtcUrl`: POST SDP offer kèm `Authorization: Bearer <token>`.
5. Stream không ai xem bị gỡ sau 30 s. go2rtc thoát thì được chạy lại (lùi 1–30 s) và nạp lại stream đang dùng.
