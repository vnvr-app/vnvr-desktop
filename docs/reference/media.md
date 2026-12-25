**English** · [Tiếng Việt](media.vi.md)

# Media core: go2rtc in vnvr-core

go2rtc (MIT, version and SHA-256 pinned in `core/third_party/go2rtc.lock`) runs as a child process of `vnvr-core`. It pulls RTSP from recorders and cameras and serves it on localhost without transcoding.

```
NVR / camera ──RTSP──► go2rtc (127.0.0.1, random port) ◄── vnvr-core ── media gateway (127.0.0.1) ◄── webview
```

## go2rtc configuration

Passed as inline JSON with `-config`; no file is written (`core/internal/stream/config.go`).

| Setting | Value |
|---|---|
| `api.listen` | `127.0.0.1:<random>` |
| `api.username` / `password` | random per start |
| `api.local_auth` | `true` |
| `api.origin` | `""` |
| `api.allow_paths` | `/api`, `/api/streams`, `/api/webrtc`, `/api/ws`, `/api/stream.mp4` |
| `rtsp`, `rtmp`, `srtp` | disabled |
| `webrtc.listen` | `127.0.0.1:<random>/udp` |
| `webrtc` candidates, ICE servers | none |
| `webrtc.filters` | loopback, `127.0.0.1`, `udp4` |
| `log.level` | `warn` (`debug` in debug mode) |

- Streams are added at run time through `/api/streams`, so source URLs with passwords stay in memory.
- A go2rtc WebRTC session also opens an mDNS socket and UDP sockets on all interfaces; the UI therefore plays over MSE.

## Media gateway

1. UI calls `live.open {deviceId, channel, stream}`.
2. The core checks access, adds the stream and issues a ticket for that stream, valid 60 s and once.
3. Result: `{trackId, webrtcUrl, mseUrl, token, expiresAt, codec}`.
4. `mseUrl`: WebSocket fMP4 (go2rtc's `/api/ws` protocol). `webrtcUrl`: POST an SDP offer with `Authorization: Bearer <token>`.
5. A stream nobody watches is removed after 30 s. If go2rtc exits it is restarted with 1–30 s backoff and streams in use are added again.
