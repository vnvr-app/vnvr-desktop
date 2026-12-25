**English** · [Tiếng Việt](ai-detectors.vi.md)

# AI detectors

One detector is active per computer: `builtin` (YOLOX, `models/manifest.json`), a model `pack` or an `http` plugin. Code: `core/internal/ai/detector`.

## Classes

`classes` maps detector labels to VNVR classes. `person` creates `person` events; `bicycle`, `car`, `motorcycle`, `bus`, `truck` create `vehicle` events; any other name (`[a-z0-9_-]`, ≤ 32) creates an `other` event with that name. Unmapped labels are ignored. Without `classes`, the COCO names are used.

## Model pack

A folder with `vnvr-model.json` (≤ 1 MiB) and the ONNX file:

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

| Field | Required | Value |
|---|---|---|
| `schema` | yes | `1` |
| `id` | yes | `[a-z0-9-]{1,40}`, not `builtin` |
| `name` / `version` | yes | ≤ 80 / ≤ 40 characters |
| `license` / `source` | no | ≤ 100 / ≤ 500 characters |
| `file` | yes | file name in the folder, ≤ 500 MB |
| `sha256` | no | 64 hex digits, checked when added |
| `format` | yes | `yolox` (raw grid `[1,N,5+C]`), `yolov5` (decoded `[1,N,5+C]`), `yolov8` (`[1,4+C,N]`, also YOLO11) |
| `input.width`, `height` | yes | 32–1280, divisible by 32 |
| `input.color` | no | `rgb` (default), `bgr` |
| `input.scale` | no | `255` (default, values 0–1), `1` (keep 0–255) |
| `input.letterbox` | no | `center` (default), `topleft` |
| `input.pad` | no | 0–255, default 114 |
| `labels` | yes | 1–2000 names in output order |
| `classes` | no | see above |
| `threshold` | no | 0.05–0.95, default 0.35 |

## HTTP plugin (DeepStack / CodeProject.AI compatible)

```json
{ "id": "lab-gpu", "name": "GPU box", "url": "http://192.168.1.50:32168/v1/vision/detection",
  "classes": { "person": "person" }, "minConfidence": 0.4, "timeoutMs": 2000 }
```

Request per analysed frame: `POST <url>`, `multipart/form-data` with `image` (JPEG, long side ≤ 1280) and `min_confidence`.

```json
{ "success": true, "predictions": [ { "label": "person", "confidence": 0.91, "x_min": 10, "y_min": 20, "x_max": 110, "y_max": 220 } ] }
```

- `minConfidence` 0.05–0.95 (default 0.4); `timeoutMs` 200–10000 (default 2000); response ≤ 1 MiB.
- The address must be loopback or private; redirects are not followed.
- Frames are dropped, not queued, when the plugin is slow.

## `vnvr-ai` flags

| Flag | Meaning |
|---|---|
| `-detector <file.json>` | `{"type":"pack","dir":"…"}` or `{"type":"http", …}` |
| `-check-pack <dir>`, `-check-http <file.json>` | test, print one JSON line `{"ok":…}`, exit 0 on success |

## RPC (this computer only)

| Method | Params → result |
|---|---|
| `ai.status` | → `AIStatus` (also a notification) |
| `ai.settings.setMany` | `{items: [{deviceId, channel, enabled}]}` (≤ 256) |
| `ai.detectors.list` | → `{active, detectors}` |
| `ai.detectors.addPack` | `{path}` → `AIDetector`; the folder is copied to `<dataDir>/ai/packs/<id>/` |
| `ai.detectors.addHttp` | `{name, url, classes?, minConfidence?, timeoutMs?}` → `AIDetector` |
| `ai.detectors.test` | `{id}` → `{ok, ms?, error?}` |
| `ai.detectors.select` / `remove` | `{id}` |
| `ai.files.remove` | delete downloaded AI files (all channels off) |

```ts
type AIState = 'off' | 'missing' | 'downloading' | 'starting' | 'running' | 'failed' | 'paused';
interface AIDetector { id: string; kind: 'builtin' | 'pack' | 'http'; name: string; version?: string;
  license?: string; source?: string; url?: string; classes: string[]; bytes?: number; error?: string }
```

The licence of an added model is the responsibility of whoever adds it.
