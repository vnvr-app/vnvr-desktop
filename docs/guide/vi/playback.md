# Xem lại và clip

Trang **Xem lại** phát lại bản ghi theo từng ngày, trên thanh thời gian 24 giờ.

## Chọn camera và ngày

- Bên trái là danh sách camera theo thiết bị. Bấm một camera để xem lại nó.
- **Tất cả** bên cạnh tên đầu ghi: xem lại cùng lúc mọi camera đang trực tuyến của đầu ghi đó, trên một lưới. Bấm một ô để chọn nó (thanh thời gian và nút điều khiển áp dụng cho ô đó), bấm đúp để xem riêng; **Về xem cả nhóm** để trở về lưới.
- Chọn ngày ở góc trên phải: mũi tên ngày trước / ngày sau, hoặc bấm vào ngày để chọn trong lịch.

Xem lại bản ghi trên đầu ghi hiện có với thiết bị Hikvision và Dahua. Thiết bị khác hiện dòng "Thiết bị này chưa hỗ trợ xem lại."

## Nguồn bản ghi

Nếu máy này cũng ghi hình (xem [Ghi hình](recording.md)), thanh công cụ có thêm lựa chọn **Nguồn bản ghi**: **Đầu ghi** (bản ghi trên đầu ghi) hoặc **Máy này** (bản ghi trên máy tính này). Với nguồn đầu ghi, chọn **HD** (luồng chính) hoặc **SD** (luồng phụ, nhẹ hơn).

### Xem bản ghi của máy tính khác qua Hub

Khi máy này xem camera qua [Hub](hub.md), nút **Đầu ghi / Máy này** cũng có. Ở đây, **Máy này** là máy tính đang chạy Hub: bản ghi được đọc từ ổ cứng hoặc NAS của máy đó.

- Không cần dựng server, mở port hay dùng tunnel: bản ghi đi qua chính kết nối của Hub.
- Đổi nguồn thì video vẫn ở đúng thời điểm đang xem, nếu nguồn kia có bản ghi lúc đó.
- Phát hết một đoạn, VNVR tự chuyển sang bản ghi kế tiếp trong ngày.
- Camera đang mất kết nối vẫn xem lại được từ máy tính.

Nút này chỉ hiện khi máy chạy Hub đã cập nhật VNVR bản có tính năng này, và bạn được cấp quyền **xem lại**. Trên điện thoại, nút có tên **Đầu ghi / Máy tính**; hãy cập nhật cả app điện thoại.

## Thanh thời gian

- Các đoạn màu là khoảng có bản ghi; đoạn ghi theo sự kiện và dấu sự kiện được tô khác.
- **Bấm** vào thanh thời gian để phát từ thời điểm đó.
- **Giữ Ctrl (Mac: ⌘) và cuộn chuột** để phóng to/thu nhỏ, **kéo** để di chuyển khi đã phóng to; nút **Cả ngày** để xem lại cả 24 giờ.
- Nút lùi / tới 30 giây, phát / tạm dừng.
- **Tốc độ** 1×, 2×, 4×, 8×. Một số đầu ghi chưa phát nhanh được; khi đó các nút tốc độ bị tắt kèm lời giải thích.

### Phím tắt

Bấm vào thanh thời gian trước, rồi:

| Phím | Tác dụng |
|---|---|
| Dấu cách | Tạm dừng hoặc phát |
| ← / → | Lùi hoặc tới 1 phút |
| Shift+← / Shift+→ | Lùi hoặc tới 1 giờ |
| + / − | Phóng to và thu nhỏ thanh thời gian |

## Lưu clip và ảnh

- **Ghi từ đây** (nút tròn đỏ): bắt đầu lưu clip MP4 từ chỗ đang phát; bấm lần nữa để dừng. Với nguồn **Máy này** thì không cần, vì đoạn đó đã được ghi trên máy.
- **Chụp ảnh**: lưu khung hình đang phát.

Clip và ảnh vào cùng thư mục với clip từ hình trực tiếp (xem [Xem trực tiếp](live-view.md#màn-hình-một-camera)). Clip H.265 được gắn nhãn để trình phát của macOS (QuickTime) cũng mở được; dữ liệu hình không bị chuyển mã.

## Từ trang Sự kiện

Bấm **Phát** trên một sự kiện ở trang **Sự kiện**: trang Xem lại mở đúng camera, đúng thời điểm của sự kiện.
