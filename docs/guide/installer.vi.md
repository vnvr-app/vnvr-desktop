[English](installer.md) · **Tiếng Việt**

# Hướng dẫn cho thợ lắp đặt

Dành cho người lắp camera và cài VNVR cho khách (cửa hàng, nhà xưởng, gia đình). Bật **Cài đặt › Thiết lập máy cho khách** để có các công cụ dưới đây; tắt đi khi xong việc.

## 1. Bật thiết lập máy cho khách

1. Mở **Cài đặt › Thiết lập máy cho khách**, bật **Tôi lắp đặt cho người khác**.
2. Nhập **tên bạn hoặc công ty**. Tên này hiện cho khách khi bàn giao và nằm trong nhật ký kiểm tra.

Mọi thiết bị ghép với Hub trong lúc đang bật (ví dụ laptop hay điện thoại của bạn) được đánh dấu **Thợ lắp đặt**, để lúc bàn giao VNVR biết phải gỡ thiết bị nào.

## 2. Thêm nhiều thiết bị cùng lúc

1. Ở **Tài khoản dùng chung**, nhập tên đăng nhập và mật khẩu bạn đã đặt cho các đầu ghi/camera, bấm **Dùng tài khoản này**. Mật khẩu chỉ nằm trong bộ nhớ của dịch vụ VNVR, không ghi ra đĩa; tắt thiết lập máy cho khách (hoặc khởi động lại máy) là mất.
2. Ở **Thêm nhiều thiết bị**, bấm **Quét mạng**. Thiết bị đã thêm không hiện lại; thiết bị **Chưa kích hoạt** cần đặt mật khẩu bằng công cụ của hãng trước.
3. Chọn thiết bị, đặt **Mẫu đặt tên** nếu muốn: `Cam {n}` → Cam 1, Cam 2…; `Cam {nn}` → Cam 01, Cam 02…; `{host}` là địa chỉ IP. Để trống thì giữ tên của thiết bị.
4. Bấm **Thêm N thiết bị**. Mỗi thiết bị hiện kết quả riêng: Đã thêm, Đã có, hoặc Lỗi kèm lý do (sai mật khẩu, khóa tài khoản, không kết nối được). Mỗi thiết bị được lưu mật khẩu riêng trong kho bí mật của máy, như khi thêm từng cái.

Muốn đổi tên, địa chỉ, đường dẫn RTSP hay mật khẩu một thiết bị sau đó: bấm biểu tượng Quản lý (bánh răng) cạnh thiết bị trong danh sách bên trái của Trực tiếp, nút bút chì trên ô camera, hoặc Cài đặt > Thiết bị > Sửa.

## 3. Kiểm tra công trình trước khi về

Ở **Danh sách kiểm tra công trình**, bấm **Chạy kiểm tra**. Với mỗi thiết bị:

- **Kênh trực tuyến**: bao nhiêu kênh có hình, kênh nào mất tín hiệu.
- **Ghi hình**: số kênh đang ghi trên máy này, và đầu ghi có bản ghi trong 1 giờ qua ở bao nhiêu kênh.
- **Đồng hồ**: so giờ trên thiết bị với giờ máy tính. Lệch quá 60 giây thì có nút **Đồng bộ giờ**. VNVR **không tự đặt giờ**; chỉ đặt khi bạn bấm. Nên kiểm tra máy tính đã đúng giờ và múi giờ trước.
- **Truy cập từ xa**: máy này đã là Hub chưa, Relay đã kết nối chưa.
- **Bảo mật**: chạy kiểm tra bảo mật cho từng thiết bị trước khi bàn giao.

Mục nào chưa đạt hiện **Cần kiểm tra**.

## 4. Bàn giao cho chủ

Cần máy này đang là **Hub** (mục Hub ở cột trái › Bật Hub) và máy của khách cùng mạng LAN lúc bàn giao.

1. Ở **Bàn giao cho chủ**, bấm **Bắt đầu bàn giao**.
2. Chọn **Quyền của bạn sau bàn giao**: Không, 7, 30 hoặc 90 ngày. Đây chỉ là đề nghị: khách quyết định.
3. Bấm **Tạo mã bàn giao**. Màn hình hiện liên kết và mã QR (hết hạn sau 5 phút, dùng một lần).
4. Trên máy khách: mở VNVR › **Hub › Kết nối Hub khác**, dán liên kết. Máy khách hiện tên bạn, mã 6 số, và ô **Cho thợ lắp đặt giữ quyền bảo trì N ngày** (mặc định không chọn).
5. Trên Hub, so mã 6 số với máy khách và bấm **Mã khớp, bàn giao**.

Kết quả:

- Máy khách thành **chủ** của Hub.
- Thiết bị của bạn (ghép khi thiết lập máy cho khách) và mọi máy chủ cũ: nếu khách cho phép, thành **người vận hành** có hạn (xem, xem lại, PTZ; không quản trị) và tự mất quyền khi hết hạn; nếu không, bị gỡ ngay.
- Thiết bị người xem/người vận hành bình thường (ví dụ máy bảo vệ) giữ nguyên.
- Khách gỡ quyền bảo trì của bạn bất cứ lúc nào: trên máy họ, **Hub › Kết nối Hub khác › Ai được dùng…** › **Thu hồi**.

Sau đó tắt thiết lập máy cho khách: mật khẩu dùng chung bị xóa khỏi bộ nhớ.

## 5. Nhật ký kiểm tra

**Cài đặt › Nhật ký kiểm tra** ghi ai làm gì, lúc nào: thêm/gỡ/sửa thiết bị, đổi mật khẩu thiết bị, đổi cài đặt ghi hình, ghép/thu hồi/bàn giao, phiên xem từ xa, PTZ từ xa, xuất clip/ảnh. **Không bao giờ ghi mật khẩu.**

- Lọc theo thời gian, loại việc, người làm (máy này, dịch vụ VNVR, hoặc từng thiết bị đã ghép).
- **Kiểm tra toàn vẹn**: mỗi mục chứa mã băm của mục trước, sửa hay xóa một mục trong cơ sở dữ liệu sẽ bị phát hiện.
- **Xuất CSV** vào `Documents/VNVR` để gửi khách hoặc lưu hồ sơ.
- **Giữ nhật ký**: mặc định 1 năm.

Nhật ký nằm trên từng máy: nhật ký của Hub ghi việc làm trên Hub và việc thiết bị từ xa làm qua Hub.

## 6. Trang Thợ lắp đặt

Mục **Thợ lắp đặt** ở cột trái quản lý khách hàng và công trình (thiết bị, sơ đồ mặt bằng, kiểm tra, hồ sơ, bàn giao), có công cụ hiện trường, công cụ tính ổ đĩa và PoE, thay đổi hàng loạt, bảng giá, báo giá và biên bản nghiệm thu có chữ ký xuất PDF, cùng sao lưu và khôi phục sổ công trình.
