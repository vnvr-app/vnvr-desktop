# Truy cập từ xa với Hub

Hub cho phép máy tính khác xem camera của máy này từ bất cứ đâu, mà **không cần mở cổng trên router, không cần VPN, và camera, đầu ghi vẫn không ra internet**.

Mỗi máy có một vai trò, hiện ở thanh trên cùng:

| Vai trò | Ý nghĩa |
|---|---|
| **Độc lập** (mặc định) | Chỉ xem camera trong mạng của mình. Không có kết nối từ xa nào. |
| **Hub** | Cho các thiết bị đã ghép xem camera của máy này từ xa. |
| **Máy khách** | Xem camera của một Hub khác. |

Một máy không thể vừa là Hub vừa là máy khách: bật Hub thì máy ngừng xem Hub kia, và ngược lại.

## Bật Hub

Trên máy có camera (máy ở cửa hàng, kho…): **Hub › Hub của máy này › Bật Hub**.

**Relay** là máy chủ giúp các thiết bị tìm thấy Hub. Chọn một trong ba:

- **VNVR Cloud**: relay do VNVR vận hành, `wss://relay.vnvr.app`. Xem được từ mọi nơi.
- **Tự host**: relay của riêng bạn, nhập địa chỉ `wss://…` (cách dựng: `relay/README.md` trong mã nguồn).
- **Chỉ LAN**: không dùng relay. Thiết bị đã ghép chỉ kết nối được khi ở cùng mạng, kể cả khi mất internet.

Dù chọn cách nào, thiết bị ở cùng mạng với Hub luôn thử kết nối thẳng trước, nên trong nhà vẫn xem được khi mất internet.

**Video đi thế nào:** máy Hub chỉ giữ **một kết nối đi ra** tới relay. Khi mạng hai bên cho phép, video đi thẳng giữa hai máy; nếu không, video đi qua relay. Trong mọi trường hợp video được mã hóa đầu cuối: relay không xem được video và không biết mật khẩu camera.

Đặt **Tên Hub** để nhận ra nó trên các máy đã ghép. Để Hub luôn sẵn sàng, máy Hub cần luôn bật và có mạng.

## Ghép một máy

Lần ghép đầu tiên, **hai máy phải ở cùng một mạng**. Sau đó máy đã ghép xem được từ bất cứ đâu.

1. Trên Hub: **Ghép thiết bị**. Chọn quyền và camera được xem:
   - **Người xem**: chỉ xem trực tiếp và sự kiện.
   - **Quản lý**: xem trực tiếp, xem lại, sự kiện, PTZ và nói qua camera.
   - **Chủ sở hữu**: như Quản lý, thêm quyền xem và gỡ thiết bị đã ghép, và thêm, sửa, gỡ camera, đầu ghi của Hub từ xa (phải được xem **tất cả camera**). Chỉ cấp cho người bạn tin tưởng hoàn toàn.
2. Bấm **Tạo liên kết**. VNVR hiện liên kết ghép và mã QR. Liên kết chỉ dùng được một lần và hết hạn sau ít phút.
3. Trên máy kia: **Hub › Kết nối Hub khác**, dán liên kết. Máy đó hiện một mã.
4. Trên Hub: kiểm tra mã giống hệt mã trên máy kia rồi bấm **Mã khớp, chấp nhận**. Nếu mã khác nhau, ai đó khác đang có liên kết: bấm **Từ chối**.

## Quản lý trên Hub

- **Thiết bị đã ghép**: trạng thái trực tuyến, lần thấy gần nhất, quyền và camera được xem. **Sửa** quyền thì áp dụng ngay (camera không còn được xem sẽ dừng phát). **Thu hồi** để ngắt ngay và không cho kết nối lại cho tới khi ghép lại từ đầu.
- **Đang xem**: ai đang xem qua Hub lúc này, đi đường nào (trong LAN, trực tiếp hay qua relay). **Ngắt** dừng video của họ ngay; thiết bị vẫn giữ ghép.
- Ô camera đang được xem từ xa hiện nhãn **Đang xem từ xa**.
- **Tắt Hub**: mọi người đang xem bị ngắt, thiết bị đã ghép không kết nối được cho tới khi bật lại, nhưng vẫn giữ ghép.

## Dùng máy chủ TURN riêng

Không bắt buộc. Khi hai thiết bị không nối thẳng được với nhau, video đi qua một máy chủ TURN, bình thường là của relay. Nếu có khóa **Cloudflare TURN** của riêng bạn, video này đi qua tài khoản Cloudflare của bạn và không tính vào lượng xem HD từ xa hằng tháng. Không cần tên miền hay máy chủ. Vẫn cần relay để các thiết bị tìm thấy Hub, nên mục này không có tác dụng với **Chỉ LAN**.

1. Trong trang quản trị Cloudflare, mở **Realtime › TURN Server** và tạo một khóa. Chép **Key ID** và **API token**; token chỉ hiện một lần.
2. Trên máy Hub: **Hub › Máy chủ TURN riêng › Thêm khóa Cloudflare TURN**, dán hai giá trị rồi bấm **Kiểm tra và lưu**. VNVR thử khóa với Cloudflare trước khi lưu.

Cần biết trước khi dùng:

- **Chi phí**: Cloudflare miễn phí 1.000 GB mỗi tháng, sau đó khoảng 0,05 USD mỗi GB, tính vào tài khoản của bạn. Một giờ video HD khoảng 2 GB. VNVR không xem được và không chặn được mức dùng này.
- **Riêng tư**: video vẫn được mã hóa đầu cuối. Cloudflare thấy địa chỉ IP của các thiết bị, thời điểm kết nối và dung lượng.
- **Khóa**: API token chỉ nằm trên máy Hub. Thiết bị đã ghép chỉ nhận mã tạm có hạn 24 giờ; thu hồi thiết bị không làm mã đó hết hạn sớm hơn.
- **Phiên bản**: thiết bị xem cũng cần bản VNVR có tính năng này. Bản cũ hơn vẫn dùng máy chủ TURN của relay.

Nếu Cloudflare từ chối khóa hoặc không trả lời, VNVR dùng lại máy chủ TURN của relay và báo ngay trong mục này. **Gỡ** xóa khóa khỏi máy Hub; hãy xóa cả trong Cloudflare nếu không cần nữa.

## Quản lý camera của Hub từ điện thoại

Điện thoại có vai trò **Chủ sở hữu** và được xem tất cả camera có thể thêm, sửa, gỡ thiết bị trên Hub từ bất cứ đâu, không cần chung mạng. Việc quét và đăng nhập do Hub làm; mật khẩu được lưu trên Hub, không lưu trên điện thoại.

Trên điện thoại, mở **Cài đặt**, bấm tên Hub rồi kéo xuống phần **Thiết bị trên Hub**.

1. **Sửa**: đổi hoặc gỡ một thiết bị.
2. **Thêm thiết bị vào Hub**.

### Thêm thiết bị

1. Bấm **Quét**: Hub tìm thiết bị trong mạng của nó.
2. Bấm vào một thiết bị để điền sẵn địa chỉ. Nếu không thấy, tự nhập **Địa chỉ** (địa chỉ nhìn từ phía Hub), hoặc chọn **Dahua P2P** và nhập số serial.

3. Nhập **Tên đăng nhập** và **Mật khẩu** của thiết bị.
4. Bấm **Thêm thiết bị** rồi xác nhận. Nhập sai nhiều lần, thiết bị có thể khóa tài khoản.

### Sửa hoặc gỡ

Ô để trống thì giữ nguyên như trên Hub. Đổi **Địa chỉ** thì phải nhập lại mật khẩu.

1. **Lưu** thay đổi.
2. **Gỡ thiết bị**: xóa thiết bị, các camera của nó và tài khoản đã lưu khỏi Hub, với tất cả mọi người.

Muốn dùng chính điện thoại làm camera của Hub, xem [Dùng điện thoại làm camera](phone-camera.md).

## Quản lý thiết bị của Hub từ máy tính khác

Máy tính đã ghép có vai trò **Chủ sở hữu** và được xem tất cả camera cũng thêm, sửa, gỡ được thiết bị trên Hub, từ bất cứ đâu. Việc quét và đăng nhập do Hub làm; mật khẩu được lưu trên Hub, không lưu trên máy này.

Mở **Hub › Kết nối Hub khác**, kéo xuống phần **Thiết bị trên Hub**.

### Thêm thiết bị

1. Bấm **Thêm thiết bị vào Hub**. Ở mục **Thêm vào**, kiểm tra đang chọn **Hub <tên>**:
   - **Hub <tên>**: thiết bị nằm trên Hub. Mọi người được xem tất cả camera của Hub đều thấy camera mới.
   - **Máy này**: thiết bị chỉ có trên máy này; Hub và những người xem qua Hub không thấy.
2. Hub quét mạng của nó. Chọn một thiết bị, hoặc đánh dấu nhiều thiết bị để thêm bằng cùng một tài khoản. Nếu không thấy, dùng **Nhập thủ công** với địa chỉ nhìn từ phía Hub, hoặc thẻ **Qua đám mây hãng (P2P)**.
3. Nhập tên đăng nhập và mật khẩu của thiết bị rồi xác nhận. Nhập sai nhiều lần, thiết bị có thể khóa tài khoản.

### Sửa hoặc gỡ

Bấm nút tùy chỉnh của thiết bị thuộc Hub, ở trang Hub hoặc trong danh sách thiết bị:

- **Sửa trên Hub**: ô để trống thì giữ nguyên như trên Hub. Đổi địa chỉ thì phải nhập lại mật khẩu.
- **Gỡ khỏi Hub**: xóa thiết bị, các camera của nó và tài khoản đã lưu khỏi Hub, với tất cả mọi người. Không hoàn tác được.

### Khi không thấy các nút này

VNVR hiện lý do ngay tại chỗ:

- **Bạn không phải Chủ sở hữu, hoặc chỉ được xem một số camera**: đổi quyền trên Hub, ở mục **Thiết bị đã ghép**.
- **Chưa kết nối được với Hub**: chờ Hub trực tuyến.
- **Hub đang dùng bản VNVR cũ**: cập nhật VNVR trên Hub.

Nhóm camera, dùng webcam của máy tính và đổi địa chỉ IP của chính thiết bị thì làm trên máy Hub.

## Trên máy khách

Sau khi ghép, camera của Hub hiện trong danh sách thiết bị với nhãn "Qua <tên Hub>", và xem được ở Trực tiếp, Sự kiện, và Xem lại nếu quyền cho phép. Mật khẩu camera vẫn chỉ nằm trên máy Hub.

**Quên Hub này** để bỏ ghép: camera của Hub rời khỏi máy này, muốn xem lại cần liên kết ghép mới.
