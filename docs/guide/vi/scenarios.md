# Kịch bản: camera thấy, VNVR tự làm

Kịch bản nối những gì camera thấy với việc cần làm. Ví dụ: thấy người lạ ban đêm, chụp ảnh, hỏi AI xem người đó có trèo cổng không, nếu có thì phát ra loa và gửi Zalo.

Máy chạy VNVR phải đang bật thì kịch bản mới chạy.

## Bắt đầu từ một kịch bản mẫu

Mở **Kịch bản** ở cột bên trái.

1. **Kịch bản của tôi.** Công tắc ở góc thẻ bật hoặc tắt cả kịch bản. Số ở mục **Kịch bản** của cột trái là số kịch bản đang bật.
2. **Kịch bản mẫu**: người lạ ban đêm, lớp học, dùng điện thoại trong giờ làm, xe lạ ở cổng, khói hoặc lửa, chó nhảy lên sofa, có người bị ngã, trông xe máy, rời vị trí làm việc. **Kịch bản trống** chỉ có khối Bắt đầu.
3. **Kịch bản mới** cũng mở một bản vẽ trống.

Dùng mẫu thì bạn cần làm thêm ba việc:

1. Bấm khối **Bắt đầu** và chọn camera.
2. Bấm từng khối có dấu cảnh báo và điền phần còn thiếu, ví dụ nhà cung cấp AI.
3. Bấm **Chạy thử**, rồi **Lưu** và bật kịch bản.

## Màn hình vẽ

1. **Các khối.** Kéo một khối thả lên dây hoặc nền, hoặc bấm vào khối để thêm vào cuối.
2. **Đường nối.** Rê chuột vào để hiện hai nút: **+** chèn khối ở giữa, thùng rác xoá đường nối.
3. **Cài đặt của khối** đang chọn. **Bật khối này**, hoặc nút nguồn ngay trên khối, tắt riêng một khối mà không phải xoá: luồng bỏ qua khối đó và đi tiếp. Tắt khối sự kiện ngay sau Bắt đầu thì sự kiện đó không còn kích hoạt kịch bản. Nút ở góc phải trên của khối đang chọn xoá khối đó.
4. **Công tắc của cả kịch bản.**

Muốn nối hai khối, kéo từ chấm tròn dưới khối này tới khối kia. Một chấm nối được nhiều dây, và các nhánh đó cùng chạy. **Sắp xếp** xếp lại bản vẽ cho gọn.

### Khối làm kịch bản bắt đầu chạy

Khối đứng ngay sau **Bắt đầu** là sự kiện kích hoạt. Có thể đặt nhiều khối, sự kiện nào xảy ra thì chạy theo khối đó.

| Khối | Chạy khi |
|---|---|
| **Phát hiện** (Người, Xe, Chó...) | Camera thấy thứ đó. Danh sách lấy từ các model trên máy, nên [thêm model](ai-models.md) là có thêm khối. |
| **Hành vi** | Một [quy tắc AI](events-and-ai.md) của camera xảy ra, ví dụ lảng vảng, có người nằm, xe rời khỏi vùng. |
| **Đọc được biển số** | Camera đọc xong biển số của một xe. |
| **Tín hiệu từ camera** | Mất hình, che camera hoặc chuyển động, do camera hay đầu ghi báo về. |
| **Lịch chạy** | Lặp lại sau mỗi khoảng thời gian, hoặc đúng giờ vào những ngày bạn chọn. Hợp với câu hỏi cho AI, như "có khói không?". |
| **Nhận webhook** | Hệ thống khác gọi tới VNVR. Xem [Nhận webhook](#nhận-webhook). |

### Khối kiểm tra và rẽ nhánh

Mỗi kết quả đi một nhánh riêng.

| Khối | Các nhánh |
|---|---|
| **Nhận diện khuôn mặt** | Người quen, Người lạ, Không rõ mặt. Khuôn mặt chỉ được so trên máy này. |
| **Hỏi AI** | Có, Không, Không chắc. Ảnh được gửi tới nhà cung cấp AI bạn chọn. |
| **Tra danh sách xe** | Có, Không. Danh sách xe nằm ở **Giám sát › Phương tiện**. |
| **Khung giờ** | Có, Không. |
| **So sánh giá trị** | Có, Không. So sánh câu trả lời của AI, response của API, dữ liệu webhook, biển số hoặc tên người với giá trị bạn nhập. |
| **Chống lặp** | Có, Không. Mỗi camera chỉ đi nhánh Có một lần trong khoảng thời gian bạn đặt. |
| **Phát hiện** đặt ở giữa luồng | Có, Không: lúc này camera có thấy thứ đó không. |

### Khối làm việc

- **Chụp ảnh**: toàn khung hình hoặc cận cảnh, từ camera đã thấy hoặc một camera khác.
- **Gửi Telegram**, **Gửi bằng Zalo Bot**, **Gửi bằng Zalo Chat**: chọn tài khoản gửi, rồi đánh dấu từng người hoặc nhóm nhận tin. Ban đầu chưa ai được chọn, và phải có ít nhất một người hoặc nhóm mới bật được kịch bản. Chưa có tài khoản thì thêm ngay trong khối. Xem [Tài khoản gửi thông báo](telegram.md).
- **Thông báo trong ứng dụng**: hiện thông báo, có thể kèm âm thanh.
- **Phát ra loa**: đọc câu bạn viết qua loa của **Máy này**, hoặc gửi câu đó tới loa ở nơi khác bằng **API hoặc webhook**. Bấm **Nghe thử** để nghe trước.
- **Gọi API (HTTP)**: gửi request tới hệ thống khác và dùng response ở các khối sau.
- **Gửi webhook**: gửi nội dung và ảnh tới n8n, Home Assistant hoặc phần mềm của bạn theo mẫu có sẵn của VNVR.
- **Chạy Python**: chạy code của bạn trong sandbox. Chỉ có trên macOS.
- **Lưu vào Sự kiện**: hiện ở trang Sự kiện kèm ảnh.
- **Chờ**: đứng lại một khoảng thời gian rồi chạy khối tiếp theo.

Khối gửi hoặc gọi ra ngoài có thêm **Thời gian chờ phản hồi tối đa** và **Số lần thử lại khi lỗi**.

### Điền thông tin vào câu

Dưới ô nhập câu có các nút **Camera**, **Thời gian**, **Tên người**, **Biển số**, **Câu trả lời của AI**. Bấm để chèn, VNVR thay bằng thông tin thật khi chạy. Ví dụ: "Xe lạ {Biển số} ở {Camera}, {Thời gian}".

Camera cần một chút thời gian để đọc biển số. Câu có `{Biển số}` sẽ chờ tối đa 15 giây khi có xe vào hình, hoặc 5 giây với sự kiện khác. Không đọc được thì câu ghi "chưa đọc được biển số". Camera phải bật đọc biển số.

## Giờ chạy và khoảng nghỉ

Bấm khối **Bắt đầu** để đặt:

- **Khi nào**: cả ngày, hoặc theo giờ. Khung giờ qua nửa đêm cũng được, như 22:00 đến 06:00.
- **Khoảng nghỉ giữa hai lần chạy**: tính riêng từng camera, để một người đứng lâu không tạo ra hàng loạt tin nhắn.
- **Khi có sự kiện mới trong lúc đang chạy**: bỏ qua, chờ rồi chạy, hoặc chạy song song.

## Chạy thử

1. **Chạy thật** làm mọi việc một lần: phát loa, gửi tin. Kịch bản đang tắt vẫn chạy thử được. Nếu có gì gửi ra khỏi máy, VNVR hỏi trước. **Mô phỏng** chỉ cho xem đường đi, không gửi và không phát gì.
2. Khi mô phỏng, bạn chọn kết quả của từng khối kiểm tra.
3. Đường đã đi có màu xanh. Khối xong có dấu tích, khối lỗi có dấu đỏ.
4. Kết quả. Lúc đang chạy, ở đây có nút **Dừng**.

Nút **Chạy thử** trên thanh đầu trang chạy theo cách đang chọn ở đây. Mặc định là **Chạy thật**.

Tab **Lịch sử** giữ những lần chạy gần đây. Bấm một lần chạy để xem luồng đã đi nhánh nào, rồi bấm từng khối để xem **Dữ liệu vào**, **Dữ liệu ra**, ảnh và lỗi.

## Bật kịch bản

1. Những việc VNVR sẽ tự làm mà không hỏi lại.
2. Những thứ gửi ra khỏi máy, và gửi tới đâu.
3. Những mục AI của camera được bật thêm vì kịch bản cần. Tắt kịch bản thì các mục này vẫn bật.

Phần **Việc bạn cần tự làm** hiện khi còn thiếu gì đó, ví dụ chưa liên kết Zalo. Khi chưa làm, khối đó không có tác dụng.

### Khi một bước bị lỗi

VNVR báo ở biểu tượng chuông. Bấm vào thông báo để mở đúng lần chạy bị lỗi. Trong khối **Bắt đầu**, mục **Khi một bước bị lỗi**, bạn có thể chọn báo thêm qua Telegram hoặc Zalo, rồi chọn người hoặc nhóm nhận tin. Lỗi kéo dài thì báo nhiều nhất mỗi giờ một lần, và báo lại khi đã chạy được.

## Gọi API và nhận webhook

### Gọi API

1. Thêm khối **Gọi API (HTTP)**, chọn method và nhập URL. Thêm parameter, header, cách xác thực và body nếu cần.
2. Bấm vào một ô rồi chọn dữ liệu cần chèn, ví dụ `{camera}` hoặc `{plate}`. Trong JSON, đặt biến là chữ trong dấu ngoặc kép.
3. Bấm **Gửi thử để xem response**. Request được gửi thật, nên VNVR hỏi trước.
4. Ở khối phía sau, bấm vào field cần dùng trong response, hoặc nhập `{reply.ten.field}`.

Mã 2xx đi nhánh **Thành công**, còn lại đi nhánh **Thất bại**. Nhánh Thất bại vẫn đọc được response, ví dụ `{reply.error.message}`. Hệ thống báo lỗi kèm mã 200 thì dùng khối **So sánh giá trị** để xét field.

**Chấp nhận certificate self-signed** chỉ dùng được với địa chỉ trong mạng nội bộ.

### Nhận webhook

1. Đặt khối **Nhận webhook** ngay sau **Bắt đầu** và sao chép URL. URL có khoá bí mật: ai có URL đều kích hoạt được kịch bản.
2. Lưu và bật kịch bản. Port nhận webhook chỉ mở khi có kịch bản như vậy đang bật.
3. Chạy lệnh mẫu trong khối để gọi thử. Bấm **Lấy lần gọi gần nhất** để chọn field từ dữ liệu thật.

VNVR chỉ nhận từ máy này và mạng nội bộ, qua HTTP hoặc HTTPS. HTTPS dùng certificate self-signed, nên bên gọi phải chấp nhận certificate đó. Muốn gọi từ internet, hãy đi qua tunnel hoặc VPN, không mở port trên router.

## Chạy Python

Khối **Chạy Python** chỉ dùng được trên macOS. Code chạy trong sandbox: không đọc được file khác, mật khẩu hay dữ liệu của VNVR, và không vào được mạng nội bộ.

1. Viết hàm `run(data)`. Giá trị trả về dùng được ở các khối sau. Hoặc bấm **Nhập project từ GitHub** và dán URL của một project công khai.
2. Thêm dữ liệu code cần dùng, và package từ pypi.org nếu có.
3. Code cần internet thì chọn **Chỉ các trang này** rồi ghi tên trang. **Mọi trang** kém an toàn hơn.
4. Bấm **Đọc và xác nhận**. Đọc hết code và các dấu hiệu đáng ngờ VNVR chỉ ra, rồi mới cho phép chạy. Đổi code, package, trang được phép hoặc quyền dùng ảnh thì phải xác nhận lại.
5. Bấm **Cài đặt**. Lần đầu VNVR tải Python, khoảng 23 MB.

Project từ GitHub được giữ ở đúng một commit. **Kiểm tra bản mới** cho xem từng dòng thay đổi trước khi dùng.

Code không có dấu hiệu đáng ngờ vẫn có thể độc hại. Những gì bạn đưa vào có thể bị gửi tới các trang bạn cho phép, và file code ghi ra không được mã hoá. Bạn chịu trách nhiệm về code mình cho chạy.

## Phát hiện người bị ngã

Có hai kịch bản mẫu. Cả hai đều gửi ảnh cho nhà cung cấp AI bạn chọn.

| Mẫu | Khi nào hỏi AI | Số ảnh mỗi ngày, một camera |
|---|---|---|
| **Có người bị ngã** | Mỗi phút | Khoảng 1.440 |
| **Có người bị ngã (lọc trên máy)** | Khi máy thấy có người nằm, và mỗi 10 phút | Từ khoảng 144, dễ sót hơn |

Với mẫu lọc trên máy, hãy vẽ vùng trên sàn, chừa giường và sofa, rồi thêm quy tắc **Có người nằm** cho camera.

Đừng chỉ dựa vào kịch bản này để chăm sóc người có nguy cơ bị ngã: cả AI lẫn quy tắc đều có lúc bỏ sót.

## Chia sẻ kịch bản

- Nút **Chia sẻ** trên thẻ hoặc trong màn hình vẽ lưu kịch bản thành tệp JSON, hoặc sao chép dạng văn bản. Camera, người, cuộc trò chuyện, địa chỉ và khoá không có trong tệp. Hãy đọc lại những gì bạn đã viết trước khi gửi đi.
- **Nhập** mở tệp của người khác. Kịch bản nhập vào luôn ở trạng thái tắt. Chọn lại camera, tài khoản và địa chỉ, xem từng khối rồi mới bật.

## Giọng đọc

Mặc định VNVR dùng giọng của máy. Muốn giọng tự nhiên hơn, mở **Giọng đọc** trong khối **Phát ra loa** và nhập khoá Azure Speech hoặc Google Cloud của bạn. Khi đó câu cần đọc được gửi tới dịch vụ đó. Mỗi khối có thể đặt riêng giọng, tốc độ và âm lượng. Dịch vụ lỗi thì giọng của máy đọc thay.

## Kịch bản và giám sát khác nhau thế nào

[AI của camera](events-and-ai.md) quyết định camera **nhìn thấy gì**. Kịch bản quyết định **làm gì tiếp theo**.

- Tắt AI của camera, hoặc tạm ngừng giám sát, thì các khối phát hiện không chạy nữa. Khi tạm ngừng giám sát, không kịch bản nào tự chạy.
- Cảnh báo bạn đặt ở camera vẫn gửi riêng. Nếu cảnh báo và kịch bản cùng gửi vào một cuộc trò chuyện, bạn nhận hai tin.

## Dùng cho đúng

- AI có thể nhầm. Đừng để kịch bản tự kết luận về một người: hãy gửi ảnh cho người phụ trách xem. Câu phát ra loa nên nhắc chung, không chỉ đích danh ai.
- Báo cho những người có thể bị ghi hình, nhất là ở lớp học và nơi làm việc, và làm đúng quy định nơi bạn ở.
- Kịch bản khói hoặc lửa không thay được thiết bị báo cháy.
- Kịch bản và cài đặt AI được mã hoá trên máy này. Bản [sao lưu VNVR](backup.md) có kèm theo.

Mỗi máy có tối đa 50 kịch bản, mỗi kịch bản tối đa 60 khối. VNVR chưa phát được qua loa của camera và chưa phát được file âm thanh.

## Khi gặp lỗi

| Thấy | Làm gì |
|---|---|
| Kịch bản đang bật nhưng không chạy | Xem khối Bắt đầu có báo AI đang tắt không, giám sát có đang tạm ngừng không, và khung giờ có đúng không. |
| **Có camera chưa được thiết lập** | Bấm vào dòng đó để bật những mục camera còn thiếu. |
| Biển số luôn trống | Bật đọc biển số cho camera. Camera phải nhìn rõ biển và đặt gần đường xe đi. |
| Loa không phát | Bấm **Nghe thử** trong khối. Kiểm tra âm lượng của máy chạy VNVR, không phải máy bạn đang xem từ xa. |
| Không nhận được tin Zalo hoặc Telegram | Mở tài khoản đó ở **Cài đặt › Thông báo**, bấm **Lưu và gửi thử**, rồi xem lỗi trong **Lịch sử**. |
| Nhận quá nhiều tin | Tăng **Khoảng nghỉ giữa hai lần chạy** hoặc **Xuất hiện trong bao lâu**, hoặc thêm khối **Chống lặp**. |
| `curl` tới webhook trả về `"started": 0` | Kịch bản đang ngoài khung giờ hoặc đang trong khoảng nghỉ. |
