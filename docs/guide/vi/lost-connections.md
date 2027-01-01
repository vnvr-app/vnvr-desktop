# Cảnh báo mất kết nối

VNVR tự kiểm tra đầu ghi, camera và việc ghi hình trên máy này. Khi có sự cố, VNVR thông báo ngay trong ứng dụng và có thể gửi tin qua Telegram hoặc Zalo. Khi thiết bị kết nối lại, bạn nhận thêm một tin kèm thời gian gián đoạn.

Tính năng theo dõi được bật sẵn, còn **gửi tin nhắn thì mặc định tắt**. Hãy bật theo hướng dẫn bên dưới.

VNVR cảnh báo khi:

- đầu ghi hoặc camera mất kết nối;
- một camera trên đầu ghi mất tín hiệu;
- máy này không ghi được hình, ổ đĩa đầy hoặc không truy cập được thư mục ghi hình.

## Bật gửi tin nhắn

1. Nếu chưa có tài khoản gửi thông báo, hãy thêm Telegram hoặc Zalo trước. Xem [Tài khoản gửi thông báo](telegram.md).
2. Mở **Sự kiện**, chọn tab **Mất kết nối**, bấm **Cài đặt cảnh báo**.
3. Bật **Gửi tin nhắn**. Mục **Gửi tới** hiện ra bên dưới.
4. Trong **Gửi tới**, đánh dấu từng người hoặc nhóm nhận tin. Ban đầu chưa ai được chọn, và phải có ít nhất một người hoặc nhóm mới lưu được.
5. Bấm **Lưu**.

## Trạng thái thiết bị

Mở **Sự kiện › Mất kết nối**. Phần **Hiện tại** hiển thị trạng thái từng thiết bị. Phần **Nhật ký** lưu các lần mất kết nối trong một năm.

| Trạng thái | Ý nghĩa |
|---|---|
| **Đã kết nối** | Thiết bị hoạt động bình thường |
| **Không phản hồi** | Vừa mất kết nối, chưa hết thời gian chờ nên chưa báo |
| **Mất kết nối** | Thiết bị mất kết nối lâu hơn thời gian chờ |
| **Có camera mất tín hiệu** | Đầu ghi vẫn hoạt động nhưng ít nhất một camera mất tín hiệu |
| **Kết nối chập chờn** | Mất kết nối nhiều lần trong một giờ |
| **Không theo dõi** | Bạn đã bỏ chọn thiết bị này |
| **Không hỗ trợ theo dõi** | Webcam và điện thoại dùng làm camera |

## Cài đặt cảnh báo

- **Thời gian chờ trước khi báo**: mất kết nối ngắn hơn thời gian này sẽ không báo và không lưu vào nhật ký. Đầu ghi khởi động lại mất khoảng hai phút; nếu mạng hay chập chờn, hãy chọn 5 hoặc 10 phút.
- **Gửi tin nhắn**: gửi khi mất kết nối và khi kết nối lại. Nhiều thiết bị mất kết nối cùng lúc được gộp trong một tin.
- **Gửi tới**: những người và nhóm nhận tin, xếp theo tài khoản gửi. Mục này chỉ hiện khi đã bật **Gửi tin nhắn**.
- **Giờ nghỉ**: không gửi tin trong khoảng thời gian này. Hết giờ nghỉ, bạn nhận một tin tổng hợp. Giờ nghỉ riêng của từng tài khoản không áp dụng ở đây.
- **Thiết bị được theo dõi**: bỏ chọn những thiết bị bạn thường chủ động tắt. Bấm vào số camera để chọn từng camera.

Nếu thay đổi của bạn làm giảm cảnh báo, VNVR liệt kê những gì sẽ không còn được báo trước khi lưu. Bấm **Vẫn lưu** để xác nhận.

## Kết nối chập chờn

Khi một thiết bị mất kết nối ba lần trong một giờ, VNVR gửi một tin **Kết nối chập chờn** rồi tạm ngừng nhắn về thiết bị đó. VNVR nhắn lại khi kết nối đã ổn định 30 phút, hoặc khi thiết bị mất kết nối liên tục 30 phút. Trong lúc đó, hãy kiểm tra dây mạng, nguồn điện và switch.

## Giới hạn

- **Máy chạy VNVR mất điện hoặc mất mạng:** VNVR không gửi tin được. Nếu VNVR dừng đột ngột từ ba phút trở lên, bạn được báo sau khi VNVR chạy lại.
- **Camera lẻ, thiết bị ONVIF và RTSP:** VNVR chỉ kiểm tra kết nối mạng. Nếu camera vẫn có mạng nhưng lỗi hình ảnh, VNVR không phát hiện được.
- **Kênh trống trên đầu ghi:** camera chưa từng có tín hiệu kể từ khi VNVR bắt đầu theo dõi sẽ không được báo.
- **Webcam và điện thoại dùng làm camera:** không hỗ trợ.

## Không nhận được tin nhắn

1. Mở **Cài đặt cảnh báo**, kiểm tra **Gửi tin nhắn** đã bật và đã chọn đúng người hoặc nhóm nhận tin.
2. Kiểm tra hiện tại có nằm trong **Giờ nghỉ** không.
3. Kiểm tra thiết bị có đang ở trạng thái **Không theo dõi** không.
4. Mở **Cài đặt › Thông báo** và gửi tin thử từ tài khoản đó.

Để kiểm tra thực tế, hãy rút dây mạng của một camera. Tin nhắn sẽ đến sau thời gian chờ bạn đã đặt, thêm tối đa khoảng hai phút. Sau đó cắm dây lại và chờ tin báo kết nối lại.

## Riêng tư

VNVR theo dõi ngay trên máy này. Tin nhắn chỉ gồm tên thiết bị, tên camera, tên máy và thời gian, không kèm hình ảnh. Tin được gửi thẳng từ máy này tới Telegram hoặc Zalo, không qua máy chủ của VNVR.
