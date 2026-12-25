[English](handover.md) · **Tiếng Việt**

# Bàn giao của thợ và sổ công trình, phiên bản 1

Thợ giữ khách hàng, công trình và thiết bị trên điện thoại, rồi giao cấu hình camera cho điện thoại hoặc máy tính của khách bằng một gói niêm phong. Không cần tài khoản hay máy chủ.

Mã nguồn: `core/internal/installer` (kho và luật), `core/internal/installer/handover` (giao thức), `core/mobile/installer.go` (cầu nối). Test vector: `core/internal/installer/handover/testdata/vectors.json`.

## 1. Luồng

1. Khách mở **Nhận bàn giao**. App tạo khóa Ed25519 tạm và hiện mã nhận; seed được giữ trong kho bảo mật tới khi mã hết hạn hoặc gói được chấp nhận.
2. Thợ chọn công trình, thiết bị, quét hoặc dán mã, xác nhận tên máy và vân tay.
3. App của thợ niêm phong, ký gói và gửi bằng QR, tệp `.vnvrh` hoặc qua LAN tới máy tính.
4. Khách mở gói, xem người gửi và nội dung, rồi chấp nhận.
5. Thợ đánh dấu đã giao.

Công trình dùng Hub thì bàn giao bằng [ghép Hub](hub-protocol.vi.md), không gửi mật khẩu.

## 2. Mã nhận

```
vnvr://receive?v=1&pk=<B64 Ed25519>&exp=<unix>&n=<tên máy>[&lan=<ip:port>…]
```

- `B64` là base64url không padding.
- Mã hiện dạng QR sống 10 phút, gửi dạng liên kết tối đa 24 giờ. Mã hết hạn hoặc khai quá 24 giờ (cộng 10 phút lệch giờ) bị từ chối.
- `n` tối đa 64 byte; ký tự điều khiển và đảo chiều bị bỏ.
- `pk` phải là điểm trên đường cong cho bí mật chung khác 0.
- `lan` chỉ do máy tính đặt: tối đa 8 địa chỉ private hoặc link-local.

## 3. Gói

[Gói niêm phong](hub-protocol.vi.md) với nhãn miền riêng **`vnvr-handover-v1`** thay cho `vnvr-seal-v1` (HKDF info, dữ liệu kèm AEAD, byte được ký). `pk` là khóa bàn giao của thợ (dùng lâu dài, giữ trong sổ công trình); `to` là `ID(pk của mã nhận)`.

Nội dung là JSON nén gzip:

```json
{
  "v": 1, "type": "handover", "ts": 1798113000, "exp": 1798199400,
  "installer": { "name": "…", "phone": "…", "keepsPassword": true },
  "projects": [{
    "id": "…", "name": "…", "address": "…", "revision": 2,
    "warrantyUntil": "2027-12-24",
    "devices": [{
      "id": "…", "name": "…", "link": "address", "vendor": "dahua",
      "host": "192.168.1.64", "port": 80, "rtspPort": null,
      "user": "…", "password": "…",
      "channels": [{ "n": 1, "name": "…" }]
    }],
    "removed": ["<id thiết bị>"]
  }]
}
```

- Thiết bị `p2p` có `serial`; `host`, `port`, `rtspPort` là null.
- Không kèm mật khẩu thì `password` là `""`.
- Không bao giờ có: khách hàng khác, ghi chú, mặt bằng, giá, camera của thợ, khóa riêng.
- `exp` = `ts` + 24 giờ; thời hạn dài hơn bị từ chối.
- Giới hạn: JSON ≤ 256 KB, ≤ 20 công trình, ≤ 256 thiết bị; tệp hoặc liên kết được đọc ≤ 1 MiB.
- Người đọc xét `v` và `type` trước, bỏ qua trường lạ.

### Kiểm tra nội dung

Cả gói bị từ chối (và bên gửi không tạo) nếu không đạt:

- id công trình, thiết bị, mục xóa gồm 1–64 ký tự `A–Z a–z 0–9 - _ .`, không phải `.` hay `..`; không trùng;
- `vendor` là `dahua`, `hikvision`, `onvif` hoặc `xmeye`;
- thiết bị `p2p` có serial 1–64 ký tự `A–Z a–z 0–9 - _`, không có `host`, `port`, `rtspPort`;
- thiết bị `address` có `host` là IP trần hoặc tên máy, không scheme, cổng, đường dẫn, tài khoản; cổng 1–65535;
- không chuỗi nào có ký tự điều khiển, xuống dòng đặc biệt hay đảo chiều;
- tính theo ký tự: tên, điện thoại, tên kênh ≤ 100; địa chỉ công trình ≤ 2000; `user` ≤ 128; `password` ≤ 256; serial ≤ 64;
- ≤ 256 kênh mỗi thiết bị, đánh số 0–1024; ≤ 1024 `removed` mỗi công trình; `revision` 1–1 000 000 000; `warrantyUntil` rỗng hoặc `YYYY-MM-DD`.

### Đường truyền

| Cách | Định dạng |
|---|---|
| QR | `vnvr://handover?d=<B64 của JSON Packet>`, chỉ khi liên kết ≤ 1800 byte |
| Tệp | `.vnvrh`: JSON `Packet` |
| LAN tới máy tính | `POST /v1/handover` qua HTTPS, chứng chỉ mang khóa nhận (pin), cổng chỉ mở khi đang chờ |

Liên kết hay tệp từ ngoài không bao giờ tự nhập; luôn có người xác nhận.

## 4. Vân tay

```
decimal( 66 bit đầu của SHA-256("vnvr-fp-v1" ‖ khóa công khai) ), thêm 0 cho đủ 20 chữ số
```

Hiện thành 5 nhóm 4 chữ số. App của thợ hiện tên máy và vân tay của mã nhận để xác nhận **trước khi** niêm phong. Làm từ xa thì đọc cả hai vân tay qua điện thoại. Bên nhận nhớ khóa của thợ và cảnh báo khi khóa khác.

## 5. Revision và nhận

Gói có nội dung khác gói trước thì công trình tăng revision; giống thì giữ. `removed` liệt kê thiết bị từng gửi nay không còn (1024 mục mới nhất). **Chỉ `removed` mới xóa.**

Gói không kèm mật khẩu: khi cập nhật, bên nhận chỉ giữ mật khẩu cũ nếu `link`, `host`, `port`, `rtspPort`, `serial`, `user` đều không đổi; không thì hỏi lại.

| Trường hợp | Bên nhận |
|---|---|
| Hết hạn, sai chữ ký, sai người nhận | Từ chối, không nhập gì |
| Công trình mới | Một nhóm thiết bị mới theo tên công trình |
| Cùng `project.id`, cùng khóa thợ, `revision` cao hơn | Hiện thêm, sửa, xóa rồi áp dụng |
| `revision` bằng hoặc thấp hơn | Báo đã nhận bản này hoặc mới hơn |
| Cùng `project.id`, khóa thợ khác | Cảnh báo; chỉ nhập thành nhóm mới |
| Khách đã đổi tên camera | Giữ tên của khách |
| Khách đã xóa thiết bị mà gói vẫn có | Hỏi trước khi thêm lại |

Bên nhận khớp thiết bị theo (khóa thợ, id công trình, id thiết bị). Công trình **thay đổi** khi thiết bị khác với lần giao gần nhất (chưa gửi, đã bỏ, đổi địa chỉ, cổng, đăng nhập, serial hoặc tên kênh).

## 6. Sổ công trình

Một tệp `installer.vnvr`:

```
"VNVRSITE1" ‖ nonce (24 byte) ‖ XChaCha20-Poly1305(JSON, aad = "VNVRSITE1")
```

- Khóa 32 byte do app tạo, giữ trong kho bảo mật chỉ của máy đó.
- Ghi qua tệp tạm rồi đổi tên; bản trước giữ ở `installer.vnvr.bak`.
- Kho không đọc được thì các phương thức khác không bao giờ ghi đè.
- `store.restorePrevious` đưa bản sao vào thay kho hỏng hoặc mất (giữ tệp hỏng ở `installer.vnvr.damaged-<unix ms>`); mất thay đổi cuối.
- `store.setAside` đổi tên kho không đọc được thành `*.unreadable-<unix ms>` và mở kho trống.

### Sao lưu sổ công trình

Một tệp `.vnvrbak`: tệp age khóa bằng mật khẩu (scrypt, log2 N = 16; đọc được tới 18) chứa JSON nén gzip `{type: "vnvr-installer-backup", v: 1, at, state}`, `state` là toàn bộ kho gồm cả khóa bàn giao. Mật khẩu ít nhất 8 ký tự, không thuộc loại quá dễ đoán, không khôi phục được.

`store.restore` có `mode`: `replace` thay kho; `merge` chỉ thêm mục có id chưa có. `key: "phone" | "backup"` chọn khóa bàn giao giữ lại (mặc định `phone` khi merge, `backup` khi replace). `store.inspectBackup` trả cả hai mã bàn giao. Revision khôi phục được tăng thêm 1.

## 7. Cầu nối

`Installer(method, paramsJSON) (resultJSON, error)` trong `core/mobile`. Lỗi là khóa tiếng Anh, không chứa giá trị tham số. Không ghi log.

| Phương thức | Tham số → kết quả |
|---|---|
| `store.open` | `{dir, key}` (32 byte, B64) → `{}` |
| `store.restorePrevious`, `store.setAside` | `{dir, key}` → `{}` |
| `store.snapshot` | `{}` → `{customers, projects, devices, activeProjectId, prices, models}` |
| `customer.save` / `customer.delete` | `Customer` (không `id` là tạo mới) / `{id}` (chỉ khi không còn công trình) |
| `project.save` | `Project`; `status`: `quote`, `booked`, `doing`, `done` (mới: `doing`, bảo hành 12 tháng) |
| `project.delete` / `project.setActive` | `{id}` / `{id \| null}` |
| `device.save` | `Device` (+ `force`) → `{device, duplicate?}`; có `duplicate` thì chưa lưu |
| `device.delete` / `device.assign` | `{id}` / `{ids, projectId \| null, mine?}` |
| `store.importLegacy` | `{devices}` → `{imported}` |
| `handover.receiveCode` | `{deviceName, ttlSeconds}` (0 = 600) → `{link, secret, exp, fingerprint}` |
| `handover.readCode` | `{receiveLink}` → `{name, fingerprint, exp}` |
| `handover.build` | `{projectIds, deviceIds?, receiveLink, receiverFingerprint, withPassword, keepsPassword, installer: {name, phone}}` → `{packet, qrLink?, fingerprint, receiverFingerprint}`. Bỏ `deviceIds`: mọi thiết bị; `[]`: chỉ mục xóa |
| `handover.delivered` | `{projectIds, receiverName}` |
| `handover.send` | `{receiveLink, packet}`: gửi tới máy tính đang chờ; thành công nghĩa là đã nhận gói, chưa phải đã chấp nhận |
| `handover.open` | `{packet \| link, secret, known?}` → `{payload, installerKey, fingerprint, projects: [{id, state}]}`; `state`: `new`, `update`, `old`, `other_installer` |
| `store.backup` / `store.inspectBackup` / `store.restore` | `{path, password}` / như trên / thêm `mode`, `key?` |

Trùng thiết bị: cùng serial, rồi cùng MAC, rồi cùng địa chỉ và cổng trong một công trình.

Mã `ErrorCode`: `invalid`, `store_unreadable`, `store_save`, `store_closed`, `not_found`, `receive_code`, `newer_version`, `code_expired`, `package_damaged`, `package_signature`, `package_recipient`, `package_expired`, `package_too_large`, `receiver_unreachable`, `receiver_busy`, `backup_password`, `not_backup`, `backup_newer`.

### Bảng giá, tài liệu và công cụ hiện trường

| Phương thức | Tham số → kết quả |
|---|---|
| `price.save` / `price.delete` | `{id?, name, unit?, price}` / `{id}` |
| `model.save` / `model.delete` | `{id?, name, brand?, resolutionMp?, hfovDeg?, watts?, note?}` / `{id}`; tối đa 500 |
| `doc.save` | `{id?, projectId, kind: "quote" \| "acceptance" \| "check" \| "survey", data}`; `data` ≤ 256 KB, không chứa mật khẩu; mỗi công trình ≤ 100 tài liệu, 10 lượt kiểm tra gần nhất |
| `doc.list` / `doc.delete` | `{projectId}` / `{id}` |
| `net.ping`, `net.ports`, `net.trace` | `{host, ports?}`: TCP; `trace` dùng ICMP, không hỗ trợ trên Android |

Trên thiết bị (`Direct.Call`): `installer.check`, `installer.diagnose`, `installer.audit` không sửa gì. `DeviceTool` thêm `activate` và `user.add` (chỉ ONVIF).

## 8. Nhận trên máy tính

- Mã nhận giữ trong vault, xóa khi gói được chấp nhận hoặc hết hạn.
- Cổng nghe trên địa chỉ IPv4 private và link-local, chỉ khi hộp thoại Nhận bàn giao đang mở; từ chối nguồn công khai. Gửi bằng TLS 1.3, pin khóa của mã.

| `POST /v1/handover` trả | Nghĩa |
|---|---|
| 200 `{"status":"received"}` | Gói mở được, đang chờ người xác nhận |
| 409 | Đã có gói khác đang chờ |
| 410 | Không có mã nhận còn hạn |
| 413 | Quá 1 MiB |
| 400 | Không mở được bằng mã này |

Gói chờ chỉ nằm trong bộ nhớ, tối đa một gói.

- Xem trước liệt kê thêm, sửa, xóa và hai vân tay, không có mật khẩu. Áp dụng phải kèm mã băm `plan` của bản xem trước.
- Ghi nhận nguồn ở cài đặt `handover.received`; đăng nhập đã gửi lần cuối ở vault `handover/base/<deviceId>`.
- Cập nhật chỉ áp dụng phần thợ đổi; phần chủ đổi được giữ.
- Máy tính không có cổng RTSP riêng cho từng thiết bị: `rtspPort` khác 554 chỉ được báo ở bản xem trước.

## 9. Bàn giao và sao lưu trên máy tính

Các phương thức kho ở mục 7 có dưới tên `site.*`, chỉ cho giao diện trên máy. Tệp ghi vào thư mục `Installer` trong thư mục media.

| Phương thức | Tham số → kết quả |
|---|---|
| `site.handover.send` | `{receiveLink, packet}` |
| `site.handover.qr` | `{link}` → `{qr, qrSize}` |
| `site.handover.saveFile` | `{name, packet}` → `{path}` |
| `site.store.backup` | `{password}` → số lượng và `path` |
| `site.store.inspectBackup` | `{data, password}` (base64, ≤ 11 MiB) |
| `site.store.restore` | `{data, password, mode, key?}` |

[Sao lưu của máy tính](webhooks-and-files.vi.md) gồm cả sổ công trình và khóa của nó.
