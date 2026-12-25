[English](hub-discovery.md) · **Tiếng Việt**

# Tìm Hub và nối trực tiếp

Hub chỉ quảng bá khi ở vai trò Hub và `hub.discoverable` bật (mặc định). Mã nguồn: `core/internal/hub/{mdns,announce,direct}`, `core/internal/discovery/vnvr.go`.

## mDNS (UDP 5353)

- Dịch vụ `_vnvr._tcp.local.`, chỉ IPv4, trên card private hoặc link-local.
- Tên instance: tên Hub kèm 6 ký tự của `hub_id`. Tên máy: `vnvr-<8 ký tự của hub_id>.local.`
- Cổng SRV: cổng signaling trực tiếp.
- TXT: `v=1`, `id=<hub_id>`, `role=hub`. TXT không được tin cho tới khi kiểm chữ ký hoặc pin TLS.
- TTL: 120 s cho bản ghi theo máy, 4500 s cho bản ghi khác, 10 s cho trả lời legacy unicast, 0 khi tắt.

## Dò có chữ ký (UDP 47321)

Cho mạng chặn multicast. Client broadcast tới địa chỉ broadcast của dải mạng trên mỗi card.

```
hỏi (đúng 256 byte):  "VNVR?" | ver=1 (1) | nonce (16) | đệm 0
trả lời (≤ 256 byte): "VNVR!" | ver=1 (1) | len (2, big-endian) | body (JSON) | chữ ký (64)
body = {"v":1,"id":"<hub_id>","pk":"<B64>","n":"<tên>","port":<cổng>,"hs":true?}
chữ ký = Ed25519(hub_key, "vnvr-disc-v1\n" ‖ nonce ‖ body)
```

- Hub chỉ trả lời nguồn private, link-local, loopback; tối đa 10 trả lời/s tổng, 2/s mỗi IP.
- Client kiểm `id == ID(pk)` và chữ ký trên nonce của mình; Hub đã ghép thì `pk` phải khớp.

## Kết quả quét

`discovery.scan` trả `Found {via: "vnvr", host, port, hub: {id, name, verified, pk?, hs?}}`. `verified` là false khi chỉ thấy qua mDNS. Tìm thấy Hub không thay việc ghép: vẫn cần [liên kết ghép](hub-protocol.vi.md).

## Signaling trực tiếp

`wss://<địa chỉ>:<cổng>/v1/ws` trên Hub.

- Một cổng TCP, chọn ngẫu nhiên lần đầu, lưu ở `hub.direct.port`; bị chiếm thì chọn lại. Chỉ địa chỉ IPv4 private, từ chối nguồn công khai. Đọc lại địa chỉ mỗi 10 s.
- TLS 1.3, chứng chỉ tự ký bằng khóa Hub; Client pin `pk`.
- Bản tin: tập con của [Relay](hub-protocol.vi.md): `challenge`, `client`, `ready`, `signal`, `error`. Không có `ice`, chỉ host candidate.
- Giới hạn: 30 bản tin signal/phút mỗi IP, 8 kết nối mỗi IP, 32 tất cả, mỗi kết nối 60 s.
- `relayMode: "lan"`: Hub không nối Relay, chỉ nhận phiên trực tiếp.

**Thứ tự ở Client:** địa chỉ trực tiếp lấy từ giấy cấp quyền (`direct`), `hello` lần trước (`direct`) và một lượt tìm chạy song song; tối đa 8. Chờ `ready` 1,5 s và phiên 10 s, rồi mới dùng Relay. Hub tự từ chối thì báo luôn.

## Tường lửa Windows

Bộ cài thêm quy tắc vào (TCP, UDP) cho `vnvr-core.exe`, chỉ profile Private và cùng subnet; gỡ cài đặt thì xóa.
