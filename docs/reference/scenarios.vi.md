[English](scenarios.md) · **Tiếng Việt**

# Kịch bản

Kịch bản là một bản vẽ: Bắt đầu, một sự kiện, rồi các khối kiểm tra rẽ nhánh và các hành động. Mã nguồn: `core/internal/flows` (bộ chạy), `core/internal/app/flows.go` (camera, lưu trữ, RPC), `ui/src/lib/flows` và `ui/src/components/flows` (màn hình vẽ).

## Cách hoạt động

```
camera ── vnvr-ai ── ai.Manager ──┬─ FlowAppear   có vật vào hình, có ảnh rõ hơn, đã rời đi
                                  ├─ FlowTracks   biển số đọc được khi xe còn trong hình
                                  ├─ flowPlate    biển số cuối cùng
                                  └─ flowFace     người quen, người lạ
sự kiện từ camera / đầu ghi ──────── flowEvent
Engine.Tick ──────────────────────── thời gian giữ, chu kỳ
                                         │
                                    flows.Engine: khớp khối sự kiện, giãn cách, khung giờ, đang bận
                                         │
                                    một lượt chạy: từng khối một, các nhánh chạy song song
                                         │
                                    flows.Deps (core/internal/app/flows.go): ảnh, nhà cung cấp AI, chat, loa, webhook, sự kiện
```

- **Bộ chạy không biết camera, mạng hay cơ sở dữ liệu.** Mọi thứ bên ngoài đi qua `flows.Deps`, nên test chạy được với bản giả và đồng hồ giả.
- **Core và trình vẽ đều biết các khối.** `blocks` trong `flow.go` và `SHAPES` trong `graph.ts` liệt kê đầu ra của từng khối và phải khớp nhau. Core quyết định cuối cùng: kịch bản được kiểm tra lại khi lưu và khi bật.
- **Hai công tắc.** Công tắc AI của camera quyết định có nhìn hay không: khi tắt, camera không được phân tích và các câu hỏi riêng của camera gửi nhà cung cấp AI cũng dừng. Công tắc của kịch bản quyết định làm gì với kết quả. Khi bật kịch bản, app đề nghị bật những gì camera còn thiếu (`needs`); khi tắt thì các mục đó vẫn bật.
- **Chạy thử là chạy thật.** `flows.run` dùng đúng đoạn mã của sự kiện thật, với ảnh chụp ngay lúc đó. Chỉ `flows.try` là không làm gì.

| Ở đâu | Nội dung |
|---|---|
| `core/internal/flows/flow.go` | Định dạng, giới hạn, `Normalize`, `Problems` |
| `core/internal/flows/engine.go` | Sự kiện, lượt chạy, chờ khuôn mặt và biển số, tiến độ |
| `core/internal/speech` | Đọc thành tiếng trên từng hệ điều hành |
| `core/internal/pybox` | Sandbox, Python và package của khối `python` |
| `core/internal/app/flows.go` | Lưu trữ, RPC, `Deps`, `needs` và `sends`, lịch sử |
| `ui/src/lib/flows/graph.ts` | Bản vẽ: nối, chèn, sắp xếp, các bước kiểm tra cho trình vẽ |
| `ui/src/lib/flows/blocks.ts` | Tên, biểu tượng và dòng mô tả của khối |
| `ui/src/lib/flows/flows.svelte.ts` | Trạng thái trình vẽ, hoàn tác, lưu, theo dõi lượt chạy |
| `ui/src/lib/flows/templates.ts` | Kịch bản mẫu |
| `ui/src/lib/flows/share.ts` | Kịch bản dưới dạng tệp để chia sẻ |
| `ui/src/components/flows/` | Trang, bản vẽ, danh sách khối, cài đặt của khối |
| `ui/src/core/mock/flows.ts` | Core giả lập (`pnpm dev:mock`) |

## Thêm một khối

1. `flow.go`: loại khối, mục trong `blocks`, các trường trong `Cfg`, giới hạn của chúng trong `Normalize` và `Problems`.
2. `engine.go`: việc khối làm, trong runner. Thứ gì nằm ngoài bộ chạy thì thêm một hàm vào `Deps` và viết ở `app/flows.go`.
3. Nếu khối gửi gì ra khỏi máy, thêm vào `flowSends` để app hỏi trước khi bật. Nếu camera phải bật sẵn thứ gì, thêm vào `flowNeeds`.
4. `types.ts`, rồi `SHAPES`, `blocks.ts`, biểu mẫu trong `FlowBlockForm.svelte`, `FIELDS` trong `share.ts` và core giả lập.
5. Test trong `flows_test.go` và `flows.spec.ts`, bảng bên dưới, và `ui/locales/vi.json`.

## Định dạng

`Flow {id, name (≤ 60), icon?, on, nodes: [{id, type, x, y, cfg}], edges: [{id, from, port, to}], updated}`. Tối đa 50 kịch bản, mỗi kịch bản 60 khối và 120 dây, câu chữ ≤ 1000 ký tự. Đúng một `start`, không có vòng lặp. Một đầu ra có thể nối nhiều dây: tất cả đều chạy.

| `type` | `cfg` | Đầu ra | Tác dụng |
|---|---|---|---|
| `start` | `cams` (≤ 64), `rest` s, `busy: skip\|queue\|both`, `from`, `to`, `alarm: tele\|zalo\|zchat`, `identity?` | out | Điểm bắt đầu duy nhất. `rest` tính riêng từng camera; không có giờ là cả ngày. `alarm`: xem phần Khi chạy |
| `see` | `class`, `zone?`, `hold` s | yes, no | Ngay sau Bắt đầu: là sự kiện (chỉ `yes`). Ở phía sau: lúc này có thấy không? |
| `behave` | `rule`, `zone?` | yes | Sự kiện: một quy tắc AI của camera: `loiter`, `line_cross`, `crowd`, `parked`, `left_zone`, `near_vehicle`, `lying`, `using_phone`. `zone` là vùng hoặc vạch của quy tắc |
| `plate` |  | yes | Sự kiện: đọc được biển số |
| `device` | `kind: loss\|tamper\|motion` | yes | Sự kiện do camera hoặc đầu ghi báo |
| `clock` | `every` s, hoặc `at` "HH:MM" và `days?` (0 là Chủ nhật; không có: mỗi ngày) | yes | Sự kiện: theo chu kỳ hoặc đúng giờ đó. Máy ngủ qua giờ thì không chạy bù |
| `call` | `key` (24–64 ký tự `A-Za-z0-9_-`), `pick?` | yes | Sự kiện: hệ thống khác gọi tới máy này; xem mục Nhận webhook |
| `face` | `people?`, `wait` s | known, stranger, unsure | So sánh trên máy này; `unsure` khi hết giờ mà chưa thấy rõ mặt |
| `ask` | `service`, `question`, `fail` | yes, no, unsure | Gửi ảnh tới nhà cung cấp AI; `fail` là nhánh đi khi lỗi hoặc hết lượt trong ngày |
| `list` | `group?` | yes, no | Biển số có trong danh sách xe không? |
| `hours` | `from`, `to` | yes, no | Giờ địa phương, có thể qua nửa đêm |
| `snap` | `cam?`, `object` | out | Chụp ảnh cho các khối sau dùng |
| `zalo`, `tele`, `zchat` | `identity` (tài khoản gửi), `chats` (ít nhất một; trống: không ai nhận và không bật được kịch bản), `text`, `picture` | out | Gửi tin nhắn. Xem Tài khoản gửi tin |
| `notice` | `text`, `loud` | out | Báo trong app |
| `hook` | `url`, `text?`, `picture` | out | Webhook `vnvr.scenario` |
| `http` | `method`, `url`, `query?`, `headers?`, `auth?: bearer\|basic` với `user`, `secret`, `body?: json\|text` (`raw`) hoặc `form\|multi` (`fields`), `picture?`, `pick?`, `selfSigned?` | yes, no | Yêu cầu do người dùng tự đặt; xem mục Gọi API |
| `python` | `code`, `key`, `fields?`, `picture?`, `internet?` kèm `hosts` (`*`: mọi trang), `packages?`, `repo?` | yes, no | Code của người dùng, chạy trong sandbox; xem mục Chạy Python |
| `cond` | `left: data\|answer\|reply\|status\|person\|plate\|camera`, `op: is\|not\|has\|hasnot\|more\|less\|empty\|filled`, `value`, `pick?` (giá trị nào trong `reply` hoặc `data`) | yes, no | So sánh dữ liệu đã có. Không phân biệt hoa thường; `more` và `less` cần số |
| `mark` | `label` | out | Lưu sự kiện `other` kèm ảnh; sự kiện này không làm kịch bản nào chạy |
| `speak` | `where: computer\|remote`, `url`, `text`, `volume` %, `voice?`, `rate?` (50–200 %) | out | Loa của máy này, đọc bằng giọng đã chọn (xem mục Giọng đọc), hoặc webhook `vnvr.scenario` có `speak: true` |
| `once` | `gap` s | yes, no | Mỗi camera chỉ đi `yes` một lần trong `gap`, còn lại đi `no`. Đếm trong bộ nhớ: khởi động lại thì đếm lại từ đầu. Chạy thử luôn đi `yes` và không tính |
| `wait` | `secs` | out | Lượt chạy đứng chờ rồi đi tiếp |
| `end` |  |  | Kết thúc nhánh; không bắt buộc |

Khối gọi ra ngoài (`ask`, `snap`, `zalo`, `tele`, `zchat`, `hook`, `http`, `python`, `speak` với `remote`) có thêm `limit`, số giây tối đa cho một lần thử (0: theo giới hạn của dịch vụ), và `retry`, số lần thử lại khi lỗi (cách nhau 3 giây).

Các con số do người dùng tự chọn: core chỉ từ chối số vô lý (âm, bằng 0 ở chỗ bắt buộc có thời gian, quá 366 ngày hoặc 1000 lần thử), âm lượng trên 100 % và tốc độ ngoài 50–200 %. Tin nhắn có phản hồi quá chậm có thể bị gửi hai lần.

Câu chữ dùng được `{camera}`, `{time}`, `{person}`, `{plate}`, `{answer}`, `{reply}` và `{status}` (của khối `http` hoặc `python` gần nhất phía trước; `python` không có status), `{data}` (dữ liệu bên gọi gửi tới khối `call`). `{reply.data.0.name}` và `{data.door}` là một giá trị trong toàn bộ JSON, không phụ thuộc `pick`; không có thì để trống.

Khi luồng không bắt đầu bằng sự kiện `plate`, khối `list` và câu có `{plate}` sẽ chờ camera đọc biển số: tối đa 15 giây sau khi xe vào hình, 5 giây với sự kiện khác (không chờ với `clock`). Biển của xe đỗ sẵn không bị nhận nhầm là xe vừa đến. Khi đó `needs` có thêm `plates`. Biển số hoặc người không rõ được ghi là “chưa đọc được biển số” hoặc “người chưa nhận ra”. `speak` đọc biển số từng ký tự.

Khối có thể có `off: true` (trừ Bắt đầu và Kết thúc). Khối sự kiện đang tắt thì không kích hoạt gì. Khối khác bị bỏ qua: luồng đi tiếp theo đầu ra thứ nhất (`face`: `stranger`, `list`: `no`), và bước đó có `skip: true`. Khối đang tắt không tính vào `needs` và `sends`.

Kịch bản chưa xong vẫn lưu được nhưng không bật được. `problems` có `{node?, code, field?, port?, warning?}`: `no_camera`, `no_event`, `not_an_event`, `event_inside`, `unreachable`, `empty`, `zone_many_cameras` (chọn vùng thì chỉ được một camera), `bad_json` (nội dung của khối `http`), `event_off` (mọi khối có thể kích hoạt đều đang tắt), `no_action`, `open_branch` (chỉ cảnh báo).

## Gọi API

`core/internal/flows/api.go` dựng yêu cầu, `API` trong `app/flows.go` gửi đi.

- Dữ liệu tự động chèn được vào địa chỉ (đã mã hoá ký tự), giá trị query parameter, header, form field và body. Trong JSON, `"{reply.id}"` có ngoặc kép là chữ; `{reply.id}` không ngoặc kép thì giữ nguyên kiểu (số, true, danh sách, đối tượng; `null` khi chưa biết); `{picture}` là ảnh dạng base64, chỉ dùng trong JSON. `multi` gửi ảnh thành tệp `picture`. Tên máy chủ không được chứa dữ liệu tự động.
- Mã 2xx đi theo `yes`. Mã khác, không kết nối được hoặc phản hồi quá chậm đi theo `no`, lý do ghi trong bước chạy. Kết quả luôn được giữ, nên các khối sau `no` vẫn dùng được `{reply.error.message}`. Lỗi được báo kèm mã 200 thì xét bằng `cond` (`left: reply`, `pick: success`).
- `pick` là đường dẫn trong kết quả JSON (`data.0.name`); không có giá trị đó thì để trống. `{reply}` giữ tối đa 4000 ký tự.
- Không đặt `limit` thì mỗi lần gọi tối đa 20 giây. Không đi theo chuyển hướng sang máy chủ khác, để khoá trong header không bị gửi nhầm nơi.
- `GET` không gửi body.
- Với `https`, chứng chỉ phải hợp lệ. `selfSigned` chấp nhận mọi chứng chỉ, nhưng khi đó chỉ kết nối tới địa chỉ nội bộ: trên internet, kẻ đứng giữa có thể đọc được khoá.

## Nhận webhook

`core/internal/flows/call.go` tìm kịch bản, `app/flowcalls.go` mở cổng nhận.

- `http(s)://<máy này>:<cổng>/hook/<key>` với `GET`, `POST` hoặc `PUT`. Một cổng nhận cả HTTP và HTTPS, phân biệt bằng byte đầu tiên. Chứng chỉ tự ký, lưu ở `<data>/calls`.
- Cổng (8485, đổi bằng `flows.calls.set`) chỉ mở khi có kịch bản đang bật có khối `call` ngay sau Bắt đầu. Chỉ trả lời chính máy này và mạng nội bộ. Từ internet thì dùng tunnel hoặc reverse proxy có HTTPS riêng, chuyển tiếp về địa chỉ này.
- `{data}` là nội dung gửi tới, tối đa 256 KB, giữ 4000 ký tự. Form, hoặc query parameter khi không có body, được đổi thành JSON. `pick` giống khối `http`.
- Trả lời: `202 {"ok":true,"started":n}` (`n` bằng 0 khi ngoài giờ hoặc đang nghỉ), `404` sai khoá hoặc kịch bản đang tắt, `405`, `413`, `503` khi AI tạm dừng.
- Chạy một lần cho mỗi camera của kịch bản, giống `clock`.
- Bật kịch bản này cần `accept: true`; `sends` có thêm `call`. Khoá không được ghi vào tệp chia sẻ; khối nhập vào hoặc nhân đôi có khoá mới.

## Chạy Python

Code định nghĩa hàm `run(data)`. `data` chứa các `fields` (giá trị chỉ gồm một biến thì giữ nguyên kiểu JSON) và, khi bật `picture`, ảnh JPEG dạng bytes ở `data["picture"]`. Giá trị return phải chuyển được sang JSON và là `{reply}` cho các khối sau; nội dung print là log. Exception, hết giờ hoặc vượt giới hạn thì đi theo `no`. Giá trị không bao giờ được chèn thẳng vào code.

**Sandbox (macOS, `box_darwin.go`).** Cấm tất cả, rồi chỉ mở: đọc Python và package của khối, đọc ghi thư mục riêng của khối `<data>/python/blocks/<key>/files`, và một port nội bộ. Không có file khác, Keychain, tiến trình khác và tham số của chúng, chạy chương trình khác, dịch vụ hệ thống, hay mã máy từ thư mục riêng. Thư mục được giữ giữa các lượt chạy, bị xoá ở lần khởi động kế tiếp sau khi khối không còn, và **không được mã hoá**. Mỗi lần VNVR khởi động, một bài thử cố thoát ra ngoài trước khi code của người dùng được chạy; chỉ cần một cách thoát được thì không code nào chạy.

**Internet (`proxy.go`).** Port nội bộ là proxy dành riêng cho lượt chạy đó, có mật khẩu. Nó chỉ cho HTTP và HTTPS tới `hosts` cùng subdomain, và không bao giờ tới địa chỉ private, loopback hay link-local, xét theo địa chỉ thật sự kết nối tới. Không bật `internet` thì không có proxy. Code bỏ qua cấu hình proxy thì không kết nối được đâu cả.

**Xác nhận.** `python.agree` lưu hash của code, package, `internet`, `hosts`, `picture` và project (commit và sum); core so lại trước mỗi lượt chạy và mỗi lần chạy thử. Đổi bất kỳ mục nào trong số này thì phải xác nhận lại. Đổi `fields` thì không. Vì vậy kịch bản nhập từ ngoài, hoặc được chạy qua MCP, không thể chạy code mà chưa ai ở đây đọc. Bản sao lưu khôi phục cũng không mang theo xác nhận (`consents` trong `backup/service.go`). Màn hình soạn chỉ ra dấu hiệu đáng ngờ (`ui/src/lib/flows/python.ts`): ký tự ẩn, đoạn mã hoá dài, code tạo ra lúc chạy, nơi chứa dữ liệu riêng, trang chưa được phép. Chúng giúp đọc code và **không chứng minh điều gì**: code không có dấu hiệu nào vẫn có thể độc hại.

**Thư mục.** Code ghi được trong `files` nhưng không xoá hay thay được chính thư mục đó: một liên kết đặt vào chỗ của nó sẽ mở nơi nó trỏ tới cho lần chạy sau. Core cũng thay liên kết nếu thấy ở đó.

**Cài đặt.** Python lấy từ python-build-standalone khi người dùng bấm, đối chiếu SHA-256 trong `manifest.json`. Package lấy từ pypi.org theo tên, bản dựng sẵn (`--only-binary`), do pip cài bên trong sandbox. VNVR không đánh giá package làm gì.

**Project từ GitHub (`repo.go`).** `repo` là `{name, commit, sum, ref?, dir?}`. `python.repo` nhận URL của project, branch, tag, thư mục hoặc file công khai, tải đúng một commit từ codeload.github.com và hiện các file; chưa chạy gì. Kịch bản lưu commit và SHA-256 của toàn bộ file được giữ. Bản mới chỉ vào khi người dùng chủ động kiểm tra, xem phần thay đổi và xác nhận lại. Liên kết, mã máy, Python đã biên dịch và code không phải UTF-8 bị bỏ qua (`out`), vì không ai đọc được chúng làm gì. Trong sandbox, các file này chỉ đọc được, không sửa được và không nạp được như mã máy; sau mỗi lần khởi động chúng được đối chiếu với sum một lần. `python.install` tải project còn thiếu theo commit và từ chối nếu file khác đi. Thư mục được dùng, cùng `src` bên trong, đứng đầu đường dẫn import. `from vnvr import script` chạy một file như lệnh: `script("cli.py", "arg")` trả về nội dung in ra, dạng giá trị nếu đó là JSON. Script bắt đầu ở thư mục riêng của khối, không phải thư mục project. Package được điền từ `requirements.txt`, nếu không có thì từ `pyproject.toml`. Giới hạn: tải 30 MB, giải nén 100 MB, 6000 file, 2 MB `.py`. Không hỗ trợ project riêng tư, submodule và file LFS.

**Giới hạn.** 60 giây nếu không đặt `limit`, bộ nhớ 1 GB, thư mục 500 MB, kết quả 1 MB, 16 KB cuối của log, 2 khối cùng lúc, 30 package, 30 trang, 50.000 byte code.

## Khi chạy

- Cùng lúc tối đa 80 lượt chạy; sự kiện đến thêm bị bỏ. Trong đó 16 khối làm việc cùng lúc, không tính `wait`. Mỗi lượt tối đa 15 phút cộng thời gian đã đặt cho các khối (`wait`, `limit`, `retry`).
- Tắt hoặc xoá kịch bản thì các lượt đang chạy dừng lại, trừ lượt chạy thử.
- Khối bị lỗi được báo ở biểu tượng chuông, có âm thanh (`flowfails.go`): báo ngay, sau đó tối đa mỗi giờ một lần kèm số lần lỗi ở giữa, và một lần khi đã hoạt động lại. `alarm` gửi thêm đến mọi cuộc trò chuyện của tài khoản `identity`, trừ khi chính dịch vụ đó bị lỗi; tin nhắn có tên kịch bản, khối và camera, không có lý do. Chạy bằng tay thì không báo.
- `busy` quyết định sự kiện mới trên cùng camera lúc đang chạy: bỏ qua, chờ, hoặc chạy song song.
- AI đang tạm dừng thì không kịch bản nào bắt đầu, trừ `flows.run`.
- Kết quả phát hiện lấy từ cài đặt AI của chính camera, kịch bản không thêm bộ phát hiện riêng. Cảnh báo của camera và kịch bản cùng làm việc trên một lần phát hiện.
- Hành động lỗi được ghi vào lịch sử; các khối sau vẫn chạy.
- Mỗi bước có `from` (khối trước nó), `data` (`camera`, `time`, `class`, `rule`, `person`, `plate`, `answer`, `reply`, `status`, và `text` là nội dung đã gửi, mỗi mục tối đa 300 ký tự; khối `http` và `call` có thêm `body` là toàn bộ dữ liệu nhận được, tối đa 16.000 ký tự; không bao giờ có địa chỉ) và `picture: true` khi có ảnh. Ảnh của 20 lượt gần nhất chỉ giữ trong bộ nhớ, lấy bằng `flows.picture`.
- `needs` cho biết camera còn thiếu gì: `ai`, `model`, `kind`, `rule`, `plates`, `people`, `camera`, hoặc `module` (đang tắt cho cả máy, không có `cam`).

## RPC (chỉ trong máy này)

| Phương thức | Tham số → kết quả |
|---|---|
| `flows.list` | → `{flows: FlowState[], paused, sealed}`; `FlowState` là kịch bản kèm `problems`, `needs`, `sends`, `lastRun?`. Giao diện web nhận chuỗi thay thế cho `secret` và giá trị của header, parameter, field có tên như khoá; gửi lại chuỗi đó thì giá trị cũ được giữ |
| `flows.save` | `{flow, accept?}` → `FlowState`; không có `id` là tạo mới |
| `flows.turn` | `{id, on, accept?}` |
| `flows.remove` / `flows.runs` | `{id}` / `{id}` → `{runs}`, mới nhất trước |
| `flows.try` | `{flow, event?, answers?}` → `{steps}`: đi thử theo bản vẽ, không làm gì thật |
| `flows.run` | `{flow, event?, cam?, plate?, data?, accept?, assume?}` → `{run}`: chạy một lần ngay trên `cam`, dù kịch bản bật hay tắt, đã lưu hay chưa. Các khối làm việc thật. Khối `see` ngay sau Bắt đầu sẽ nhìn qua camera tối đa 30 giây và dừng lượt chạy nếu không thấy; `assume: true` là coi như đã thấy. Sự kiện khác coi như vừa xảy ra. Bị từ chối ngay nếu AI của camera chưa thể phát hiện thứ đó |
| `flows.picture` | `{run, node}` → `{jpeg?}`: ảnh mà khối dùng để đi tiếp, rộng tối đa 960; không có khi không còn giữ |
| `flows.send` | `{cfg, values?, cam?, accept: true}`: gửi thật một lần yêu cầu của khối `http` với dữ liệu mẫu (`reply` và `data` là chuỗi JSON) → `{status, body, cut?, ms, sentUrl, sentBody?}`, kể cả khi trả về 4xx, 5xx |
| `python.get` | `{cfg}` → `{supported, installed, ready, noProject?, agreed, version, size, state?, received?, total?, error?, detail?}` |
| `python.agree` | `{cfg, accept: true}`: người dùng đã đọc code này → như trên |
| `python.install` | `{cfg, accept: true}`: cài Python nếu thiếu, rồi các package, chạy nền → như trên |
| `python.repo` | `{key, url}`: tải project về để xem → `{repo, file?, files: [{path, size, text?, out?}], packages?, skipped?}` |
| `python.files` | `{cfg}`: các file của `repo` → như trên |
| `python.try` | `{cfg, values?, cam?, accept: true}`: chạy một lần code đã xác nhận → `{result?, log?, error?, ms}` |
| `flows.calls` | `{key?}` → `{port, addresses, open, wanted, error?: "busy", last?: {at, body}}`, `last` là lần gọi gần nhất bằng khoá này từ khi mở; thử mở lại nếu cổng từng bị chiếm |
| `flows.calls.set` | `{port}` (1024–65535) → như trên |
| `flows.stop` | `{run}`; việc đã làm thì không hoàn lại |
| `flows.speak` | `{text, volume, voice?, rate?}`: đọc ngay trên máy này. `{instead?}`: lý do giọng của máy đọc thay (`key`, `nokey`, `service`) |
| `speech.get`, `speech.set` | `{voice, rate}` dùng chung cho cả app |
| `speech.key.set` | `{service: azure\|google, key, region?, accept}`: thử trước rồi cất vào vault; khoá rỗng là gỡ |
| `speech.voices` | `{service}`: các giọng cho ngôn ngữ của app |

Kịch bản đang bật mà gửi gì ra ngoài (`sends`: `ask`, `zalo`, `tele`, `zchat`, `hook`, `http`, `python`, `speak` với `remote` hoặc giọng trực tuyến) thì phải có `accept: true`, nếu không trả `1200`. Nhà cung cấp AI đang được kịch bản dùng thì không xoá được. Thông báo: `flows.changed {id}`, và `flows.progress {run, flow, cam, test?, node?, step?, end?, done?}` khi một khối bắt đầu (`node`), xong (`node`, `step`) và khi cả lượt kết thúc (`end`).

## Tài khoản gửi tin

- `zalo`, `tele` và `zchat` gửi bằng một tài khoản trong Cài đặt, Thông báo (`notify.identity.*`, xem `local-rpc.vi.md`). `zchat` là Zalo Chat: tài khoản Zalo cá nhân, qua thư viện không chính thức zca-js.
- `identity` trống (kịch bản của bản cũ) nghĩa là bot duy nhất của bản đó, id `telegram` hoặc `zalo`; không bao giờ tự dùng tài khoản khác. `zchat` bắt buộc có `identity`.
- Kịch bản gửi được kể cả khi tài khoản tắt cảnh báo. Gỡ tài khoản đang được dùng cần `accept: true`; các khối đó báo lỗi cho tới khi chọn tài khoản khác.
- Giao diện chọn sẵn tài khoản khi loại đó chỉ có đúng một.

## Chia sẻ

Kịch bản được chuyển cho nhau dưới dạng JSON: `{vnvr: "scenario", version: 1, name, icon, nodes, edges}`. `ui/src/lib/flows/share.ts` ghi và đọc tệp này, và biết mỗi khối được phép có gì trong tệp. Camera, vùng, người, nhóm xe, nhà cung cấp AI, cuộc trò chuyện, địa chỉ và phần còn lại của yêu cầu API (có thể chứa khoá) thuộc về từng máy: không ghi ra và cũng không đọc vào, nên tệp của người lạ không thể khiến kịch bản gửi gì tới địa chỉ của họ, trừ khi qua code Python mà người ở đây đã đọc và xác nhận. Kịch bản nhập vào ở trạng thái tắt và chưa lưu. Code của khối `python` đi nguyên văn, kèm package và các trang, nhưng giá trị tự gõ bị bỏ lại và khối nhận `key` mới; code chỉ chạy sau khi người ở đây xác nhận. Khối của phiên bản VNVR mới hơn bị từ chối kèm lý do đó.

## Mã hoá

Các cài đặt có khoá bắt đầu bằng `ai.` hoặc `flows.` được lưu bằng AES-GCM; khoá `settings/key` nằm trong kho khoá của hệ điều hành và đi kèm bản sao lưu VNVR. Phiên bản cũ hơn không đọc được. File model không được mã hoá.

## Test

```bash
cd core && go test -race ./internal/flows ./internal/speech ./internal/pybox && go test -run 'Flow|Python' ./internal/app
cd core && VNVR_TEST_PYPI=1 go test -run PyPI ./internal/pybox   # cài từ pypi.org
cd ui && pnpm vitest run src/lib/flows src/core/mock/flows.spec.ts
```

## Giọng đọc

`core/internal/speech`. Một giọng là `computer` (macOS `say`, giọng của Windows, `spd-say` trên Linux), `azure:<tên>` hoặc `google:<tên>`; hai loại sau dùng khoá của chính người dùng. Khi chưa chọn, giọng là Hoài My của Azure (`vi-VN-HoaiMyNeural`; tiếng Anh: Ava) nếu đã có khoá Azure, không thì `computer`. Âm thanh trả về là WAV; 24 câu gần nhất được giữ trong bộ nhớ. Dịch vụ lỗi thì giọng của máy đọc thay.

Microsoft Edge đọc trang web bằng đúng các giọng này, nhưng dịch vụ đó chỉ mở cho Edge, nên VNVR dùng Azure Speech.

## Giới hạn

- `speak` chỉ đọc câu chữ, chưa phát file âm thanh. Khi cả giọng trực tuyến lẫn giọng của máy đều không đọc được ngôn ngữ đó, bước này báo lỗi và ghi rõ lý do.
- `lying` xét hình dáng khung người (rộng ít nhất bằng cao), nên người ngủ trong vùng cũng bị tính. Đo quy tắc ở mức 5 giây trên 70 clip của bộ UR Fall Detection: báo 24/30 clip ngã, 0/24 clip sinh hoạt không có ai nằm, 2/16 clip có người chủ động nằm xuống. Các clip kết thúc khoảng một giây sau khi ngã nên hình cuối được giữ thêm 8 giây; người thật còn cử động nên số liệu thực tế sẽ khác. Quy tắc bỏ sót người nằm hướng về phía camera; vì vậy mẫu “lọc trên máy” vẫn hỏi thêm mỗi 10 phút.
- `using_phone` cần hai điều cùng lúc: điện thoại nằm trong khung của một người, do bất kỳ model nào trả về `phone`, và người đó đứng hoặc ngồi yên trong vùng suốt `seconds` (15). Bước đi một bước là tính lại từ đầu, nên cầm điện thoại đi ngang không bị tính. Điện thoại có thể bị che tối đa 4 giây; sau khi đã báo, chỉ báo lại cùng một người khi 30 giây liền không thấy điện thoại. Điện thoại nằm một chỗ không có ai trong 5 giây thì được bỏ qua; điện thoại đặt trước mặt người đang ngồi thì chưa phân biệt được với đang cầm. Đo trên video sinh hoạt trong nhà của bộ Charades (480p, mức 15 giây): báo 9/40 clip có người dùng điện thoại từ 15 giây (8/9 clip mà model thấy điện thoại đủ lâu), 0/30 clip không có điện thoại, 0/25 clip có người cầm điện thoại đi lại (model chỉ thấy điện thoại trong 9 clip này, lâu nhất khoảng 2 giây). Quy tắc chỉ tốt bằng model nhận ra điện thoại: ở phần lớn clip bị sót, model thấy điện thoại chưa đủ 15 giây.
- `left_zone` không phân biệt được chủ xe với kẻ trộm: chỉ khối `face` làm được, khi nhìn rõ mặt. Các xe đỗ sát nhau có thể bị nhận lẫn. Xe biến mất mà không thấy ai ở gần thì không báo.
- Chưa có khối cho loa của camera, còi, đèn, đếm và lưu video. Có thể làm qua hệ thống khác bằng webhook.
- `python` chỉ chạy trên macOS; Windows và Linux chưa có sandbox nên không chạy gì. Khối chỉ dùng được HTTP và HTTPS, không mở được chương trình khác (`ffmpeg`, trình duyệt), và không cài được package thiếu wheel dựng sẵn.
- Zalo Chat chưa được thử với tài khoản thật: đăng nhập, gửi tin và thời hạn của phiên đăng nhập.
- Gửi vào nhóm Zalo được hay không tuỳ Zalo cho phép bot làm gì; chưa thử với nhóm thật.
- Đọc thành tiếng trên Windows và Linux mới chỉ có unit test.
