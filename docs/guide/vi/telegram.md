# Cảnh báo Telegram

VNVR gửi tin nhắn, kèm ảnh sự kiện khi có, tới các chat Telegram của bạn khi camera có sự kiện. Máy tính chạy VNVR phải luôn bật và có mạng.

Cài đặt ở **Cài đặt › Thông báo › Cảnh báo Telegram**.

## Tạo bot và lấy chat ID

1. Trong Telegram, mở **@BotFather**, gửi `/newbot` và làm theo hướng dẫn. BotFather trả về **token của bot**.
2. Mở bot vừa tạo và bấm **Start** (hoặc thêm bot vào một nhóm). Bot không thể nhắn cho bạn trước.
3. Lấy chat ID: sau khi đã nhắn cho bot, mở `https://api.telegram.org/bot<token>/getUpdates` trong trình duyệt (thay `<token>` bằng token của bạn) và chép `id` của chat. ID nhóm bắt đầu bằng `-100`. Với kênh công khai, thêm bot làm quản trị viên và dùng `@tenkenh`.

## Cài đặt

- **Token của bot**: được mã hóa và lưu trên máy này, không bao giờ hiện lại. Lưu xong, chỉ nhập token mới khi muốn thay; **Xoá token** để bỏ.
- **Chat ID**: mỗi dòng một ID, tối đa 10.
- **Sự kiện**: chọn loại sự kiện cần báo (mặc định: người, xe, vượt hàng rào ảo, xâm nhập, che/xoay camera).
- **Camera**: **Tất cả camera** hoặc **Camera đã chọn**.
- **Khoảng cách giữa hai cảnh báo**: sau một cảnh báo, cùng camera đó im lặng trong khoảng này (30 giây đến 30 phút, mặc định 1 phút) để một sự kiện dài không làm ngập chat.
- **Giờ nghỉ**: không gửi cảnh báo trong khoảng **Từ** … **Đến** (theo đồng hồ của máy này).

Bấm **Lưu**, rồi **Gửi thử** để kiểm tra: VNVR cho biết đã gửi tin thử tới bao nhiêu chat.

Bật **Gửi cảnh báo qua Telegram** để bắt đầu nhận cảnh báo.

## Riêng tư

Tin nhắn và ảnh sự kiện đi từ máy này thẳng tới Telegram, không qua máy chủ của VNVR. Ảnh sự kiện là ảnh gốc, không làm mờ; chỉ gửi tới những chat bạn tin tưởng.
