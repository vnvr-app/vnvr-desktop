# Thêm thiết bị

Mở **Thêm thiết bị** từ trình thiết lập, từ trang trống, từ nút **+** trên danh sách thiết bị ở trang Trực tiếp, hoặc **Cài đặt › Thiết bị**. Có năm thẻ.

Thêm một **đầu ghi (NVR)** là có ngay mọi kênh của nó. Camera lẻ cũng thêm được theo cách tương tự.

## Quét mạng

VNVR tìm thiết bị trong các mạng máy tính này đang kết nối, trong khoảng 3 giây, theo nhiều cách: ONVIF, giao thức tìm thiết bị của Hikvision và Dahua, và thử các cổng quen thuộc với thiết bị không trả lời multicast. **Không gửi gì ra ngoài mạng của bạn.**

Mỗi thiết bị tìm thấy hiện model, hãng, địa chỉ IP, MAC và cách tìm thấy. Bấm **Chọn** để chuyển sang thẻ nhập tay với địa chỉ điền sẵn, rồi nhập mật khẩu.

- **Chưa kích hoạt**: thiết bị còn ở trạng thái xuất xưởng, chưa có mật khẩu. Đặt mật khẩu cho nó trước (qua trang web của thiết bị hoặc công cụ của hãng), rồi quét lại.
- **Đã thêm**: thiết bị đã có trong VNVR.
- Không thấy thiết bị: kiểm tra máy tính và thiết bị cùng mạng, hoặc thêm bằng tay.

Khi thêm nhiều thiết bị một lúc, cửa sổ nhập tài khoản không đóng khi bấm ra ngoài hay nhấn Esc; muốn đóng thì bấm ✕ hoặc nút đóng trong cửa sổ. Nếu đang thêm dở, VNVR hỏi lại trước khi dừng.

## Nhập thủ công (IP hoặc RTSP)

| Ô | Ghi chú |
|---|---|
| **Loại** | **Tự nhận diện**, Hikvision, Dahua, ONVIF hoặc **Địa chỉ luồng RTSP** |
| **Địa chỉ IP hoặc tên máy** | ví dụ `192.168.1.64` |
| **Cổng** | cổng HTTP của thiết bị; để trống là 80. Đầu ghi Dahua, KBVision dùng cổng khác thì VNVR tự hỏi đầu ghi, trong cùng mạng nội bộ |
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

## Thiết bị mã hóa video

Một số đầu ghi và camera mã hóa video bằng **một mật khẩu riêng**, khác với mật khẩu đăng nhập. Hay gặp nhất là đầu ghi Hikvision bật **Enable Stream Encryption** để dùng Hik-Connect. Bạn không cần tắt mã hóa: chỉ cần cho VNVR biết mật khẩu đó.

### Khi thêm thiết bị

Nhập địa chỉ, tên đăng nhập và mật khẩu như bình thường. Đăng nhập xong, nếu thấy video bị mã hóa, VNVR hỏi thêm **Mật khẩu mã hóa luồng**.

Nhập mật khẩu rồi bấm **Thêm thiết bị**; VNVR thử ngay với video của thiết bị. Chưa có mật khẩu thì bấm **Nhập sau**: thiết bị vẫn được thêm, nhưng camera chưa có hình cho đến khi bạn nhập.

### Tìm mật khẩu này ở đâu

- **Đầu ghi Hikvision:** trên màn hình đầu ghi, mở **Hệ thống › Mạng › Nâng cao › Truy cập nền tảng** (System › Network › Advanced › Platform Access). Mật khẩu nằm cạnh mục **Enable Stream Encryption**, thường có tên **mã xác minh** (verification code). Tên menu có thể khác theo phiên bản.
- **Thiết bị khác:** xem ở nơi đã bật mã hóa, trong menu của thiết bị hoặc trong app của hãng.

### Nhập hoặc đổi sau khi đã thêm

Camera thiếu mật khẩu hiện lý do ngay trên ô hình.

Bấm **Nhập mật khẩu**, hoặc mở **Sửa thiết bị**, điền **Mật khẩu mã hóa luồng** rồi lưu. VNVR thử mật khẩu trước; nếu không đúng thì không lưu gì. Khi mật khẩu trên thiết bị thay đổi, làm lại bước này.

### Cần biết trước

- **Bản ghi cũ** trên đầu ghi được mã hóa từ lúc ghi. Tắt mã hóa rồi, xem lại các đoạn cũ vẫn cần mật khẩu của lúc đó.
- Nếu **âm thanh** cũng bị mã hóa, VNVR phát hình mà không có tiếng.
- VNVR nhận ra kiểu mã hóa này từ chính video, nên cũng dùng được cho thiết bị thêm bằng ONVIF hoặc địa chỉ RTSP, kể cả thiết bị hãng khác dùng cùng kiểu. Với kiểu mã hóa không mở được, VNVR báo rõ để bạn tắt nó trên thiết bị.
- Dahua không cần mật khẩu này.

## Qua đám mây hãng (P2P)

Dùng khi đầu ghi **không ở trong mạng này** nhưng đang bật **P2P của hãng**, tức là bạn vẫn xem được nó qua ứng dụng điện thoại của hãng. Hiện có **Dahua / KBVision qua P2P, bằng số serial**.

Nhập **Số serial** (trên nhãn thiết bị, hoặc trong menu của nó ở mục thông tin hệ thống), **Tên đăng nhập** và **Mật khẩu**. Mật khẩu ở đây là mật khẩu của **chính thiết bị** (loại dùng khi đăng nhập trên đầu ghi hoặc camera), không phải mật khẩu tài khoản DMSS hay app khác của hãng.

Lần thêm đầu tiên có thể mất tới một phút.

**Về bảo mật:** thiết bị đã bật P2P thì luôn giữ kết nối tới máy chủ của hãng và có thể được tiếp cận từ internet bằng số serial và mật khẩu. VNVR dùng chính kết nối đó: video đi thẳng từ thiết bị tới máy tính này khi mạng hai đầu cho phép, nếu không thì đi qua máy chủ của hãng. Đây là lựa chọn của bạn; VNVR không ép tắt. Nếu muốn thiết bị không ra internet, hãy tắt P2P trên thiết bị và dùng [Hub của VNVR](hub.md) để xem từ xa.

## Webcam/Thiết bị ghi hình

Dùng khi camera **cắm thẳng vào máy tính này**, không qua mạng. VNVR nhận mọi thiết bị mà Windows hoặc macOS coi là camera:

- webcam gắn sẵn hoặc cắm USB;
- máy ảnh có chế độ USB Streaming (như Sony ZV-E10): bật chế độ đó trên máy ảnh rồi cắm cáp USB;
- máy ảnh, máy quay hoặc thiết bị khác có cổng HDMI, qua một đầu thu HDMI cắm USB.

1. Mở thẻ **Webcam/Thiết bị ghi hình**.
2. Chọn thiết bị. Vừa cắm mà chưa thấy thì bấm **Tìm lại**.
3. Đặt **Tên** nếu muốn.
4. Bấm **Thêm thiết bị**. Nếu hệ điều hành hỏi có cho VNVR dùng camera không, chọn **Cho phép**.

Sau khi thêm, thiết bị dùng như mọi camera khác: xem trực tiếp, ghi hình, AI, sự kiện và xem từ xa qua Hub.

Cần biết trước:

- Chỉ có hình, **không có tiếng**. Hình khoảng 1280×720.
- VNVR chỉ xem và ghi được khi máy tính đang bật và không ngủ.
- Ai mở được VNVR này, kể cả điện thoại và máy tính đã ghép, đều xem được hình.
- Trên Windows, thường chỉ một phần mềm dùng được camera tại một thời điểm. Nếu VNVR báo thiết bị đang bận, hãy đóng ứng dụng họp hoặc livestream đang dùng nó.
- Máy ảnh chạy nhiều giờ nên cắm nguồn và tắt chế độ tự ngủ.
- VNVR Server trên Linux chưa dùng được webcam và thiết bị ghi hình.

Muốn dùng điện thoại, xem [Dùng điện thoại làm camera](phone-camera.md).

## Thêm hàng loạt

Dùng khi có nhiều đầu ghi hoặc camera cần thêm. Bạn gõ tay từng dòng, nhập danh sách từ file, hoặc kết hợp cả hai. Một danh sách có tối đa 500 thiết bị.

### Gõ tay

1. Mở thẻ **Thêm hàng loạt**.
2. Nhập mỗi thiết bị một dòng. Chỉ bắt buộc có **Địa chỉ**. Nhấn Enter để sang dòng sau; dòng mới lấy lại tên đăng nhập và loại của dòng trước.
3. Nhập **Mật khẩu dùng chung**, hoặc mật khẩu riêng ở từng dòng.
4. Bỏ chọn những dòng chưa muốn thêm, rồi bấm nút thêm ở góc dưới.

### Nhập từ file

Các thiết bị trong file được nối vào sau những dòng đã gõ. Bạn xem và sửa lại trước khi thêm.

**CSV hoặc TXT:** mỗi dòng một thiết bị, theo thứ tự tên, địa chỉ, cổng HTTP, tên đăng nhập, mật khẩu, loại. Ngăn cách bằng dấu phẩy, dấu chấm phẩy hoặc tab. Nếu dòng đầu là tên cột thì các cột xếp theo thứ tự nào cũng được; cột cổng HTTP phải tên là `httpPort` hoặc `cổng HTTP`. Ví dụ:

```
name,address,httpPort,username,password,vendor
Kho hàng,192.168.1.31,,admin,,dahua
Văn phòng,192.168.1.32,8080,admin,,hikvision
```

**Excel:** VNVR không đọc file `.xlsx`. Trong Excel, lưu thành **CSV UTF-8** rồi chọn file đó.

**XML:** theo file mẫu của VNVR, hoặc danh sách thiết bị xuất từ phần mềm Dahua. Với file của phần mềm Dahua:

- Mật khẩu trong file đã bị mã hóa nên VNVR không đọc. Hãy nhập lại mật khẩu.
- Cổng trong file là cổng riêng của thiết bị, không phải cổng HTTP. Thiết bị trong mạng nội bộ thì để trống cổng HTTP, VNVR tự tìm. Thiết bị kết nối qua internet thì nhập cổng HTTP đã mở trên router.

Mật khẩu trong file bạn tự viết không được mã hóa: hãy xóa file sau khi nhập xong.

### Kết quả

VNVR thêm lần lượt từng thiết bị. Thiết bị nào lỗi thì hiện lý do ngay dưới dòng đó; các thiết bị khác vẫn được thêm.

Khi một thiết bị báo sai tên đăng nhập hoặc mật khẩu, VNVR không gửi lại thông tin đó cho đến khi bạn sửa, vì nhập sai nhiều lần có thể làm thiết bị khóa tài khoản.

Danh sách không được lưu lại. Nếu đóng cửa sổ khi còn thiết bị chưa thêm, VNVR hỏi lại trước.

## Bỏ camera thừa của đầu ghi

Một số đầu ghi liệt kê cả những camera không có thật. Bạn gỡ chúng khỏi VNVR như sau:

1. Trong danh sách thiết bị, mở menu của đầu ghi và chọn **Chọn camera**.
2. Đánh dấu những camera cần gỡ. **Đánh dấu camera mất tín hiệu** chọn nhanh các kênh đang không có hình; hãy xem lại, vì camera thật đang mất điện cũng nằm trong số đó.
3. Bấm **Gỡ**, đọc cảnh báo rồi xác nhận.

VNVR ngừng hiện, ghi hình, phân tích AI và gửi cảnh báo cho các camera đã gỡ. Bản ghi đã có trên máy không bị xóa, và đầu ghi không bị thay đổi gì. **Làm mới** thiết bị cũng không đưa chúng trở lại.

Muốn lấy lại: mở **Chọn camera** lần nữa và bấm **Khôi phục**. Nút này đưa lại tất cả camera đã gỡ của đầu ghi đó. Đầu ghi phải giữ ít nhất 2 camera; muốn bỏ hết thì gỡ cả thiết bị.

## Mật khẩu được lưu ở đâu

Ở mọi cách, mật khẩu thiết bị được dịch vụ VNVR mã hóa và lưu **trên máy tính này** (DPAPI trên Windows, Keychain trên macOS). Mật khẩu không được gửi tới VNVR hay ai khác, kể cả khi dùng Hub hay cloud của hãng.

## Quản lý thiết bị

**Cài đặt › Thiết bị** liệt kê các thiết bị của máy này:

- **Làm mới**: đọc lại danh sách kênh và thông tin thiết bị.
- **Tắt sự kiện** / **Bật sự kiện**: ngừng hoặc nhận lại sự kiện thiết bị tự báo. Xem [Tắt sự kiện của một thiết bị](events-and-ai.md).
- **Gỡ**: camera của thiết bị rời khỏi màn hình giám sát. Có thể thêm lại sau.

Thiết bị của một Hub khác (khi máy này là máy khách) hiện với nhãn "Qua …". Chủ sở hữu được xem tất cả camera có thể thêm, sửa, gỡ chúng trên Hub ngay từ máy này (xem [Hub](hub.md)).
