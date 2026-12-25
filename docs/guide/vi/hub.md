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
   - **Người vận hành**: xem trực tiếp, xem lại, sự kiện, PTZ và nói qua camera.
   - **Chủ**: như người vận hành, thêm quyền xem và gỡ thiết bị đã ghép.
2. Bấm **Tạo liên kết**. VNVR hiện liên kết ghép và mã QR. Liên kết chỉ dùng được một lần và hết hạn sau ít phút.
3. Trên máy kia: **Hub › Kết nối Hub khác**, dán liên kết. Máy đó hiện một mã.
4. Trên Hub: kiểm tra mã giống hệt mã trên máy kia rồi bấm **Mã khớp, chấp nhận**. Nếu mã khác nhau, ai đó khác đang có liên kết: bấm **Từ chối**.

## Quản lý trên Hub

- **Thiết bị đã ghép**: trạng thái trực tuyến, lần thấy gần nhất, quyền và camera được xem. **Sửa** quyền thì áp dụng ngay (camera không còn được xem sẽ dừng phát). **Thu hồi** để ngắt ngay và không cho kết nối lại cho tới khi ghép lại từ đầu.
- **Đang xem**: ai đang xem qua Hub lúc này, đi đường nào (trong LAN, trực tiếp hay qua relay). **Ngắt** dừng video của họ ngay; thiết bị vẫn giữ ghép.
- Ô camera đang được xem từ xa hiện nhãn **Đang xem từ xa**.
- **Tắt Hub**: mọi người đang xem bị ngắt, thiết bị đã ghép không kết nối được cho tới khi bật lại, nhưng vẫn giữ ghép.

## Trên máy khách

Sau khi ghép, camera của Hub hiện trong danh sách thiết bị với nhãn "Qua <tên Hub>", và xem được ở Trực tiếp, Sự kiện, và Xem lại nếu quyền cho phép. Mật khẩu camera vẫn chỉ nằm trên máy Hub.

**Quên Hub này** để bỏ ghép: camera của Hub rời khỏi máy này, muốn xem lại cần liên kết ghép mới.
