# Ghi hình trên máy tính này

Đầu ghi vẫn ghi như cũ. Ghi trên máy tính này là **bản thứ hai**, cho những camera bạn chọn: hữu ích khi muốn giữ bản sao ở nơi khác, hoặc với camera không có đầu ghi.

Muốn giữ thêm một bản ở nơi khác phòng khi máy hỏng hoặc mất, xem [Sao lưu bản ghi lên kho lưu trữ của bạn](recording-backup.md).

## Công tắc tổng (mặc định tắt)

Không có gì được ghi trên máy cho tới khi bạn bật **Cài đặt › Ghi hình › Ghi trên máy tính này**. Khi bật, VNVR hỏi lại và nói rõ, trong lúc đang ghi:

- Dịch vụ VNVR vẫn chạy sau khi bạn đóng ứng dụng.
- Máy tính **không tự ngủ**. Màn hình vẫn tắt được; laptop vẫn ngủ khi gập máy.
- Bản ghi tốn dung lượng ổ; bản cũ nhất bị xóa khi ổ sắp đầy.

Việc ghi khi đóng ứng dụng tùy hệ điều hành: trên Windows, dịch vụ VNVR luôn chạy nền và tiếp tục ghi. Trên macOS, VNVR tiếp tục ghi sau khi đóng ứng dụng, và tùy cách cài có thể tự chạy lại khi bạn đăng nhập; trang Cài đặt ghi rõ trường hợp của máy bạn.

Khi đang ghi, thanh trên cùng hiện nhãn đỏ **Đang ghi**; bấm vào để mở cài đặt ghi hình. Nhãn chuyển sang **Tạm dừng ghi** (màu vàng) khi ổ gần đầy.

## Chọn camera cần ghi

Bật công tắc tổng xong, ở trang **Trực tiếp** chọn camera rồi trong **Bảng chi tiết**, mục **Ghi trên máy tính này**:

- **Ghi camera này**: bật/tắt cho camera đó.
- **Chất lượng**: **HD** giữ đủ chi tiết; **SD** chỉ tốn khoảng một phần năm dung lượng.
- **Khi nào**:
  - **Luôn ghi**: ghi liên tục.
  - **Theo lịch**: bấm **Sửa lịch**, chọn **Liên tục**, **Chỉ sự kiện** hoặc **Tắt** rồi tô lên các giờ trong tuần (có sẵn mẫu **Giờ làm việc**, **Đêm và cuối tuần**). Giờ theo đồng hồ của máy tính này.
  - **Sự kiện**: chỉ ghi quanh sự kiện, cả tuần.

**Cài đặt sự kiện** (cho giờ "chỉ sự kiện"): chọn loại sự kiện bắt đầu ghi (gồm cả người/xe do [AI của VNVR](events-and-ai.md) phát hiện), số giây ghi **trước sự kiện** (tối đa 30) và **sau khi sự kiện kết thúc** (tối đa 120). Các sự kiện gần nhau được gộp vào một file. Để có đoạn trước sự kiện, VNVR giữ luồng camera mở và nhớ vài giây gần nhất. Không chọn loại sự kiện nào thì giờ "chỉ sự kiện" không ghi gì.

## Ổ đĩa và thư mục

Trong **Cài đặt › Ghi hình**:

- Thanh dung lượng cho biết bản ghi VNVR chiếm bao nhiêu, phần còn trống, và số camera đang ghi.
- **Thư mục**: nơi lưu bản ghi. Tốt nhất là một ổ riêng gắn trong máy. Muốn đổi, xem [phần dưới](#đổi-thư-mục-ghi-vào-nas-hoặc-ổ-mạng).
- **Giữ bản ghi**: 7, 14, 30, 60, 90 ngày, hoặc **Đến khi ổ sắp đầy**. Khi ổ sắp hết chỗ, bản cũ nhất vẫn bị xóa trước.
- **Giữ dung lượng trống**: 10, 15, 20 hoặc 30%. Dưới mức này, bản ghi cũ nhất bị xóa.
- Nếu ổ còn dưới 10% hoặc dưới 10 GB, việc ghi **tạm dừng** và trang cài đặt báo lỗi: giải phóng chỗ hoặc chọn thư mục trên ổ khác.

## Đổi thư mục, ghi vào NAS hoặc ổ mạng

Mặc định bản ghi nằm trên ổ của máy tính này. Bạn có thể chọn ổ khác, NAS hoặc ổ mạng. **Ổ riêng gắn trong máy vẫn an toàn nhất**; thư mục qua mạng dùng được nhưng có rủi ro.

1. Trong **Cài đặt › Ghi hình**, bấm **Chọn thư mục** hoặc nhập đường dẫn, ví dụ `/Volumes/NAS/VNVR` trên macOS hay `\\NAS\VNVR` trên Windows.
2. Với địa chỉ dạng `\\máy\thư mục` trên Windows, nhập **Tên đăng nhập trên NAS** và **Mật khẩu** nếu NAS cần.
3. Bấm **Dùng thư mục này**. VNVR ghi thử một file rồi hiện hộp thoại, chưa đổi gì:

4. Bấm **Chấp nhận rủi ro và dùng**.

Bản ghi cũ vẫn nằm ở thư mục cũ và vẫn xem lại được; bản ghi mới vào thư mục mới. Muốn quay lại, bấm **Về thư mục mặc định**.

### Khi mất kết nối NAS

VNVR **tự ghi vào thư mục mặc định** trên máy này, báo ở chuông thông báo và trong **Cài đặt › Ghi hình**. Khi NAS có lại, VNVR tự quay về NAS và báo lần nữa.

- Lúc chuyển có thể mất khoảng một phút video.
- Ổ của máy này đầy dần. Khi sắp hết chỗ, bản ghi cũ nhất trong thư mục mặc định bị xóa.
- Phần đã ghi tạm không được chuyển sang NAS, nhưng vẫn xem lại được trong VNVR.
- Bản ghi nằm trên NAS không xem lại được cho tới khi NAS có lại.

### Để ghi vào NAS ổn định

- Nối máy tính và NAS bằng dây mạng, không dùng Wi-Fi. Mỗi camera HD ghi khoảng 2 đến 8 Mb/s liên tục.
- Tắt chế độ ngủ của NAS.
- Bản ghi không được mã hóa: chỉ cho người bạn tin tưởng quyền mở thư mục đó.

## Xem và dọn dung lượng

Mở **Cài đặt › Dung lượng** để biết ảnh và video đang chiếm bao nhiêu chỗ trên máy tính này, và xóa bớt ảnh khi cần.

- **Thanh ổ đĩa**: ảnh, bản ghi, clip và ảnh đã lưu, file khác và phần còn trống. Nếu bản ghi nằm trên ổ khác, trang hiện thêm một thanh cho ổ đó.
- **Đo lại**: cập nhật các con số.
- **Xem ảnh**: mở trang chứa loại ảnh đó.
- **Dọn** ở mỗi hàng xóa ảnh của riêng loại đó; **Dọn ảnh** xóa nhiều loại cùng lúc.

Với **Người và xe đi qua**, **Biển số và xe** và **Kết quả tìm trong bản ghi**, nút **Xem ảnh** mở ô **Tìm bằng AI** ở trang Xem lại; chọn điều kiện rồi bấm tìm để thấy ảnh.

Ảnh cũ hơn 30 ngày tự động bị xóa, trừ ảnh của vi phạm đã xác nhận. Bạn chỉ cần dọn tay khi muốn có thêm chỗ sớm hơn.

### Nơi lưu ảnh

Ảnh sự kiện, người, xe, biển số và vi phạm có thư mục riêng, tách khỏi bản ghi. Mặc định, thư mục này nằm trong dữ liệu của VNVR. Muốn chuyển sang ổ khác hoặc NAS, mở **Cài đặt › Dung lượng › Nơi lưu ảnh**:

1. Nhập **Thư mục**, hoặc bấm **Chọn thư mục**.
2. Bấm **Dùng thư mục này**. VNVR ghi thử một file, rồi hiện hộp hỏi lại; lúc này chưa có gì thay đổi.

Cần nhớ:

- Ảnh đã chụp vẫn nằm ở thư mục cũ và vẫn xem được. **Đừng xóa thư mục cũ.**
- Ảnh không được mã hóa: ai mở được thư mục đều xem được khuôn mặt và biển số.
- Khi NAS mất kết nối, ảnh mới tạm lưu vào thư mục mặc định. Có lại NAS thì VNVR tự dùng lại, nhưng không chuyển các ảnh đã lưu tạm.
- Bản ghi video đổi ở mục riêng, xem [Đổi thư mục, ghi vào NAS](#đổi-thư-mục-ghi-vào-nas-hoặc-ổ-mạng).

### Dọn ảnh

1. Chọn **Tất cả ảnh**, hoặc chỉ ảnh cũ hơn 1, 3, 7 hay 14 ngày.
2. Đánh dấu các **loại ảnh** cần xóa.
3. Kiểm tra **số ảnh và dung lượng sẽ xóa**. Việc này không thể hoàn tác.
4. Đọc **những gì được giữ lại**, rồi bấm nút **Xóa**.

VNVR xóa ở nền, bạn dùng tiếp các trang khác được. Những thứ luôn được giữ:

- Sự kiện, biển số đã đọc, số đếm, lượt ra vào và vi phạm vẫn còn trong danh sách, chỉ không còn ảnh.
- Bản ghi, clip và ảnh bạn đã lưu, cài đặt, và ảnh bạn đã thêm để nhận diện người.
- Ảnh của vi phạm đã xác nhận và khuôn mặt đang chờ bạn trả lời.
- Bản sao lưu đã tạo trước đó vẫn giữ ảnh sự kiện, nếu có kèm ảnh.

Ảnh **Người quen đã nhận ra** nằm trong cơ sở dữ liệu của VNVR: chỗ trống sau khi xóa được dùng lại cho dữ liệu mới, nên ổ đĩa không trống thêm ngay.

Trên giao diện web của VNVR Server, việc dọn ảnh hỏi lại mật khẩu quản trị. Điện thoại và máy đã ghép không dọn được. Mỗi lần dọn đều được ghi trong **Nhật ký kiểm tra**.

Muốn giảm chỗ của **bản ghi**, đổi **Giữ bản ghi** hoặc **Giữ dung lượng trống** ở mục trên. VNVR không bao giờ tự xóa clip và ảnh bạn đã lưu.

## Xem lại bản ghi trên máy

Từ điện thoại hoặc máy tính khác, bạn xem được các bản ghi này qua Hub. Ở trang **Xem lại**, chọn nguồn **Máy này** (xem [Xem lại](playback.md)).
