# Tài khoản gửi thông báo: Telegram, Zalo Bot, Zalo Chat

VNVR gửi tin nhắn, kèm ảnh khi có, tới các cuộc trò chuyện bạn chọn. Máy tính chạy VNVR phải luôn bật và có mạng.

Mở **Cài đặt › Thông báo**. Thêm bao nhiêu tài khoản cũng được. Bot bạn đã liên kết ở bản cũ được giữ nguyên.

| Kênh | Gửi bằng | Lưu ý |
|---|---|---|
| **Telegram** | Bot bạn tạo trong Telegram | |
| **Zalo Bot** | Bot bạn tạo trong Zalo | Bot miễn phí gửi được khoảng 3.000 tin mỗi tháng |
| **Zalo Chat** | Một tài khoản Zalo cá nhân | Không chính thức, tài khoản có thể bị khoá |

## Thêm bot Telegram

1. Trong Telegram, mở **@BotFather**, gửi `/newbot` và làm theo hướng dẫn. BotFather trả về **token của bot**.
2. Trong VNVR, bấm **Thêm bot** ở mục Telegram, dán token và bấm **Kiểm tra và thêm**.
3. Kết nối cuộc trò chuyện theo hướng dẫn trên màn hình. Bot không thể nhắn trước, nên bạn phải mở bot và bấm **Start**, hoặc thêm bot vào nhóm.
4. Bấm **Lưu và gửi thử**.

Bạn cũng có thể tự nhập chat id. ID nhóm bắt đầu bằng `-100`. Với kênh công khai, thêm bot làm quản trị viên và dùng `@tenkenh`.

## Thêm bot Zalo

1. Trong ứng dụng Zalo, tìm **Zalo Bot Manager**, mở ra và chọn **Tạo bot**. Tên bot phải bắt đầu bằng "Bot". Zalo gửi token cho bạn qua tin nhắn.
2. Trong VNVR, bấm **Thêm bot** ở mục Zalo Bot, dán token rồi kết nối cuộc trò chuyện.

## Zalo Chat: dùng tài khoản Zalo cá nhân

**Zalo có thể khoá tạm hoặc khoá vĩnh viễn tài khoản này.** Đây không phải kết nối chính thức của Zalo. VNVR đăng nhập giống Zalo Web qua [zca-js](https://github.com/RFS-ADRENO/zca-js), một thư viện mã nguồn mở không do Zalo làm ra hay hỗ trợ. Bạn tự chịu rủi ro khi dùng. Hãy dùng một tài khoản phụ, và chọn Zalo Bot nếu bot là đủ.

1. Bấm **Đăng nhập** ở mục Zalo Chat, đọc cảnh báo và xác nhận.
2. Mở Zalo trên điện thoại, quét mã QR và xác nhận đăng nhập.
3. Chọn bạn bè hoặc nhóm sẽ nhận tin, rồi bấm **Lưu và gửi thử**.

Zalo có thể đăng xuất tài khoản bất cứ lúc nào, ví dụ khi bạn mở Zalo Web ở nơi khác. VNVR sẽ báo ở biểu tượng chuông để bạn đăng nhập lại.

## Cảnh báo và kịch bản

- **Gửi cảnh báo tới đây**: mọi cảnh báo của camera và AI được gửi qua tất cả tài khoản đang bật mục này. Chọn sự kiện cần báo ở từng camera.
- **Giờ nghỉ**: không gửi cảnh báo trong khoảng giờ bạn đặt, theo đồng hồ của máy này.
- **Kịch bản** gửi bằng tài khoản bạn chọn trong khối, kể cả khi tài khoản đó tắt cảnh báo. Xem [Kịch bản](scenarios.md).
- **Cảnh báo mất kết nối** có phần cài đặt và giờ nghỉ riêng. Xem [Cảnh báo mất kết nối](lost-connections.md).
- Khi gỡ một tài khoản đang dùng, VNVR cho biết kịch bản nào sẽ không gửi được nữa.

## Thông báo trong VNVR

Thông báo mới hiện ở góc dưới bên phải của mọi trang, kèm một tiếng báo nhẹ. Bấm vào để mở đúng nơi có sự việc. Danh sách đầy đủ nằm ở biểu tượng chuông; nút loa trong đó tắt tiếng. Thông báo khẩn vẫn kêu khi đã tắt tiếng.

## Riêng tư

Token và phiên đăng nhập được mã hoá trên máy này. Tin nhắn và ảnh đi từ máy này thẳng tới Telegram hoặc Zalo, không qua máy chủ của VNVR. Ảnh là ảnh gốc, không làm mờ; chỉ gửi tới những người bạn tin tưởng.
