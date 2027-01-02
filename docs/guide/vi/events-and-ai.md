# Sự kiện và AI

## Sự kiện đến từ đâu

- **Từ đầu ghi và camera:** VNVR nhận sự kiện thiết bị báo về: chuyển động, vượt hàng rào ảo, xâm nhập vùng, mất video, che/xoay camera, và người/xe nếu thiết bị có tính năng thông minh đó. Sự kiện chỉ đến khi tính năng tương ứng đã bật trên thiết bị.
- **Từ AI của VNVR trên máy này:** nhận diện **người** và **xe** ngay trên máy tính này, kể cả với camera không có tính năng thông minh.

Sự kiện được giữ 30 ngày.

Để xem camera và đầu ghi mất kết nối, mở tab **Mất kết nối** trong trang này. Xem [Cảnh báo mất kết nối](lost-connections.md).

## Trang Sự kiện

- Lọc theo **Thiết bị**, **Kênh**, **Loại sự kiện** và **Ngày** (mũi tên ngày trước / ngày sau, hoặc chọn trong lịch).
- Mỗi dòng có ảnh (nếu có), giờ, camera, loại và thời lượng. Sự kiện chưa kết thúc hiện **Đang diễn ra**.
- Sự kiện mới hiện ngay khi xảy ra. Mỗi ngày hiện tối đa 500 sự kiện mới nhất.
- Bấm ảnh hoặc **Phát** để mở camera ở trang **Xem lại**, đúng thời điểm sự kiện.

Các loại sự kiện: Chuyển động, Vượt hàng rào ảo, Xâm nhập, Người, Xe, Mất video, Che/xoay camera, Khác.

### Sự kiện lặp lại và ảnh

Khi thiết bị báo lại cùng một việc sau ít giây, VNVR gộp thành **một sự kiện**. Thời lượng tính từ lần đầu đến lần cuối, gồm cả các khoảng nghỉ ngắn.

- **Chuyển động, che/xoay camera, loại khác:** gộp khi cách nhau không quá 30 giây. Nếu báo liên tục, cứ khoảng 10 phút có một sự kiện mới.
- **Mất video:** gộp khi cách nhau không quá 2 phút, kể cả khi đầu ghi mất kết nối rồi nối lại.
- **Vượt hàng rào ảo, xâm nhập, người, xe do thiết bị báo:** chỉ gộp khi cách nhau không quá 10 giây, vì lần sau có thể là người khác.

VNVR không chụp ảnh khi mất video và không lưu ảnh đen. Với chuyển động và loại khác, VNVR chỉ chụp khi có cảnh báo cần gửi kèm ảnh. Muốn xem lại lúc đó, bấm **Phát**.

Cảnh báo mất video và che/xoay camera được gửi một lần khi bắt đầu, rồi một lần khi đã hết, kèm thời lượng. Nếu mất video chỉ vài giây, bạn nhận một tin duy nhất có sẵn thời lượng.

## Tắt sự kiện của một thiết bị

Có đầu ghi báo chuyển động liên tục, làm danh sách đầy sự kiện và ảnh. Nếu không cần sự kiện của thiết bị đó, bạn có thể tắt hẳn:

1. Mở **Cài đặt › Thiết bị**, bấm **Tắt sự kiện** ở dòng của thiết bị.
2. Đọc mục **Những phần bị ảnh hưởng**: các camera đang ghi theo sự kiện, cảnh báo camera, kịch bản và clip sẽ ngừng hoặc chỉ còn chạy theo AI của VNVR.
3. Bấm **Tắt sự kiện** để xác nhận.

Từ lúc đó VNVR không nhận, không lưu, không chụp ảnh và không báo sự kiện nào của thiết bị. Một cảnh báo vừa được kích hoạt ngay trước khi tắt vẫn có thể tới sau vài giây.

**Vẫn chạy như cũ:** xem trực tiếp, ghi liên tục, AI của VNVR và cảnh báo mất kết nối. Sự kiện đã lưu vẫn còn trong danh sách.

Muốn dùng lại, bấm **Bật sự kiện** ở cùng chỗ. Ghi hình, cảnh báo và kịch bản chạy lại với cài đặt cũ.

Nút này có ở thiết bị Hikvision và Dahua kết nối với máy này. Nó chỉ thay đổi trong VNVR, không đổi cài đặt trên thiết bị.

## Nhận diện người và xe trên máy này

1. Ở trang **Trực tiếp**, chọn camera.
2. Trong **Bảng chi tiết**, bật **Nhận diện người và xe**.
3. Lần đầu, VNVR tải khoảng 75 MB tệp AI (cần internet một lần); thanh tiến độ hiện số MB đã tải. Không tải được thì bấm **Thử lại** sau khi kiểm tra kết nối.

Từ đó mỗi lần thấy người hoặc xe, VNVR tạo một sự kiện kèm **ảnh chụp lúc đó**. Việc nhận diện chạy hoàn toàn trên máy tính này: video không được gửi đi đâu. (Chỉ khi bạn tự thêm [câu hỏi cho nhà cung cấp AI](ai-models.md) thì ảnh của camera đó mới được gửi.) Ảnh sự kiện được lưu nguyên, không làm mờ.

Bật cho từng camera, vì mỗi camera tốn thêm sức xử lý. Nếu máy không chạy được AI, Bảng chi tiết hiện "Máy tính này chưa hỗ trợ nhận diện AI."

### AI chạy bằng card đồ họa hay CPU

Mở **Giám sát › Tổng quan** và xem mục **Chạy trên**.

Nhãn này cho biết AI đang chạy bằng gì:

- **DirectML**: card đồ họa, trên Windows.
- **CoreML**: chip của máy Mac.
- **CPU**: bộ xử lý của máy. AI vẫn nhận diện, nhưng dùng model nhẹ hơn và máy phải làm nhiều hơn.

VNVR tự chọn, bạn không phải cài đặt gì. Máy Windows không có card đồ họa phù hợp thì chạy bằng CPU.

Nếu card đồ họa gặp lỗi khi đang chạy, VNVR tự chuyển sang CPU để nhận diện tiếp. Muốn dùng lại card đồ họa, hãy cập nhật driver rồi khởi động lại máy.

Thẻ **Camera** ghi số **fps** (khung mỗi giây) và thời gian xử lý mỗi khung của từng camera. Nếu số fps giảm nhiều khi bật thêm camera, hãy tắt AI ở camera ít cần.

Muốn nhận diện thứ khác, hoặc dùng model khác cho từng camera và từng vùng: xem [Chọn AI cho từng camera](ai-models.md).

## Tra cứu biển số

**Giám sát › Tra cứu biển số** tìm trong mọi xe mà các camera có đọc biển số đã ghi nhận, trên tất cả đầu ghi.

- Nhập một phần bất kỳ của biển cũng được, ví dụ `51F` hoặc `123.45`. Đánh dấu **Cả biển gần giống** để tìm cả biển mà AI có thể đọc nhầm một ký tự, như 1 với 7 hoặc 8 với B.
- Khung giờ có thể qua nửa đêm: chọn từ 22:00 đến 05:00 để xem xe đi ban đêm.
- **Danh sách xe** lọc xe có hoặc không có trong danh sách, hoặc theo từng nhóm. Muốn theo dõi xe cần chú ý, hãy tạo một nhóm riêng cho các xe đó rồi lọc theo nhóm.
- **Tự làm mới** cập nhật trang đầu mỗi 10 giây. **Xóa bộ lọc** để bắt đầu lại.

Dữ liệu xe được giữ 30 ngày. Biển số do máy đọc nên có thể sai: hãy xem lại video trước khi kết luận. Camera chỉ có trong kết quả sau khi bạn bật đọc biển số trong cài đặt AI của camera đó.

## Quy tắc: báo khi có điều cần chú ý

Quy tắc báo khi người hoặc xe làm một việc cụ thể, không phải mỗi lần camera thấy họ. Mỗi camera có tối đa 16 quy tắc.

1. Mở cài đặt AI của camera, vào **Vùng và đường đếm** và vẽ vùng hoặc vạch.
2. Vào **Quy tắc**, thêm một quy tắc, chọn loại, vùng, thời gian và **Thời gian chạy**.
3. Bấm **Lưu**. Muốn VNVR làm gì đó khi quy tắc xảy ra, dùng khối **Hành vi** trong [Kịch bản](scenarios.md).

| Quy tắc | Báo khi | Cần biết |
|---|---|---|
| **Có người nằm** | Có người nằm trong vùng lâu hơn thời gian đặt | Vẽ vùng trên sàn, chừa giường và sofa. Dễ sót người nằm hướng về camera. |
| **Đang dùng điện thoại** | Có người đứng hoặc ngồi yên và có điện thoại bên mình, lâu hơn thời gian đặt | Cần thêm model nhận ra điện thoại ở **Cần phát hiện gì**. Cầm điện thoại đi ngang không bị tính. |
| **Xe rời khỏi vùng** | Xe đang đỗ bị đưa ra khỏi vùng | Không phân biệt được chủ xe với người lạ. Kịch bản mẫu **Trông xe máy** có thêm bước nhận diện khuôn mặt. |
| **Có người đứng sát xe** | Có người ở cạnh xe đang đỗ lâu hơn thời gian đặt | Người vừa đỗ xe không bị tính. |

Quy tắc chạy trên máy này và có thể nhầm hoặc sót. Hãy thử với camera của bạn trước khi dựa vào nó. Nếu quy tắc điện thoại hay sót, giảm thời gian xuống 5–10 giây.

Sự kiện AI dùng được ở mọi nơi khác: trang Sự kiện, [ghi theo sự kiện](recording.md) và [cảnh báo qua Telegram hoặc Zalo](telegram.md).
