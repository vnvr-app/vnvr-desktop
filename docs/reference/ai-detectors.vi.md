[English](ai-detectors.md) · **Tiếng Việt**

# Bộ phát hiện AI

Mỗi máy dùng một bộ phát hiện: `builtin` (YOLOX, `models/manifest.json`), gói model `pack` hoặc plugin `http`. Mã nguồn: `core/internal/ai/detector`.

## Lớp

`classes` ánh xạ nhãn của bộ phát hiện sang lớp VNVR. `person` tạo sự kiện `person`; `bicycle`, `car`, `motorcycle`, `bus`, `truck` tạo `vehicle`; tên khác (`[a-z0-9_-]`, ≤ 32) tạo sự kiện `other` mang tên đó. Nhãn không ánh xạ bị bỏ qua. Không có `classes` thì dùng tên COCO.

## Gói model

Thư mục gồm `vnvr-model.json` (≤ 1 MiB) và tệp ONNX:

```json
{
  "schema": 1, "id": "helmet-yolov8n", "name": "Helmet detector", "version": "1.0.0",
  "license": "AGPL-3.0", "source": "https://example.org/helmet",
  "file": "model.onnx", "sha256": "…", "format": "yolov8",
  "input": { "width": 640, "height": 640, "color": "rgb", "scale": 255, "letterbox": "center", "pad": 114 },
  "labels": ["person", "helmet", "no-helmet"],
  "classes": { "person": "person", "no-helmet": "no-helmet" },
  "threshold": 0.35
}
```

| Trường | Bắt buộc | Giá trị |
|---|---|---|
| `schema` | có | `1` |
| `id` | có | `[a-z0-9-]{1,40}`, không phải `builtin` |
| `name` / `version` | có | ≤ 80 / ≤ 40 ký tự |
| `license` / `source` | không | ≤ 100 / ≤ 500 ký tự |
| `file` | có | tên tệp trong thư mục, ≤ 500 MB |
| `sha256` | không | 64 chữ số hex, kiểm khi thêm |
| `format` | có | `yolox` (lưới thô `[1,N,5+C]`), `yolov5` (đã giải mã `[1,N,5+C]`), `yolov8` (`[1,4+C,N]`, cả YOLO11) |
| `input.width`, `height` | có | 32–1280, chia hết cho 32 |
| `input.color` | không | `rgb` (mặc định), `bgr` |
| `input.scale` | không | `255` (mặc định, giá trị 0–1), `1` (giữ 0–255) |
| `input.letterbox` | không | `center` (mặc định), `topleft` |
| `input.pad` | không | 0–255, mặc định 114 |
| `labels` | có | 1–2000 tên, đúng thứ tự đầu ra |
| `classes` | không | xem trên |
| `threshold` | không | 0.05–0.95, mặc định 0.35 |

## Plugin HTTP (tương thích DeepStack / CodeProject.AI)

```json
{ "id": "lab-gpu", "name": "GPU box", "url": "http://192.168.1.50:32168/v1/vision/detection",
  "classes": { "person": "person" }, "minConfidence": 0.4, "timeoutMs": 2000 }
```

Mỗi khung: `POST <url>`, `multipart/form-data` gồm `image` (JPEG, cạnh dài ≤ 1280) và `min_confidence`.

```json
{ "success": true, "predictions": [ { "label": "person", "confidence": 0.91, "x_min": 10, "y_min": 20, "x_max": 110, "y_max": 220 } ] }
```

- `minConfidence` 0.05–0.95 (mặc định 0.4); `timeoutMs` 200–10000 (mặc định 2000); phản hồi ≤ 1 MiB.
- Địa chỉ phải là loopback hoặc private; không theo chuyển hướng.
- Plugin chậm thì bỏ khung, không xếp hàng.

## Cờ của `vnvr-ai`

| Cờ | Nghĩa |
|---|---|
| `-detector <tệp.json>` | `{"type":"pack","dir":"…"}` hoặc `{"type":"http", …}` |
| `-check-pack <thư mục>`, `-check-http <tệp.json>` | kiểm tra, in một dòng JSON `{"ok":…}`, mã thoát 0 khi đạt |

## RPC (chỉ trên máy này)

| Phương thức | Tham số → kết quả |
|---|---|
| `ai.status` | → `AIStatus` (cũng là thông báo) |
| `ai.settings.setMany` | `{items: [{deviceId, channel, enabled}]}` (≤ 256) |
| `ai.detectors.list` | → `{active, detectors}` |
| `ai.detectors.addPack` | `{path}` → `AIDetector`; chép vào `<dataDir>/ai/packs/<id>/` |
| `ai.detectors.addHttp` | `{name, url, classes?, minConfidence?, timeoutMs?}` → `AIDetector` |
| `ai.detectors.test` | `{id}` → `{ok, ms?, error?}` |
| `ai.detectors.select` / `remove` | `{id}` |
| `ai.files.remove` | xóa tệp AI đã tải (mọi kênh tắt) |

```ts
type AIState = 'off' | 'missing' | 'downloading' | 'starting' | 'running' | 'failed' | 'paused';
interface AIDetector { id: string; kind: 'builtin' | 'pack' | 'http'; name: string; version?: string;
  license?: string; source?: string; url?: string; classes: string[]; bytes?: number; error?: string }
```

Người thêm model chịu trách nhiệm về giấy phép của model đó.
