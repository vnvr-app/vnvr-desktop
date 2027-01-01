# Sao lưu và khôi phục

Bản có ảnh minh hoạ: <https://vnvr.app/vi/guides/backup>

VNVR tạo định kỳ một **bản sao lưu đã mã hóa** gồm cài đặt, camera, mật khẩu đăng nhập thiết bị, cảnh báo, sổ xe và nhật ký kiểm toán. Khi hỏng máy hoặc chuyển sang máy mới, bạn khôi phục từ file đó thay vì thiết lập lại từ đầu.

Trang **Cài đặt › Sao lưu** có hai loại sao lưu tách riêng, bật loại nào thì cài đặt của loại đó mới hiện ra.

1. **Sao lưu cấu hình**: cài đặt, camera, tài khoản đăng nhập thiết bị. Không có video. Trang này hướng dẫn phần đó.
2. **Sao lưu bản ghi**: video cảnh báo, sự cố, sự kiện và bản ghi hằng ngày. Xem [Sao lưu bản ghi lên kho lưu trữ của bạn](recording-backup.md).
3. **Khôi phục và xem lại**: lấy lại cấu hình, hoặc xem bản ghi đã tải lên.

Ghép nối với điện thoại và Hub không nằm trong bản sao lưu: trên máy mới bạn ghép nối lại.

## Bật sao lưu cấu hình

Gạt công tắc **Sao lưu cấu hình**, làm ba bước rồi bấm nút bật. Trước khi bấm nút đó, nhãn **Chưa bật** cho biết VNVR chưa sao lưu gì.

1. **Nơi lưu bản sao lưu**: chọn một thư mục trên máy (thư mục của Google Drive, OneDrive, iCloud Drive nếu có cài, ổ USB, thư mục chia sẻ trên NAS), hoặc kết nối tài khoản của bạn ở ngay bên dưới, hoặc cả hai. Chỉ muốn tải lên tài khoản thì chọn **Không dùng thư mục** sau khi đã kết nối.
2. **Mật khẩu sao lưu**: ít nhất 8 ký tự.
3. **Lịch sao lưu**: tần suất, giờ chạy, số bản giữ lại. Máy tắt vào giờ đó thì VNVR sao lưu khi máy bật lại.
4. Bấm **Bật sao lưu cấu hình**, đọc hộp xác nhận rồi bấm **Bật**.

Khi đang bật, sửa gì cũng cần bấm **Lưu thay đổi**.

> **Ghi mật khẩu sao lưu ra giấy và cất riêng.** Mất mật khẩu thì không ai mở được bản sao lưu, kể cả VNVR.

## Tắt sao lưu cấu hình

Gạt công tắc **Sao lưu cấu hình**. VNVR cho biết điều gì sẽ không còn được lưu; xác nhận thì tắt ngay. Các bản đã tạo và tài khoản đã kết nối vẫn giữ nguyên.

## Tải thẳng lên kho lưu trữ của bạn

Máy không cần cài ứng dụng của ổ đĩa: VNVR tự tải lên tài khoản của bạn, không đi qua máy chủ của VNVR. Kho đã kết nối dùng được cho cả hai loại sao lưu.

1. **Kết nối** một dịch vụ.
2. **Khôi phục** từ bản đang nằm trên đó.
3. **Ngắt** kết nối. Các bản đã tải lên vẫn còn trên kho của bạn.

VNVR chỉ hiện những dịch vụ mà bản cài của bạn hỗ trợ.

### Google Drive, OneDrive, Dropbox

Bấm **Kết nối**, đọc các lưu ý rồi bấm **Mở trang đăng nhập**. Đăng nhập trên trình duyệt và đồng ý, sau đó quay lại VNVR: dòng dịch vụ hiện địa chỉ email của bạn.

VNVR chỉ thấy file do chính nó tạo, không đọc được các file khác. Bản sao lưu cấu hình nằm trong thư mục **VNVR Backups**, bản ghi nằm trong **VNVR Recordings** (với OneDrive và Dropbox là trong thư mục dành cho ứng dụng).

### NAS, Nextcloud (WebDAV) và S3

1. Nhập địa chỉ. Với S3 thêm tên **bucket**, và khu vực nếu nhà cung cấp yêu cầu. Với WebDAV là địa chỉ thư mục.
2. Nhập khóa truy cập và khóa bí mật (WebDAV: tên đăng nhập và mật khẩu). Nên tạo khóa chỉ dùng được cho bucket hoặc thư mục này.
3. Bấm **Kết nối**.

Địa chỉ phải là `https`; `http` chỉ dùng được cho máy chủ trong mạng nội bộ. S3 nhận tối đa 5 GB cho một bản sao lưu cấu hình.

## Sao lưu ngay và xem các bản đã có

1. **Sao lưu ngay** để thử sau khi bật.
2. **Khôi phục** một bản trong danh sách.

Mất mạng thì bản sao lưu vẫn được tạo trên máy, VNVR tự tải lên lại sau 15 phút, 1 giờ rồi 6 giờ. Bản cũ vượt quá **Số bản giữ lại** sẽ bị xóa, kể cả trên kho lưu trữ; chỉ xóa file do chính máy này tạo.

## Khôi phục

1. Chọn bản sao lưu. Trên máy mới: cài VNVR, mở **Cài đặt › Sao lưu**, tới phần **Khôi phục và xem lại** rồi bấm **Khôi phục từ tệp…** nếu có sẵn file `.vnvrbak`, hoặc **Khôi phục từ kho lưu trữ…** để kết nối kho đang giữ bản sao lưu.
2. Nhập mật khẩu sao lưu và bấm **Kiểm tra bản sao lưu**.
3. Đọc thông tin: máy tạo, thời điểm, số thiết bị.
4. Bấm **Khôi phục và khởi động lại**.

Khôi phục **thay toàn bộ dữ liệu hiện tại** bằng dữ liệu trong bản sao lưu. Trước khi thay, VNVR cất dữ liệu đang có vào thư mục dữ liệu để bạn quay lại được.

Để an toàn, bản khôi phục không mang theo key của [AI Agent và nhà thông minh](agents.md), cũng như việc bạn đã xác nhận code Python trong kịch bản. Hãy tạo lại key và xác nhận lại code.

## Khi gặp lỗi

| Hiện tượng | Cách xử lý |
|---|---|
| **Đăng nhập lại** hiện ở dòng dịch vụ | Quyền đã hết hạn hoặc bị thu hồi. Bấm **Đăng nhập lại**. |
| Không thấy nút của một dịch vụ | Bản cài chưa hỗ trợ dịch vụ đó. Dùng thư mục của ứng dụng ổ đĩa, WebDAV hoặc S3. |
| Báo không ghi được vào thư mục | Kiểm tra ổ USB hoặc NAS còn gắn và còn chỗ trống. |
| Mật khẩu không mở được bản sao lưu | Mỗi bản dùng mật khẩu đặt tại thời điểm tạo. Thử mật khẩu cũ. |
