# Sao lưu bản ghi lên kho lưu trữ của bạn

Bản có ảnh minh hoạ: <https://vnvr.app/vi/guides/recording-backup>

Nếu máy tính hỏng hoặc bị lấy mất, bản ghi trên máy cũng mất theo. Với **Sao lưu bản ghi**, VNVR tự tải video lên kho lưu trữ của chính bạn: Google Drive, OneDrive, Dropbox, NAS (WebDAV) hoặc S3. Video đi thẳng từ máy của bạn lên đó, không qua máy chủ VNVR.

Tính năng này miễn phí, không giới hạn số camera và mặc định tắt. Bạn chỉ trả tiền cho nhà cung cấp kho lưu trữ, nếu họ có thu phí.

Muốn sao lưu cài đặt, camera và tài khoản đăng nhập thiết bị, xem [Sao lưu và khôi phục](backup.md).

## Bật sao lưu bản ghi

Mở **Cài đặt › Sao lưu** và gạt công tắc **Sao lưu bản ghi**. Bốn bước cài đặt hiện ra bên dưới. VNVR chưa tải gì lên cho đến khi bạn bấm nút bật ở cuối.

### Bước 1 và 2: nơi lưu và nội dung

1. **Nơi lưu bản ghi**: bấm **Kết nối** ở một dịch vụ rồi chọn dịch vụ đó. Mỗi lúc chỉ dùng một kho. Cách kết nối từng loại có ở trang [Sao lưu và khôi phục](backup.md#tải-thẳng-lên-kho-lưu-trữ-của-bạn).
2. **Nội dung sao lưu**: chọn một hoặc nhiều mục trong bảng dưới.
3. **Camera**: tất cả, hoặc chỉ những camera bạn chọn.
4. **Giờ**: cả ngày, hoặc chỉ những giờ bạn tô trên lịch tuần.

| Nội dung | Gồm những gì |
|---|---|
| **Cảnh báo** | Vi phạm quy tắc AI, xâm nhập, vượt hàng rào ảo |
| **Sự cố** | Camera bị che, bị xoay hoặc mất tín hiệu hình |
| **Sự kiện** | Người, phương tiện hoặc vật thể khác. Có thể thêm chuyển động thông thường |
| **Bản ghi hằng ngày** | Toàn bộ video ghi trên máy này |

Ba mục đầu là các đoạn video ngắn, gồm 5 giây trước và 10 giây sau sự kiện. Sự kiện kéo dài được tải lên từng đoạn một phút ngay khi đang diễn ra.

### Bước 3 và 4: thời gian lưu trữ và mã hóa

1. **Thời gian lưu trữ** và **Dung lượng tối đa**: khi vượt một trong hai, VNVR xóa bản ghi cũ nhất do máy này tải lên. Các tệp khác không bị ảnh hưởng.
2. **Tốc độ tải lên**: mặc định 10 Mbps. VNVR tự giảm thêm khi có người xem từ xa.
3. **Ước tính**: dung lượng mỗi ngày, dung lượng cần có và tốc độ tải lên trung bình. Nếu kho không đủ chỗ hoặc tốc độ không theo kịp, VNVR báo ngay tại đây.
4. **Mã hóa bản ghi**: xem phần dưới.

### Nên mã hóa hay không?

| | Không mã hóa (mặc định) | Mã hóa bằng mật khẩu |
|---|---|---|
| Xem trên ứng dụng hoặc trang web của kho lưu trữ | Có, kể cả trên điện thoại | Không, chỉ xem trong VNVR |
| Khi tài khoản lưu trữ bị xâm nhập | Người khác xem được video | Không xem được nếu không có mật khẩu |
| Mật khẩu | Không cần nhớ | Mất cả mật khẩu lẫn máy này thì không ai mở được video |

Bạn đổi được lựa chọn này bất cứ lúc nào. Thay đổi chỉ áp dụng cho bản ghi mới; bản ghi đã tải lên giữ nguyên.

> Nếu chọn mã hóa, **hãy ghi lại mật khẩu và cất ở nơi khác**, không để cùng máy này.

### Xác nhận và bật

Bấm **Bật sao lưu bản ghi**. VNVR tóm tắt kho lưu trữ, nội dung, camera và những điều cần lưu ý trước khi bật.

1. **Camera chưa bật ghi hình trên máy này.** VNVR lấy video từ bản ghi trên máy, nên những camera này chưa có gì để sao lưu.
2. **Bật chế độ ghi hình trên máy** cho các camera đó, theo một trong hai cách:
   - **Ghi liên tục cả ngày** (khuyên dùng): xem lại được mọi thời điểm trên máy này. Chỉ nội dung đã chọn ở bước 2 được tải lên.
   - **Chỉ ghi khi có sự kiện**: tiết kiệm ổ đĩa, nhưng ngoài lúc có sự kiện sẽ không có video để xem lại.
3. Bấm **Bật**.

Nếu bạn sao lưu cả bản ghi hằng ngày, VNVR luôn ghi liên tục. Chỉ video ghi từ lúc bật được sao lưu; bản ghi cũ không được tải lên.

Camera đã ghi sẵn trên máy giữ nguyên cách ghi hiện tại. Nếu camera đang ghi theo sự kiện, hãy mở [Cài đặt sự kiện](recording.md#chọn-camera-cần-ghi) của camera đó và chọn đủ loại sự kiện bạn muốn sao lưu.

## Theo dõi việc tải lên

1. **Trạng thái** hiện tại và kho đang dùng.
2. Số tệp **đang chờ**, **đã gửi**, **lỗi**, và dung lượng kho lưu trữ.
3. **Xem bản ghi** đã tải lên.

Khi mất mạng, video chờ trên máy và được tải lên khi có mạng trở lại, kể cả sau khi khởi động lại. Việc ghi hình trên máy không bị ảnh hưởng. Nếu kho đầy hoặc cần đăng nhập lại, VNVR báo ở chuông thông báo.

## Xem, tải xuống và xóa bản ghi

Trong **Khôi phục và xem lại**, bấm **Xem bản ghi**.

1. Lọc theo camera hoặc theo ngày.
2. **Quét lại kho lưu trữ** để tìm các bản ghi đã tải lên trước đây.
3. **Xem lại** ngay trong VNVR, hoặc **Tải xuống** dưới dạng tệp MP4.
4. Chọn các tệp rồi bấm **Xóa mục đã chọn** để xóa vĩnh viễn khỏi kho lưu trữ.

Nếu không mã hóa, bạn cũng có thể mở thẳng thư mục **VNVR Recordings** trên kho lưu trữ. Video được xếp theo máy, camera và ngày, ví dụ `Cổng trước/2027-01-01/12-39-15 person 18s.mp4`.

## Xem bản ghi trên máy mới

1. Cài VNVR, mở **Cài đặt › Sao lưu** và bấm **Xem bản ghi**.
2. Kết nối kho lưu trữ đang giữ bản ghi. VNVR chỉ đọc, không tải gì lên.
3. Bấm **Quét lại kho lưu trữ**.
4. Nếu bản ghi đã mã hóa, nhập mật khẩu mã hóa của máy cũ rồi bấm **Mở khóa**.

Nếu đã khôi phục cấu hình từ máy cũ, bạn không cần nhập mật khẩu mã hóa. Bản ghi do máy khác tải lên xem và tải xuống được, nhưng chỉ xóa được từ máy đó hoặc trực tiếp trên kho lưu trữ.

## Đổi kho hoặc tắt

- **Đổi kho lưu trữ**: chọn kho khác ở bước 1 rồi bấm **Lưu thay đổi**. Bản ghi trên kho cũ được giữ nguyên và VNVR không tự xóa bản ghi cũ ở đó nữa.
- **Tắt**: gạt công tắc **Sao lưu bản ghi** rồi xác nhận. Bản ghi đã tải lên được giữ nguyên, các tệp đang chờ sẽ không được tải lên. Việc ghi hình trên máy không thay đổi.

## Khi gặp lỗi

| Hiện tượng | Cách xử lý |
|---|---|
| Có sự kiện nhưng không có video trên kho lưu trữ | Lúc đó máy không ghi hình camera này. Bật ghi hình, hoặc kiểm tra xem ổ đĩa của máy có gần đầy không: khi ổ gần đầy, VNVR tạm dừng ghi. |
| **Kho lưu trữ đã đầy** | Giải phóng dung lượng trên kho, giảm **Thời gian lưu trữ** hoặc đặt **Dung lượng tối đa**, rồi bấm **Thử lại ngay**. |
| **Hãy đăng nhập lại dịch vụ lưu trữ** | Quyền đã hết hạn hoặc bị thu hồi. Đăng nhập lại ở bước 1. |
| Số tệp đang chờ tăng mãi | Tốc độ tải lên không theo kịp. Tăng **Tốc độ tải lên**, hoặc giảm nội dung sao lưu hay số camera. |
| Không mở được tệp có đuôi `.age` trên kho lưu trữ | Tệp đã mã hóa. Hãy xem trong VNVR. |
| Dung lượng trên Backblaze B2 không giảm sau khi xóa | B2 giữ lại các phiên bản cũ. Hãy đặt lifecycle rule cho bucket để xóa chúng. |
