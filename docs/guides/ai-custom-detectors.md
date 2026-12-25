# Dùng model hoặc plugin AI của riêng bạn

VNVR có sẵn model YOLOX nhận diện người và xe. Muốn nhận diện thứ khác (mũ bảo hiểm, lửa, khói, thú nuôi…) hoặc chạy AI trên máy khác có GPU, bạn thêm một **gói model** hoặc một **plugin**. Đặc tả đầy đủ: [reference/ai-detectors.vi.md](../reference/ai-detectors.vi.md).

## 1. Gói model (ONNX)

Một thư mục gồm hai file:

```
helmet/
  model.onnx
  vnvr-model.json
```

### Xuất model ra ONNX

YOLOv8 / YOLO11 (thư viện `ultralytics`, giấy phép AGPL-3.0):

```bash
yolo export model=best.pt format=onnx imgsz=640 opset=17
```

YOLOX: dùng `tools/export_onnx.py` của dự án YOLOX (giấy phép Apache-2.0).

YOLOv5: `python export.py --weights best.pt --include onnx --imgsz 640`.

Không bật NMS trong model (`nms=False`, mặc định): VNVR tự làm NMS.

### Viết `vnvr-model.json`

```json
{
  "schema": 1,
  "id": "helmet",
  "name": "Mũ bảo hiểm",
  "version": "1.0.0",
  "license": "AGPL-3.0",
  "source": "https://github.com/ban/helmet",
  "file": "model.onnx",
  "format": "yolov8",
  "input": { "width": 640, "height": 640 },
  "labels": ["person", "helmet", "no-helmet"],
  "classes": { "person": "person", "no-helmet": "no-helmet" },
  "threshold": 0.4
}
```

- `labels`: tên lớp **đúng thứ tự** lúc train (file `data.yaml`, mục `names`).
- `classes`: lớp nào thành sự kiện. `person` là người; `car`, `motorcycle`, `bus`, `truck`, `bicycle` là xe; tên khác (như `no-helmet`) thành sự kiện "Khác" mang tên đó. Lớp không có ở đây bị bỏ qua: ví dụ trên chỉ báo người và người **không** đội mũ.
- `format`: `yolov8` cho YOLOv8/YOLO11, `yolov5` cho YOLOv5, `yolox` cho YOLOX. Với YOLOX thêm `"input": {"width": 416, "height": 416, "scale": 1, "letterbox": "topleft", "color": "bgr"}` (theo bản xuất chính thức).
- `sha256` (tùy chọn): mã băm của `model.onnx`, để chắc file không bị đổi.

### Thêm vào VNVR

Trang **AI** → **Model & plugin** → **Thêm gói model**, kéo thả thư mục vào (hoặc dán đường dẫn). VNVR chạy thử model một lần; đạt thì gói được chép vào thư mục dữ liệu, bấm **Dùng** để chạy nó cho các camera đã bật AI.

## 2. Plugin HTTP

Một dịch vụ AI chạy ở máy này hoặc máy khác **trong mạng LAN**, có API tương thích DeepStack / CodeProject.AI:

```
POST /v1/vision/detection   (multipart: image=<JPEG>, min_confidence=0.4)
→ {"success": true, "predictions": [{"label": "person", "confidence": 0.9,
    "x_min": 10, "y_min": 20, "x_max": 110, "y_max": 220}]}
```

Cách nhanh nhất là cài CodeProject.AI Server (nguồn mở) trên một máy có GPU, rồi ở VNVR: **Thêm plugin**, nhập địa chỉ ví dụ `http://192.168.1.50:32168/v1/vision/detection`, bấm **Thử** rồi **Lưu**.

Bạn cũng có thể tự viết dịch vụ của mình bằng bất kỳ ngôn ngữ nào, miễn trả đúng định dạng trên.

Giới hạn:
- Chỉ địa chỉ trong LAN hoặc chính máy này; VNVR không gửi hình ra internet.
- Mỗi khung chờ tối đa `timeoutMs` (mặc định 2 giây). Plugin chậm thì VNVR bỏ bớt khung, không xếp hàng.

## 3. Lưu ý

- Mỗi lúc chỉ một bộ phát hiện chạy cho cả máy.
- Model lớn chạy chậm hơn: trang AI hiện số khung/giây và thời gian xử lý của từng camera để bạn so.
- Giấy phép của model là trách nhiệm của người dùng. VNVR hiện giấy phép gói khai báo.
