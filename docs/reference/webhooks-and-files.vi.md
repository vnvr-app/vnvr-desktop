[English](webhooks-and-files.md) · **Tiếng Việt**

# Webhook và tệp sao lưu

## Webhook cảnh báo

`POST` JSON tới địa chỉ đặt bằng `notify.config.set`; mã 2xx là thành công. Có khóa thì kèm header `X-VNVR-Signature: sha256=<hex HMAC-SHA256 của thân>`.

```json
{ "type": "vnvr.alert", "version": 1, "text": "…", "picture": "<JPEG base64>",
  "event": { "id": 1, "kind": "person", "source": "ai", "deviceId": "…", "deviceName": "…",
             "channel": 1, "camera": "…", "start": "2026-01-01T00:00:00Z" } }
```

| `type` | Đối tượng kèm theo |
|---|---|
| `vnvr.alert` | `event` (còn có `raw?`, `held?`, `end?`; có `end` khi mất video hoặc che camera đã hết trước lúc gửi) |
| `vnvr.alert.over` | `event` có `end`: mất video hoặc che camera đã báo trước đó nay đã hết |
| `vnvr.scan` | `scan {jobId, failed, found, cameras, from, to}` |
| `vnvr.person` | `person {id, name, deviceId, deviceName, channel, camera, at, test?}` |
| `vnvr.vehicle` | `vehicle {event: "in"\|"out"\|"overstay", unknown?, gate, plate, name?, deviceId, deviceName, channel, camera, at}` |
| `vnvr.scenario` | `scenario {id, name, deviceId, channel, camera, at, speak?, volume?}`; `speak: true` là nhờ bên nhận đọc `text` thành tiếng, âm lượng `volume` phần trăm |
| `vnvr.outage` | `outage {state: "lost"\|"back"\|"unstable"\|"steady", items: [{kind, deviceId?, deviceName?, channel?, camera?, start, end?}]}`; `kind` như `outages.history` |
| `vnvr.test` | không có |

## Webhook cổng (sổ xe)

Theo từng cổng (`gate.webhook`): `enabled`, `url` (http/https, không chứa tài khoản hay `#`, ≤ 500), `secret` (16–128, chỉ ghi), `events` (`in`, `out`, `closed`; trống là cả ba), `pictures`.

Header: `Content-Type: application/json`, `User-Agent: VNVR-webhook/1`, `X-VNVR-Event`, `X-VNVR-Delivery` (id duy nhất), `X-VNVR-Signature` khi có khóa. Chờ tối đa 8 s; không theo chuyển hướng; thử lại sau 5 s, 30 s, 2 phút; hàng đợi 1000 tin trong bộ nhớ.

```json
{
  "event": "out", "delivery": "9f1c…", "sentAt": "2026-01-01T08:40:00Z",
  "gate": {"id": "car-park", "name": "Bãi xe", "kind": "depot", "capacity": 40},
  "visit": {"id": 812, "plate": "51F12345", "display": "51F-123.45", "class": "car",
    "confidence": "high", "known": true, "vehicle": "Xe 07", "group": "Giao hàng",
    "state": "out", "inAt": "…", "inCamera": "Cổng trước", "outAt": "…",
    "outCamera": "Bãi", "minutes": 30, "match": 1, "note": "", "plateJpeg": "<base64>"},
  "status": {"inside": 4, "free": 36}
}
```

## Tệp sao lưu (`.vnvrbak`)

Tệp [age](https://age-encryption.org) (scrypt, mật khẩu ≥ 8 ký tự) chứa tar.gz, theo thứ tự: `manifest.json`, `core.db`, `secrets.json`, `pictures/` (tùy chọn).

- Tên: `vnvr-backup-<máy>-<YYYYMMDD-HHMMSS>.vnvrbak`.
- Có mật khẩu thiết bị và token thông báo; không có danh tính Hub (`hub/*`), video ghi hình, `audit/head`.
- Bản có schema mới hơn bị từ chối. Trước khi khôi phục, dữ liệu hiện tại được lưu vào `<dataDir>/backups/vnvr-before-restore-*` (giữ 3 bản).
- Lịch mặc định: hằng ngày 02:30, giữ 14 bản (tối đa 90), không kèm ảnh.

Sao lưu sổ công trình của thợ là định dạng khác: [handover.vi.md](handover.vi.md).
