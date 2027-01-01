# Khắc phục sự cố

Khi cần hỏi giúp, mở **Trợ giúp › Sao chép thông tin chẩn đoán** và dán vào tin nhắn, hoặc dùng **Báo lỗi** để mở một issue trên GitHub với thông tin điền sẵn. Thông tin chẩn đoán không có địa chỉ IP, số serial, tên hay mật khẩu.

## "Dịch vụ VNVR không phản hồi"

Giao diện không nói chuyện được với dịch vụ VNVR (`vnvr-core`). Bấm **Thử lại** trên thông báo sau khi làm các bước dưới đây.

**Windows**

1. Mở **services.msc**, tìm dịch vụ **vnvr-core**. Trạng thái phải là *Running* và kiểu khởi động *Automatic*. Nếu đang dừng, bấm *Start*.
2. Dịch vụ tự chạy lại sau 10 giây nếu bị lỗi, tối đa 3 lần mỗi giờ. Nếu nó cứ dừng, xem nhật ký `%LOCALAPPDATA%\VNVR\logs\core.log`.
3. Vẫn không được: khởi động lại máy, hoặc cài lại VNVR (dữ liệu được giữ).

**macOS**

1. Thoát hẳn VNVR (biểu tượng VNVR trên thanh menu › **Thoát**) rồi mở lại. Ứng dụng tự chạy dịch vụ và chờ tối đa 20 giây.
2. Nhật ký: `~/Library/Application Support/VNVR/logs/core.log`.

Thông báo "Dịch vụ VNVR không chấp nhận ứng dụng này" nghĩa là khóa kết nối giữa ứng dụng và dịch vụ không khớp: khởi động lại ứng dụng.

## Keychain trên macOS

Dịch vụ VNVR lưu mật khẩu thiết bị trong một kho mã hóa ở thư mục dữ liệu của nó, khóa bằng một chìa duy nhất cất trong **Keychain đăng nhập** của bạn. Bản phát hành được VNVR ký số, nên macOS cho nó đọc chìa này mà không hỏi.

Nếu bạn từng cài bản thử nghiệm trước tháng 12/2026, macOS có thể hỏi một lần cho phép `vnvr-core` dùng thông tin bí mật lưu trong "app.vnvr.core": nhập mật khẩu đăng nhập máy và chọn **Cho phép** (*Allow*). Việc này xảy ra một lần cho mỗi mật khẩu bản cũ đã lưu, sau đó VNVR chuyển nó vào kho mới. Nếu bấm *Từ chối*, thiết bị có mật khẩu đó không kết nối được: mở lại ứng dụng để được hỏi lại, hoặc nhập lại mật khẩu thiết bị.

## Quyền và tài khoản trên Windows

- Mật khẩu thiết bị được mã hóa bằng DPAPI của Windows, gắn với máy và dịch vụ VNVR.
- Dịch vụ VNVR gắn với **tài khoản Windows đã cài**: chỉ tài khoản đó mở được ứng dụng và kết nối tới dịch vụ, và clip, ảnh được lưu vào thư mục `Videos\VNVR` của tài khoản đó. Nếu khi cài, Windows hỏi mật khẩu của **một tài khoản quản trị khác**, dịch vụ sẽ gắn với tài khoản quản trị kia và tài khoản của bạn có thể bị báo "Máy này không có quyền làm việc đó" hoặc không kết nối được dịch vụ. Khi đó hãy cài lại từ chính tài khoản bạn dùng (tài khoản đó cần quyền quản trị).
- Dịch vụ chỉ nghe trên chính máy này (`127.0.0.1` và named pipe), nên Windows Firewall không cần mở cổng nào cho nó. Riêng khi bật Hub, VNVR nhận kết nối từ mạng nội bộ; bộ cài đã thêm sẵn quy tắc cho mọi loại mạng (kể cả khi Windows đặt mạng là Public), chỉ cho máy trong cùng mạng nội bộ. Nếu điện thoại vẫn không tìm thấy Hub, hãy cho phép VNVR trong tường lửa của phần mềm diệt virus (nếu có) và nối điện thoại vào đúng mạng của máy Hub, không dùng Wi-Fi khách hay VPN.

## Camera không phát được

Xem thông báo trên ô camera hoặc khi thêm thiết bị:

| Thông báo | Nên làm |
|---|---|
| **Mất tín hiệu** | Camera hoặc kênh đang ngoại tuyến trên đầu ghi. Kiểm tra camera trên đầu ghi. |
| **Thiết bị này mã hóa video.** | Thiết bị mã hóa video bằng mật khẩu riêng. Bấm **Nhập mật khẩu**. Xem [Thiết bị mã hóa video](adding-devices.md#thiết-bị-mã-hóa-video). |
| **Đang kết nối lại…** | VNVR đang tự thử lại; thường do mạng chập chờn. |
| **Thiết bị không gửi hình.** | Thiết bị không trả lời hoặc tự ngắt kết nối video vài lần liên tiếp: đang quá tải, hết lượt kết nối, hoặc đường mạng tới thiết bị yếu. Tắt các app khác đang xem thiết bị, chuyển sang **SD**, rồi khởi động lại đầu ghi hoặc camera nếu vẫn vậy. VNVR vẫn tự thử lại. |
| Sai tên đăng nhập hoặc mật khẩu | Nhập lại tài khoản của thiết bị (gỡ và thêm lại thiết bị). |
| Thiết bị đã khóa tài khoản này | Đợi vài phút rồi thử lại; nhiều thiết bị tự khóa sau vài lần sai mật khẩu. |
| Lúc này thiết bị chưa nhận đăng nhập qua P2P. | Mật khẩu chưa chắc sai. Đợi một phút, không bấm thử lại liên tục, rồi thử lại. Nếu vẫn vậy, thêm thiết bị qua mạng nội bộ khi ở cùng mạng, hoặc gửi báo cáo. |
| Không kết nối được thiết bị | Kiểm tra địa chỉ, cổng, và máy tính có cùng mạng với thiết bị. |
| Chỉ tìm thấy 1 camera của đầu ghi | VNVR không đọc được danh sách kênh vì cổng HTTP không trả lời. Xem cổng HTTP trong cài đặt mạng của đầu ghi (không phải cổng 37777), rồi mở **Sửa camera** và nhập vào ô **Cổng**. Nếu thêm **qua đám mây hãng (P2P)** thì không có ô này: tắt mục tự chuyển từ HTTP sang HTTPS trong cài đặt mạng của đầu ghi, rồi gỡ thiết bị và thêm lại. |
| Thiết bị này chưa được hỗ trợ | Thử thêm bằng loại ONVIF, hoặc bằng địa chỉ luồng RTSP. |

Thêm vài cách:

- Chuyển sang **SD** trong Bảng chi tiết: luồng phụ nhẹ hơn nhiều, hữu ích khi mạng yếu hoặc máy yếu.
- **Cài đặt › Thiết bị › Làm mới** để đọc lại danh sách kênh sau khi đổi cấu hình trên đầu ghi.
- Thiết bị thêm qua cloud của hãng cần internet ở cả hai phía và P2P vẫn bật trên thiết bị.
- Camera xem qua Hub: kiểm tra máy Hub đang bật và trạng thái Hub trên trang **Hub**.

## Chế độ tương thích

Khi hình đã về tới máy mà cách nào cũng không hiện được (máy không giải mã được, đổi mã cũng không xong), VNVR tự chuyển camera đó sang **chế độ tương thích**: VNVR giải mã bằng bộ xử lý và vẽ từng ảnh lên ô. Ô hiện nhãn **Tương thích**.

- Không có tiếng, khoảng 8 hình mỗi giây, rộng tối đa 1280 điểm ảnh, ảnh chụp cũng theo cỡ đó.
- Tốn nhiều sức xử lý hơn, và tối đa 9 camera cùng lúc.
- Camera mất tín hiệu hoặc rớt mạng thì không chuyển.
- Muốn chọn tay: mở riêng camera, trong tab **Camera** chọn **JPEG** ở **Giải mã video**. Chọn **Tự động** để thử lại cách phát bình thường.

## Camera H.265

Bạn không cần cài thêm gì. VNVR tự chọn cách phát camera H.265 (HEVC):

1. **Bằng chip đồ hoạ** (Windows và macOS): hình trực tiếp giữ nguyên độ phân giải của camera và máy chạy nhẹ.
2. **Trong cửa sổ ứng dụng:** khi cách trên không dùng được, và khi xem lại, khi đang nghe tiếng hoặc khi xem camera của Hub khác. Nếu máy không giải mã được H.265, VNVR đổi video sang H.264 và ô hiện nhãn **H265c**; cách này dùng nhiều bộ xử lý hơn.

VNVR tự chuyển sang cách thứ hai khi cách thứ nhất không ra hình. Nếu hình vẫn sai màu, lệch khỏi ô, đứng hoặc không lên:

- **Tất cả camera:** tắt **Cài đặt › Chung › Màn hình giám sát › Phát H.265 bằng chip đồ hoạ**. Có hiệu lực ngay.
- **Chỉ một camera:** mở riêng camera đó, trong tab **Camera** chọn **H.264** ở **Giải mã video**. Chọn lại **Tự động** để về mặc định.
- **Vẫn không được:** dùng **SD** nếu luồng phụ là H.264, hoặc đổi luồng chính của camera sang H.264.

Để nhờ trợ giúp, bấm **Sao chép báo cáo** ở **Báo cáo video** trong tab **Camera** ngay khi đang bị lỗi, rồi gửi cho nhóm VNVR.

Clip H.265 lưu từ VNVR mở được bằng QuickTime trên macOS. Để mở bằng trình phát của Windows, cài **HEVC Video Extensions** từ Microsoft Store.

## Không tìm thấy thiết bị khi quét

- Máy tính và thiết bị phải ở cùng mạng (cùng router/VLAN). Quét không đi qua router sang mạng khác.
- Thiết bị **Chưa kích hoạt** cần được đặt mật khẩu trước.
- Vẫn không thấy: thêm bằng tay với địa chỉ IP.
