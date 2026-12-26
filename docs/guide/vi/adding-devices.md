# Thêm thiết bị

Mở **Thêm thiết bị** từ trình thiết lập, từ trang trống, từ nút **+** trên danh sách thiết bị ở trang Trực tiếp, hoặc **Cài đặt › Thiết bị**. Có ba thẻ.

Thêm một **đầu ghi (NVR)** là có ngay mọi kênh của nó. Camera lẻ cũng thêm được theo cách tương tự.

## Quét mạng

VNVR tìm thiết bị trong các mạng máy tính này đang kết nối, trong khoảng 3 giây, theo nhiều cách: ONVIF, giao thức tìm thiết bị của Hikvision và Dahua, và thử các cổng quen thuộc với thiết bị không trả lời multicast. **Không gửi gì ra ngoài mạng của bạn.**

Mỗi thiết bị tìm thấy hiện model, hãng, địa chỉ IP, MAC và cách tìm thấy. Bấm **Chọn** để chuyển sang thẻ nhập tay với địa chỉ điền sẵn, rồi nhập mật khẩu.

- **Chưa kích hoạt**: thiết bị còn ở trạng thái xuất xưởng, chưa có mật khẩu. Đặt mật khẩu cho nó trước (qua trang web của thiết bị hoặc công cụ của hãng), rồi quét lại.
- **Đã thêm**: thiết bị đã có trong VNVR.
- Không thấy thiết bị: kiểm tra máy tính và thiết bị cùng mạng, hoặc thêm bằng tay.

## Nhập thủ công (IP hoặc RTSP)

| Ô | Ghi chú |
|---|---|
| **Loại** | **Tự nhận diện**, Hikvision, Dahua, ONVIF hoặc **Địa chỉ luồng RTSP** |
| **Địa chỉ IP hoặc tên máy** | ví dụ `192.168.1.64` |
| **Cổng** | để trống là cổng mặc định |
| **Tên đăng nhập**, **Mật khẩu** | tài khoản trên thiết bị (mặc định điền `admin`) |
| **Tên (không bắt buộc)** | tên hiện trong VNVR |

Với **Địa chỉ luồng RTSP**, dán địa chỉ `rtsp://…`. Nếu địa chỉ có sẵn tên đăng nhập và mật khẩu, VNVR tự tách chúng ra hai ô bên dưới để mật khẩu không nằm trong địa chỉ. Xem lại bản ghi trên đầu ghi hiện có với thiết bị Hikvision và Dahua; điều khiển PTZ với Hikvision, Dahua và ONVIF. Thiết bị chỉ có địa chỉ RTSP thì xem trực tiếp được, và vẫn ghi được trên máy này.

**Về bảo mật:** VNVR nói chuyện thẳng với thiết bị trong mạng nội bộ. Video không ra internet, thiết bị không cần mở cổng hay bật P2P.

## Camera EZVIZ

Camera EZVIZ **thường tắt sẵn dịch vụ trong mạng nội bộ**, nên phải bật RTSP một lần trước khi thêm vào VNVR.

### 1. Bật RTSP trên camera

- Mở app EZVIZ (hoặc phần mềm EZVIZ Studio trên máy tính), vào phần cài đặt dịch vụ nội bộ của camera (thường có tên **LAN Live View** › **Local Service Settings**) và bật **RTSP**. Tên và vị trí mục này có thể khác theo mẫu và phiên bản app.
- Tắt **mã hóa video** cho camera.
- Tìm **mã xác minh** (verification code) 6 chữ cái trên nhãn camera. Đây là mật khẩu, không phải mật khẩu tài khoản EZVIZ.

### 2. Chọn camera trong kết quả quét

Camera có mã mẫu bắt đầu bằng `CS-` được nhận là **EZVIZ**. Bấm **Chọn**.

### 3. Nhập mã xác minh

VNVR điền sẵn hãng, loại **Địa chỉ luồng RTSP** và địa chỉ dạng `rtsp://<địa chỉ camera>:554/Streaming/Channels/101`. Tên đăng nhập là `admin`, mật khẩu là mã xác minh. Bấm **Thêm thiết bị**.

Nếu nhập tay mà không quét: chọn **Hãng** là EZVIZ rồi thay địa chỉ camera vào địa chỉ luồng.

Thêm bằng RTSP thì xem trực tiếp được và ghi được trên máy này, nhưng không điều khiển xoay camera. Một số mẫu có ONVIF: đổi **Loại** sang ONVIF nếu EZVIZ công bố mẫu của bạn [có hỗ trợ](https://support.ezviz.com/faq/article/Whether-EZVIZ-devices-support-ONVIF-protocol).

### Khi không thêm được

| VNVR báo | Cách xử lý |
|---|---|
| Không kết nối được camera | Kiểm tra RTSP đã bật chưa (một số người dùng cho biết nó tự tắt lại sau khi cập nhật firmware), địa chỉ camera, và máy tính có cùng mạng. |
| Sai tên đăng nhập hoặc mật khẩu | Dùng tên `admin` và mã xác minh. Nếu bạn đã đổi mật khẩu mã hóa trong app EZVIZ, thử mật khẩu mới đó. |
| Camera không có luồng video ở đường dẫn này | Mẫu của bạn dùng đường dẫn khác. Xem tài liệu của mẫu camera, rồi sửa phần sau `:554/`. |

## Qua cloud của hãng (số serial)

Dùng khi đầu ghi **không ở trong mạng này** nhưng đang bật **P2P của hãng**, tức là bạn vẫn xem được nó qua ứng dụng điện thoại của hãng. Hiện có **Dahua / KBVision qua P2P, bằng số serial**.

Nhập **Số serial** (trên nhãn thiết bị, hoặc trong menu của nó ở mục thông tin hệ thống), **Tên đăng nhập** và **Mật khẩu**.

**Về bảo mật:** thiết bị đã bật P2P thì luôn giữ kết nối tới máy chủ của hãng và có thể được tiếp cận từ internet bằng số serial và mật khẩu. VNVR dùng chính kết nối đó: máy chủ của hãng chỉ giúp hai bên tìm nhau, còn video đi thẳng từ thiết bị tới máy tính này. Đây là lựa chọn của bạn; VNVR không ép tắt. Nếu muốn thiết bị không ra internet, hãy tắt P2P trên thiết bị và dùng [Hub của VNVR](hub.md) để xem từ xa.

## Mật khẩu được lưu ở đâu

Ở mọi cách, mật khẩu thiết bị được dịch vụ VNVR mã hóa và lưu **trên máy tính này** (DPAPI trên Windows, Keychain trên macOS). Mật khẩu không được gửi tới VNVR hay ai khác, kể cả khi dùng Hub hay cloud của hãng.

## Quản lý thiết bị

**Cài đặt › Thiết bị** liệt kê các thiết bị của máy này:

- **Làm mới**: đọc lại danh sách kênh và thông tin thiết bị.
- **Gỡ**: camera của thiết bị rời khỏi màn hình giám sát. Có thể thêm lại sau.

Thiết bị của một Hub khác (khi máy này là máy khách) hiện với nhãn "Qua …" và không quản lý ở đây (xem [Hub](hub.md)).
