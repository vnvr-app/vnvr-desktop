# Sao lưu và khôi phục

Bản có ảnh minh hoạ: <https://vnvr.app/vi/guides/backup>

VNVR tạo định kỳ một **bản sao lưu đã mã hóa** gồm cài đặt, camera, mật khẩu đăng nhập thiết bị, cảnh báo, sổ xe và nhật ký kiểm toán. Khi hỏng máy hoặc chuyển sang máy mới, bạn khôi phục từ file đó thay vì thiết lập lại từ đầu.

**Video ghi hình không nằm trong bản sao lưu.** Ghép nối với điện thoại và Hub cũng không: trên máy mới bạn ghép nối lại.

Cài đặt ở **Cài đặt › Sao lưu**.

## Bật sao lưu tự động

Đầu trang cho biết sao lưu tự động đang **bật** hay **tắt**. Để bật, làm ba bước rồi bấm nút bật.

1. **Nơi lưu bản sao lưu**: chọn một thư mục trên máy (thư mục của Google Drive, OneDrive, iCloud Drive nếu có cài, ổ USB, thư mục chia sẻ trên NAS), hoặc kết nối tài khoản của bạn ở ô bên dưới, hoặc cả hai. Chỉ muốn tải lên tài khoản thì chọn **Không dùng thư mục** sau khi đã kết nối.
2. **Mật khẩu sao lưu**: ít nhất 8 ký tự.
3. **Lịch sao lưu**: tần suất, giờ chạy, số bản giữ lại. Máy tắt vào giờ đó thì VNVR sao lưu khi máy bật lại.
4. Bấm **Bật sao lưu tự động**, đọc hộp xác nhận rồi bấm **Bật**.

Chưa muốn chạy theo lịch thì bấm **Lưu nhưng chưa bật**: bạn vẫn dùng được **Sao lưu ngay**. Khi đang bật, sửa gì cũng cần bấm **Lưu thay đổi**.

> **Ghi mật khẩu sao lưu ra giấy và cất riêng.** Mất mật khẩu thì không ai mở được bản sao lưu, kể cả VNVR.

## Tắt sao lưu tự động

Bấm **Tắt** ở đầu trang. VNVR cho biết điều gì sẽ không còn được lưu; xác nhận thì tắt ngay. Các bản đã tạo và tài khoản đã kết nối vẫn giữ nguyên.

## Tải thẳng lên kho lưu trữ của bạn

Tính năng này có từ phiên bản sau 0.5.1. Máy không cần cài ứng dụng của ổ đĩa: VNVR tự tải bản sao lưu lên tài khoản của bạn, không đi qua máy chủ của VNVR.

1. **Kết nối** một dịch vụ.
2. **Khôi phục** từ bản đang nằm trên đó.
3. **Ngắt** kết nối. Các bản đã tải lên vẫn còn trên kho của bạn.

VNVR chỉ hiện những dịch vụ mà bản cài của bạn hỗ trợ.

### Google Drive, OneDrive, Dropbox

Bấm **Kết nối**, đọc các lưu ý rồi bấm **Mở trang đăng nhập**. Đăng nhập trên trình duyệt và đồng ý, sau đó quay lại VNVR: dòng dịch vụ hiện địa chỉ email của bạn.

VNVR chỉ thấy file do chính nó tạo, không đọc được các file khác. File nằm trong thư mục **VNVR Backups** (với OneDrive và Dropbox là trong thư mục dành cho ứng dụng).

### NAS, Nextcloud (WebDAV) và S3

1. Nhập địa chỉ. Với S3 thêm tên **bucket**, và khu vực nếu nhà cung cấp yêu cầu. Với WebDAV là địa chỉ thư mục.
2. Nhập khóa truy cập và khóa bí mật (WebDAV: tên đăng nhập và mật khẩu). Nên tạo khóa chỉ dùng được cho bucket hoặc thư mục này.
3. Bấm **Kết nối**.

Địa chỉ phải là `https`; `http` chỉ dùng được cho máy chủ trong mạng nội bộ. S3 nhận tối đa 5 GB cho một bản.

## Sao lưu ngay và xem các bản đã có

1. **Sao lưu ngay** để thử sau khi cài đặt.
2. **Khôi phục** một bản trong danh sách.
3. **Khôi phục từ tệp…** khi bạn có sẵn file `.vnvrbak`, ví dụ trên máy mới.

Mất mạng thì bản sao lưu vẫn được tạo trên máy, VNVR tự tải lên lại sau 15 phút, 1 giờ rồi 6 giờ. Bản cũ vượt quá **Số bản giữ lại** sẽ bị xóa, kể cả trên kho lưu trữ; chỉ xóa file do chính máy này tạo.

## Khôi phục

1. Chọn bản sao lưu (trên máy mới: cài VNVR, mở **Cài đặt › Sao lưu**, kết nối kho lưu trữ hoặc chọn file).
2. Nhập mật khẩu sao lưu và bấm **Kiểm tra bản sao lưu**.
3. Đọc thông tin: máy tạo, thời điểm, số thiết bị.
4. Bấm **Khôi phục và khởi động lại**.

Khôi phục **thay toàn bộ dữ liệu hiện tại** bằng dữ liệu trong bản sao lưu. Trước khi thay, VNVR cất dữ liệu đang có vào thư mục dữ liệu để bạn quay lại được.

## Khi gặp lỗi

| Hiện tượng | Cách xử lý |
|---|---|
| **Đăng nhập lại** hiện ở dòng dịch vụ | Quyền đã hết hạn hoặc bị thu hồi. Bấm **Đăng nhập lại**. |
| Không thấy nút của một dịch vụ | Bản cài chưa hỗ trợ dịch vụ đó. Dùng thư mục của ứng dụng ổ đĩa, WebDAV hoặc S3. |
| Báo không ghi được vào thư mục | Kiểm tra ổ USB hoặc NAS còn gắn và còn chỗ trống. |
| Mật khẩu không mở được bản sao lưu | Mỗi bản dùng mật khẩu đặt tại thời điểm tạo. Thử mật khẩu cũ. |
