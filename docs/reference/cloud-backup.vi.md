# Sao lưu lên kho lưu trữ của người dùng

[English](cloud-backup.md)

VNVR gửi từng file `.vnvrbak` đã mã hoá ([định dạng](webhooks-and-files.vi.md)) thẳng từ máy lên tài khoản của người dùng, không qua máy chủ VNVR. Mã nguồn: `core/internal/backup/remote`.

## Dịch vụ

| `kind` | Đăng nhập | File nằm ở | Quyền xin | Khi xoá bản cũ |
|---|---|---|---|---|
| `google-drive` | Trình duyệt (PKCE, loopback) | Thư mục `VNVR Backups` | `drive.file`: chỉ file do VNVR tạo | Vào thùng rác của Drive |
| `onedrive` | Trình duyệt (PKCE, loopback) | `Apps/<tên ứng dụng>` | `Files.ReadWrite.AppFolder`, `User.Read`, `offline_access` | Vào thùng rác |
| `dropbox` | Trình duyệt (PKCE, loopback) | `Apps/<tên ứng dụng>` | Thư mục ứng dụng | Xoá (Dropbox còn giữ một thời gian) |
| `webdav` | Địa chỉ, tên, mật khẩu | Thư mục của địa chỉ | — | Xoá |
| `s3` | Endpoint, bucket, khoá | `VNVR Backups/` trong bucket | — | Xoá (vẫn còn nếu bucket bật versioning) |

Địa chỉ `http` chỉ nhận trong mạng nội bộ.

## Cách hoạt động

- Bản sao lưu được ghi trên máy trước. Không chọn thư mục thì ghi vào `<dataDir>/backups/outbox` (giữ 2 bản).
- Tải lên lỗi thì thử lại sau 15 phút, 1 giờ, rồi mỗi 6 giờ. Không tạo thêm bản sao lưu mới.
- Đăng nhập bị dịch vụ từ chối thì không thử lại; app yêu cầu đăng nhập lại.
- File tải lên có tên `vnvr-backup-<máy>-<mã bản cài>-<ngày>-<giờ>.vnvrbak`. Chỉ xoá file của chính bản cài này khi vượt số bản cần giữ, và chỉ sau khi thấy file mới đã nằm đó với đúng kích thước.
- S3 tải bằng một yêu cầu: tối đa 5 GB.
- Token và khoá nằm trong vault (Keychain, DPAPI), không nằm trong bản sao lưu.

## Đăng ký ứng dụng (đưa vào lúc build)

Bản build chỉ hiện Google Drive, OneDrive, Dropbox khi `scripts/build-sidecars` có các biến sau (biến của repo trong workflow phát hành). WebDAV và S3 không cần gì. Bản fork tự đăng ký ứng dụng của mình.

| Biến | Lấy ở đâu |
|---|---|
| `VNVR_GOOGLE_DRIVE_CLIENT_ID`, `VNVR_GOOGLE_DRIVE_CLIENT_SECRET` | Google Cloud console: bật Drive API; tạo OAuth client loại **Desktop app**. Secret của loại này đi kèm app, không được coi là bí mật. |
| `VNVR_ONEDRIVE_CLIENT_ID` | Microsoft Entra: đăng ký app cho tài khoản tổ chức và cá nhân; nền tảng *Mobile and desktop applications*, redirect `http://localhost`; không có secret. |
| `VNVR_DROPBOX_APP_KEY` | Dropbox App Console: loại truy cập *App folder*; quyền `files.metadata.read`, `files.content.read`, `files.content.write`, `account_info.read`; redirect `http://localhost:53682/`, `http://localhost:53683/`, `http://localhost:53684/`. |

Trước khi có người dùng thật:

- **Google:** xuất bản màn hình đồng ý. Còn ở chế độ *Testing* thì đăng nhập hết hạn sau 7 ngày. Phần thương hiệu cần trang chủ và chính sách riêng tư trên tên miền đã xác minh.
- **Microsoft:** chưa xác minh publisher thì màn hình ghi rõ, và một số tổ chức sẽ chặn. Thử cả tài khoản cá nhân và công ty: quyền thư mục ứng dụng kết hợp upload session chưa được thử với dịch vụ thật.
- **Dropbox:** quá 50 người liên kết thì xin trạng thái production.
