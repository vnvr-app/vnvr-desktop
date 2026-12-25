# Bắt đầu

## Cài đặt

**Windows 10/11 (64-bit).** Chạy bộ cài `.exe`. Bộ cài cài cho cả máy (vào `Program Files\VNVR`, cần quyền quản trị) và đăng ký dịch vụ `vnvr-core`: dịch vụ tự chạy khi Windows khởi động, kể cả trước khi bạn đăng nhập. Dịch vụ gắn với tài khoản Windows đã cài, nên hãy cài từ chính tài khoản bạn dùng hằng ngày (xem [Khắc phục sự cố](troubleshooting.md#quyền-và-tài-khoản-trên-windows)).

**macOS (Apple Silicon và Intel).** Mở file `.dmg` và kéo VNVR vào thư mục Applications. Trên macOS không có dịch vụ riêng: khi mở, ứng dụng tự chạy dịch vụ VNVR và dừng nó khi bạn thoát (trừ khi đang ghi hình, xem [Ghi hình](recording.md)).

Bản chưa được ký số có thể khiến Windows SmartScreen hoặc macOS Gatekeeper cảnh báo khi mở lần đầu.

Dữ liệu của VNVR (danh sách thiết bị, cài đặt, nhật ký):

| | Thư mục dữ liệu | Nhật ký dịch vụ |
|---|---|---|
| Windows | `%LOCALAPPDATA%\VNVR` | `%LOCALAPPDATA%\VNVR\logs\core.log` |
| macOS | `~/Library/Application Support/VNVR` | `~/Library/Application Support/VNVR/logs/core.log` |

Mật khẩu thiết bị không nằm trong các file này: dịch vụ lưu chúng đã mã hóa bằng kho bí mật của hệ điều hành (DPAPI trên Windows, Keychain trên macOS).

## Thiết lập lần đầu

Lần đầu mở VNVR, khi chưa có thiết bị nào, một trình thiết lập ngắn hiện ra. Mỗi bước đều có thể bỏ qua (**Bỏ qua thiết lập** hoặc phím Esc); không có gì tự bật.

1. **Ngôn ngữ và giao diện.** Tiếng Việt hoặc English; giao diện Tối, Sáng hoặc theo hệ thống.
2. **Thêm camera của bạn.** Ba cách, giống hộp thoại **Thêm thiết bị** (xem [Thêm thiết bị](adding-devices.md)):
   - **Tìm camera của tôi**: quét mạng và hiện các thiết bị tìm thấy.
   - **Thêm bằng IP hoặc RTSP**: nhập địa chỉ, hoặc dán địa chỉ luồng RTSP.
   - **Thêm qua cloud của hãng (số serial)**: cho đầu ghi ở nơi khác đang bật P2P của hãng.

   Thêm xong, trình thiết lập cho biết đã thêm bao nhiêu thiết bị và camera. Bạn có thể thêm nhiều lần, hoặc chọn **Thêm thiết bị sau**.
3. **Bạn dùng máy tính này thế nào?** Lựa chọn này chỉ quyết định VNVR đưa bạn tới đâu sau khi xong:
   - **Chỉ xem**: xem trực tiếp và xem lại bản ghi trên đầu ghi. Máy không ghi gì và vẫn ngủ bình thường.
   - **Ghi cả trên máy tính này**: mở **Cài đặt › Ghi hình**. Ghi hình vẫn **tắt** cho tới khi bạn tự bật công tắc (xem [Ghi hình](recording.md)).
   - **Làm Hub luôn**: mở trang **Hub** để bật truy cập từ xa (xem [Hub](hub.md)).

Trình thiết lập chỉ tự hiện một lần. Mở lại bất cứ lúc nào ở **Trợ giúp › Chạy lại thiết lập**.

## Các trang chính

Thanh bên trái có các trang:

- **Trang chủ**: mọi đầu ghi và camera, kèm hình mới nhất của từng kênh. Bấm một kênh để mở trên màn hình giám sát.
- **Trực tiếp**: màn hình giám sát nhiều camera (xem [Xem trực tiếp](live-view.md)).
- **Xem lại**: bản ghi của đầu ghi, và của máy này nếu có ghi (xem [Xem lại](playback.md)).
- **Sự kiện**: chuyển động, người, xe… theo ngày (xem [Sự kiện và AI](events-and-ai.md)).
- **AI**: nội dung đang phân tích, tìm kiếm và cảnh báo. Bật nhận diện cho từng camera (xem [Sự kiện và AI](events-and-ai.md)).
- **Hub**: truy cập từ xa (xem [Hub](hub.md)).
- **Trợ giúp** và **Cài đặt** ở dưới cùng.

Khi chưa có thiết bị, các trang Trang chủ, Trực tiếp, Xem lại và Sự kiện hiện ba nút thêm thiết bị thay vì trang trống.

Thanh trên cùng cho biết vai trò của máy (**Độc lập**, **Hub** hoặc **Máy khách**), số máy đang xem từ xa khi là Hub, nhãn **Đang ghi** / **Tạm dừng ghi** khi máy đang ghi hình, và các nút giao diện, ngôn ngữ.

## Trợ giúp

Bấm **Trợ giúp** ở thanh bên trái:

- **Mở hướng dẫn sử dụng**: mở trang này trong trình duyệt.
- **Chạy lại thiết lập**.
- **Sao chép thông tin chẩn đoán**: phiên bản ứng dụng và dịch vụ, hệ điều hành, ngôn ngữ, số thiết bị và kênh, loại kết nối, vai trò của máy, chế độ relay, số thiết bị đã ghép theo quyền, trạng thái ghi trên máy. **Không** có địa chỉ IP, số serial, tên hay mật khẩu. Nội dung hiện sẵn trong hộp thoại để bạn xem trước.
- **Báo lỗi**: mở trang tạo issue mới trên GitHub với thông tin chẩn đoán điền sẵn. Không có gì được gửi cho tới khi bạn tự bấm gửi trên GitHub (cần tài khoản GitHub).
- Danh sách phím tắt (xem [Xem trực tiếp](live-view.md#phím-tắt)).
