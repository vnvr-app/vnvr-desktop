# Bộ đo biển số (A3)

Các script đo nhận diện biển số. Cần Python 3 với `numpy`, `Pillow`, `onnxruntime`; model lấy bằng `go -C scripts/fetch-ai run . -models-only` (thêm `cct_xs_v2_global.onnx`, `en_PP-OCRv3_rec_infer.onnx` nếu muốn so lại đủ các phương án).

| Script | Việc |
|---|---|
| `bench1.py <models> <video> <out> [fps]` | Khung hình → xe (YOLOX) → biển (hai detector) → ảnh biển + `crops.jsonl` |
| `group.py` | Gộp ảnh biển của cùng một xe theo IoU, in tờ gán nhãn `label_XX.jpg` |
| `bench2.py <models> <crops> [none\|autocontrast]` | Đọc mọi ảnh biển bằng các phương án OCR, ghi `reads-<prep>.jsonl` |
| `score.py <crops> <labels.txt> <reads…>` | Chấm từng phương án theo nhãn tay |
| `tracksheet.py <dir chạy Go> <out> [labels.json]` | Tờ kiểm tra theo track từ `vnvr-ai -file … -plates -plates-out <dir>` |
| `scorego.py <dir chạy Go>…` | Chấm kết quả của pipeline Go theo `labels.json` (track → biển, `?` người không đọc được, `x` không phải biển) |

Bộ đo cho detector YOLOX-Nano nằm trong repo `vnvr-models` (`bench/`).
