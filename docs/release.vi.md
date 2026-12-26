[English](release.md) · **Tiếng Việt**

# Đóng gói và phát hành

Bộ cài: **Windows** NSIS `.exe` (x64), **macOS** `.app` + `.dmg` (Apple Silicon và Intel).
Workflow `.github/workflows/release.yml` chạy khi đẩy tag `v*` (tag phải khớp `version` trong
`ui/src-tauri/tauri.conf.json`) hoặc chạy tay (*Run workflow*). Kết quả nằm ở mục *Artifacts* của
lần chạy: `vnvr-windows_amd64`, `vnvr-darwin_arm64`, `vnvr-darwin_amd64`, mỗi gói có `SHA256SUMS-*.txt`.
Khi chạy từ tag, job `publish` còn tạo một GitHub Release **nháp** chứa mọi bộ cài, gói cập nhật và
`latest.json` (xem [Cập nhật tự động](#cập-nhật-tự-động)); chạy tay thì chỉ có artifact.

### Build ở đâu

Kho công khai build trên máy do GitHub cung cấp (GitHub-hosted runner). Đẩy tag thì dùng luôn máy GitHub.
Khi chạy tay, giá trị mặc định của workflow là `local` (runner self-hosted riêng của người bảo trì), nên
phải truyền cả hai cờ:

```sh
gh workflow run release.yml --ref v0.2.0 -f mac=github -f windows=github    # phát hành
gh workflow run release.yml --ref <nhánh> -f mac=github -f windows=github   # build thử, chỉ có artifact
```

- Chạy tay với `--ref <tag>` cũng tạo Release nháp và `latest.json` y như đẩy tag.
- ffmpeg Windows được build chéo bằng mingw-w64 trên `ubuntu-latest`. Có cache nên thường không build lại.
- Workflow đặt địa chỉ máy chủ của VNVR (`VNVR_RELAY_URL`, `VNVR_API_URL`) cho bản chính thức. **Bản
  fork phải xóa hoặc thay hai giá trị này**, cùng endpoint cập nhật và khóa công khai trong
  `ui/src-tauri/tauri.conf.json`.

## Đóng gói trên máy

```sh
cd ui
pnpm install
pnpm sidecars                       # = go -C ../scripts/build-sidecars run .  (máy hiện tại)
pnpm bundle --bundles app,dmg       # macOS
pnpm bundle --bundles nsis          # Windows
```

Build cho target khác: `go -C scripts/build-sidecars run . -target darwin_amd64`, rồi
`pnpm bundle --target x86_64-apple-darwin --bundles app,dmg`.
Kết quả ở `ui/src-tauri/target/[<triple>/]release/bundle/`.

### Bộ cài Windows ngay trên máy Mac

Dùng khi không có máy Windows để build hoặc không muốn trả phí runner của GitHub:

```sh
brew install llvm lld makensis nasm mingw-w64
cargo install --locked cargo-xwin
rustup target add x86_64-pc-windows-msvc
XWIN_ACCEPT_LICENSE=1 scripts/build-windows-on-mac.sh
```

- `XWIN_ACCEPT_LICENSE=1` nghĩa là bạn chấp nhận giấy phép Windows SDK và CRT của Microsoft; `cargo-xwin`
  tải chúng một lần (khoảng 600 MB). Cả quá trình cần khoảng 6 GB trống.
- Tauri coi cách build chéo này là thử nghiệm. Bộ cài không chạy được trên Mac và chưa ký số, nên **phải
  cài thử trên một máy Windows thật trước khi phát hành**.
- Mặc định script chỉ ra bộ cài. Muốn có tệp `.sig` cho cập nhật tự động thì đặt
  `TAURI_SIGNING_PRIVATE_KEY` (và mật khẩu) rồi thêm `--config src-tauri/tauri.updater.conf.json`.
  Không ký Authenticode được theo cách này.

### Gói VNVR Server cho Linux ngay trên máy Mac

```sh
colima start
scripts/build-server-on-mac.sh            # amd64 và arm64, hoặc một trong hai
```

Ra `.deb`, `tar.gz` và `SHA256SUMS-server.txt` trong `dist/server/packages/`. Chỉ ffmpeg biên dịch
trong container (Ubuntu 22.04), được giữ lại đến khi đổi phiên bản. Không cần máy của GitHub, khác
với workflow `server.yml` (workflow này còn làm ảnh Docker, và chỉ phát hành khi chạy với `publish`
từ tag phiên bản). Bản chính thức cần đặt `VNVR_API_URL` và `VNVR_RELAY_URL`. Cài thử gói trên Linux
trước khi phát hành.

## Sidecar: `vnvr-core`, `vnvr-ai`, `go2rtc`, ffmpeg

`scripts/build-sidecars` build `vnvr-core` (Go thuần, `CGO_ENABLED=0`, trừ macOS: bật cgo vì kho bí mật
là login Keychain (`core/internal/vault/keychain_darwin.go`), nên core cho macOS phải build trên máy Mac; gắn version từ
`tauri.conf.json`), gọi `scripts/fetch-go2rtc` để tải go2rtc đúng bản ghim trong
`core/third_party/go2rtc.lock` và **kiểm SHA-256** (sai là dừng, không ghi gì), rồi đặt cả hai vào
`ui/src-tauri/binaries/<tên>-<rust triple>[.exe]` (không commit).

Chọn `bundle.externalBin` thay vì `resources` vì:

- Tauri đặt externalBin **cạnh file chạy của app** (`VNVR.app/Contents/MacOS/`, thư mục cài trên
  Windows). Đó đúng là chỗ `vnvr-core` tìm go2rtc (`stream.DefaultBinary`) và chỗ vỏ app tìm
  `vnvr-core`, không cần thêm cờ đường dẫn.
- Khi ký macOS, Tauri ký luôn externalBin (hardened runtime) nên notarize qua; binary trong
  `Resources` thì phải tự ký.

### AI: `vnvr-ai`, ffmpeg, model, ONNX Runtime

`build-sidecars` còn chuẩn bị mọi thứ AI cần, để AI chạy ngay không phải tải (hợp nơi chỉ có LAN):

- `vnvr-ai`: build từ `core/cmd/vnvr-ai` (Go thuần, `CGO_ENABLED=0`; ONNX Runtime nạp lúc chạy) →
  externalBin, cạnh `vnvr-core` (chỗ `ai.DefaultBinary` tìm).
- ffmpeg cho `vnvr-ai` → externalBin, cạnh `vnvr-ai` (chỗ `pipeline.FindFFmpeg` tìm trước tiên). Lấy
  theo thứ tự: cờ `-ffmpeg <đường dẫn>`, rồi `core/third_party/bin/<target>/ffmpeg[.exe]`. **Bản phát
  hành chạy `build-sidecars -release`**: chỉ nhận ffmpeg LGPL do `scripts/build-ffmpeg` làm ra (xem
  dưới), thiếu là dừng. Không có `-release`, khi build cho chính máy này mà chưa có bản LGPL thì dùng
  ffmpeg trên PATH, kèm cảnh báo; ffmpeg của Homebrew là GPL và cần thư viện chỉ máy build có, chỉ để
  thử trên máy mình.
- Model YOLOX và thư viện ONNX Runtime: gọi `scripts/fetch-ai` (kiểm SHA-256, có sẵn thì bỏ qua) rồi
  chép model vào `ui/src-tauri/ai/` (xoá trước, không commit), đóng gói bằng `bundle.resources` `ai/*`:
  `Contents/Resources/ai/` trên macOS, `ai\` cạnh file chạy trên Windows. Thư viện ONNX Runtime đi cùng
  model trên Windows; trên macOS nó vào `ui/src-tauri/ai-runtime/` rồi `Contents/Frameworks/`
  (`bundle.macOS.frameworks`), nơi Tauri ký nó cùng app: dylib trong `Resources` không được ký và
  hardened runtime chặn nạp. `vnvr-ai` và `vnvr-core` tìm ở các chỗ này (`assets.Dirs`,
  `assets.LibDirs`), nên không cần cờ đường dẫn và core không tải lại.
- `ui/src-tauri/entitlements.plist` (`bundle.macOS.entitlements`) bật
  `com.apple.security.cs.disable-library-validation`: bản build thử ký ad-hoc không có Team ID, nên
  thiếu nó thì `vnvr-ai` không nạp được ONNX Runtime. Bản ký Developer ID có thể bỏ entitlement này
  khi thư viện được ký cùng Team ID.

- Thông báo giấy phép: `THIRD_PARTY_NOTICES.md` ở gốc repo, cùng `ffmpeg-LICENSE.txt` và
  `ffmpeg-configure.txt` của bản ffmpeg LGPL, được chép vào `ui/src-tauri/licenses/` (xoá trước, không
  commit) và đóng gói bằng `bundle.resources` `licenses/*`: `Contents/Resources/licenses/` trên macOS,
  `licenses\` trong thư mục cài trên Windows.

#### ffmpeg LGPL: `scripts/build-ffmpeg`

```sh
go -C scripts/build-ffmpeg run .                          # máy hiện tại
go -C scripts/build-ffmpeg run . -target darwin_amd64     # trên Mac, cần nasm (brew install nasm)
go -C scripts/build-ffmpeg run . -target windows_amd64    # trên Linux/macOS, cần mingw-w64 và nasm
go -C scripts/build-ffmpeg run . -print-configure         # chỉ in các cờ configure
# mọi target cần thêm pkg-config và python3 (brew install pkgconf; apt install pkg-config python3-venv)
```

- Tải mã nguồn FFmpeg ghim trong `core/third_party/ffmpeg.lock` (phiên bản, URL `.tar.gz`, SHA-256) và dav1d ghim trong `dav1d.lock` (giải mã AV1, BSD-2-Clause, liên kết tĩnh),
  **kiểm SHA-256**, sai là dừng. Mã nguồn giữ ở `core/third_party/build/` (không commit) cho lần sau;
  cây build làm lại mỗi lần. `-archive <file>` dùng tarball có sẵn (vẫn kiểm).
- Cấu hình (hàm `configureArgs`): không `--enable-gpl`/`--enable-nonfree`/`--enable-version3`,
  `--disable-everything --disable-autodetect`, tĩnh, không thư viện ngoài, chỉ bật thứ
  `pipeline.FFmpegArgs` dùng (MP4 phân mảnh/RTSP/HTTP/MKV vào; H.264, H.265, MJPEG; `fps`, `scale`;
  PPM qua `image2pipe` ra), cùng VideoToolbox (macOS) hoặc D3D11VA/DXVA2 (Windows). Sau configure,
  script đọc `FFMPEG_LICENSE` trong `config.h`, không phải LGPL là dừng. Đổi cấu hình thì sửa hàm này và
  chạy lại `go test ./core/internal/ai/...` với bản mới (xem dưới).
- Kết quả trong `core/third_party/bin/<target>/` (không commit): `ffmpeg[.exe]`, `ffmpeg[.exe].sha256`,
  `ffmpeg-LICENSE.txt` (`LICENSE.md` và `COPYING.LGPLv2.1` của FFmpeg), `ffmpeg-configure.txt`
  (phiên bản, URL và SHA-256 của mã nguồn, dòng configure). Trên macOS script kiểm `otool -L` chỉ có
  thư viện hệ thống; build cho chính máy này thì chạy thử `ffmpeg -buildconf` và `ffmpeg -L`.
- Kiểm bản vừa build với `vnvr-ai`: `VNVR_TEST_FFMPEG=core/third_party/bin/<target>/ffmpeg go test ./core/internal/ai/pipeline/`
  (ffmpeg trên PATH chỉ dùng để tạo video thử bằng libx264/libx265).
- CI: job `ffmpeg` trong `release.yml` build ba target (darwin_arm64 và darwin_amd64 trên `macos-latest`,
  windows_amd64 build chéo bằng mingw-w64 trên `ubuntu-latest`), cache theo `ffmpeg.lock`, `dav1d.lock` và
  `scripts/build-ffmpeg/*.go`, rồi đưa sang job `bundle` qua artifact `ffmpeg-<target>`.
- Nâng phiên bản FFmpeg: PR riêng, sửa `version`, `url`, `sha256` trong `ffmpeg.lock` (kiểm chữ ký `.asc`
  của tarball bằng khoá phát hành FFmpeg trước khi lấy SHA-256).

**Nghĩa vụ LGPL** khi phát hành: ffmpeg là chương trình riêng, không liên kết vào mã VNVR; app kèm
giấy phép (`licenses/ffmpeg-LICENSE.txt`), cách build (`licenses/ffmpeg-configure.txt`) và lời đề nghị
cung cấp mã nguồn (`THIRD_PARTY_NOTICES.md`). Giữ tarball nguồn của mỗi phiên bản đã phát hành
(ffmpeg.org giữ lâu dài, nhưng nên lưu một bản trong GitHub Release hoặc nơi lưu trữ của dự án) để đáp
ứng lời đề nghị trong ba năm.

`externalBin` nằm trong `ui/src-tauri/tauri.bundle.conf.json`, chỉ được nạp khi đóng gói
(`pnpm bundle`). `tauri dev`, `cargo check` và CI thường không cần binary nào.

## Windows: dịch vụ `vnvr-core`

Bộ cài NSIS cài **cho cả máy** (`perMachine`, cần quyền admin, vào `Program Files\VNVR`). Hook
`ui/src-tauri/windows/hooks.nsh` gọi `vnvr-core.exe service install`
(`core/cmd/vnvr-core/service_windows.go`). Lệnh này chạy trong tiến trình đã nâng quyền **của người
đang cài**, nên lấy được:

- SID của người cài → `--allow-sid` (được mở pipe `\\.\pipe\vnvr-core` và đọc `core.token`);
- `%LOCALAPPDATA%\VNVR` của người cài → `--data-dir` (chỗ app đọc token);
- thư mục Videos của người cài + `\VNVR` → `--media-dir` (clip và ảnh chụp).

Dịch vụ: tên `vnvr-core`, tự khởi động, chạy bằng tài khoản ảo `NT SERVICE\vnvr-core`, tự chạy lại
sau 10 giây khi lỗi, tối đa 3 lần mỗi giờ. Tài khoản ảo được cấp quyền
Modify trên hai thư mục trên. Log ở `%LOCALAPPDATA%\VNVR\logs\core.log`.

Nâng cấp: hook dừng dịch vụ trước khi chép file, cài xong thì cấu hình lại và chạy lại. Gỡ cài:
dừng và xóa dịch vụ (dữ liệu người dùng được giữ lại).

Giới hạn: dịch vụ gắn với **một** người dùng (người cài). Nếu người dùng thường cài bằng tài khoản
admin khác (UAC hỏi mật khẩu admin), dịch vụ sẽ gắn với tài khoản admin đó; khi ấy cài lại từ tài
khoản admin của chính người dùng, hoặc chạy
`"C:\Program Files\VNVR\vnvr-core.exe" service install --allow-sid <SID> --data-dir <...> --media-dir <...>`.

Không có MSI: WiX không chạy được hook NSIS, và custom action của MSI chạy bằng SYSTEM nên không biết
SID/thư mục của người cài. Làm MSI cần một custom action riêng.

## macOS: app tự chạy core

Không có dịch vụ. Khi mở, vỏ app (`ui/src-tauri/src/core_link.rs`) thử kết nối core đang chạy như
cũ; nếu không có core nào và trong bundle có `vnvr-core` cạnh file chạy, app chạy nó làm tiến trình
con với `--data-dir ~/Library/Application Support/VNVR --log-file`, chờ socket tối đa 20 giây, và
gửi SIGTERM cho nó khi thoát app. Lúc phát triển (`tauri dev`) không có `vnvr-core` cạnh file chạy,
nên vẫn dùng core chạy tay như trước. Log: `~/Library/Application Support/VNVR/logs/core.log`.

## Build dev trên macOS: chữ ký cố định cho Keychain

Core giữ bí mật (mật khẩu thiết bị, khóa Hub...) trong kho tệp mã hóa `<data-dir>/vault/sealed/`, khóa bằng **một** mục Keychain duy nhất (service `app.vnvr.core`, account `vault-key`; `core/internal/vault/keychain_darwin.go`).

Keychain gắn mục với **designated requirement** của chương trình đã tạo nó: với chữ ký có Team ID là định danh (`vnvr-core`) + Team ID, nên mọi bản build cùng Team ID đọc được mà không hỏi; chương trình không có Team ID thì bị gắn với đúng bản build đó (cdhash), nên mỗi lần build lại macOS lại hỏi.

`scripts/macos/build-core.sh [output]` build core và ký theo thứ tự:

1. Chứng chỉ **Apple Development** trên máy (hoặc `VNVR_SIGN_IDENTITY`): có Team ID, bấm *Always Allow* một lần là các bản build sau không hỏi nữa. Tài khoản Apple miễn phí trong Xcode cũng tạo được chứng chỉ này.
2. Chứng chỉ tự ký "VNVR Dev" (`scripts/macos/dev-cert.sh`): chỉ giữ định danh `app.vnvr.core`, **Keychain vẫn hỏi sau mỗi lần build** vì không có Team ID.
3. Không ký.

**Đóng gói cả app trên máy** (`tauri build`): Tauri ký lại mọi thứ bằng chữ ký tạm (`signingIdentity: "-"`), đè lên chữ ký của core, nên Keychain hỏi lại sau mỗi lần core đổi và core đứng chờ, không khởi động xong. Sau khi build, chạy `scripts/macos/sign-app.sh <đường dẫn VNVR.app>`.

Không dùng chứng chỉ Developer ID cho bản dev: nó dành cho bản phát hành (ký + notarize trên CI). Máy người dùng chỉ thấy bản phát hành nên không bị ảnh hưởng.

## Ký số (tùy chọn)

Các bước ký chỉ chạy khi secret tương ứng tồn tại (*Settings → Secrets and variables → Actions*).
Không có secret: bộ cài vẫn được build, nhưng **không ký** (macOS ký ad-hoc), Windows SmartScreen và
macOS Gatekeeper sẽ cảnh báo. Repo không chứa chứng chỉ nào.

### Windows (Authenticode)

| Secret | Nội dung |
|---|---|
| `WINDOWS_CERT_PFX` | file `.pfx` mã hóa base64 (`base64 -i cert.pfx \| pbcopy`) |
| `WINDOWS_CERT_PASSWORD` | mật khẩu của file `.pfx` |

Biến (*Variables*, không bắt buộc): `WINDOWS_TIMESTAMP_URL`, mặc định `http://timestamp.digicert.com`.
Workflow nhập chứng chỉ vào kho của runner, ký `vnvr-core.exe` và `go2rtc.exe` bằng `signtool`
(SHA-256, có timestamp), rồi để Tauri ký `vnvr-desktop.exe` và bộ cài bằng cùng thumbprint.
Chứng chỉ nằm trên HSM/dịch vụ ký đám mây (bắt buộc với chứng chỉ OV/EV cấp sau 2023) thì thay bước
này bằng `bundle.windows.signCommand` trong một file config riêng.

### macOS (Developer ID + notarize)

| Secret | Nội dung |
|---|---|
| `APPLE_CERTIFICATE` | chứng chỉ *Developer ID Application* xuất ra `.p12`, mã hóa base64 |
| `APPLE_CERTIFICATE_PASSWORD` | mật khẩu của `.p12` |
| `APPLE_SIGNING_IDENTITY` | không bắt buộc, ví dụ `Developer ID Application: Tên (TEAMID)` |
| `APPLE_ID` | Apple ID dùng để notarize |
| `APPLE_PASSWORD` | app-specific password của Apple ID đó |
| `APPLE_TEAM_ID` | Team ID |

Chỉ có ba secret đầu: app được ký nhưng không notarize. Có đủ sáu: Tauri ký app và sidecar, rồi
notarize và staple.

**Bản phát hành macOS phải ký Developer ID và notarize, đủ cả sáu secret.** Bản ký ad-hoc làm macOS
đòi mật khẩu đăng nhập cho Keychain sau mỗi lần cài và cập nhật; bản ký mà chưa notarize thì
Gatekeeper chặn khi người dùng tải về ("không thể xác minh nhà phát triển"). Bước *Check macOS
signature and notarization* kiểm tra `vnvr-core` có Team ID và định danh `vnvr-core`, và `VNVR.app`
có vé notarize (`xcrun stapler validate`): build từ tag mà thiếu một trong hai thì job lỗi, build thử
thì chỉ cảnh báo. Đừng đổi tên sidecar `vnvr-core` hay Team ID ký: Keychain sẽ coi bản mới là chương
trình khác và hỏi lại.

Xuất chứng chỉ trên Mac (Keychain Access → *My Certificates* → chuột phải "Developer ID Application:
…" → *Export* → `.p12` có đặt mật khẩu), rồi:

```bash
base64 -i DeveloperID.p12 | gh secret set APPLE_CERTIFICATE
gh secret set APPLE_CERTIFICATE_PASSWORD
gh secret set APPLE_SIGNING_IDENTITY --body "Developer ID Application: <Tên> (<TEAMID>)"
gh secret set APPLE_ID          # email tài khoản Apple Developer
gh secret set APPLE_PASSWORD    # app-specific password: account.apple.com → Sign-In and Security
gh secret set APPLE_TEAM_ID --body <TEAMID>   # Team ID của chứng chỉ Developer ID
```

## Cập nhật tự động

App tự kiểm tra bản mới bằng `tauri-plugin-updater`, hỏi hai endpoint theo thứ tự (`plugins.updater.endpoints`):

1. `https://api.vnvr.app/desktop/update/{{target}}-{{arch}}/{{current_version}}` (vd.
   `.../darwin-aarch64/0.1.0`): API cập nhật của VNVR (dịch vụ riêng, không nằm trong repo này). Nó đọc
   `latest.json` của Release mới nhất trong `vnvr-desktop`, trả `204` khi không có bản mới (hoặc khi
   bị tạm dừng/chặn bằng công tắc trong KV), trả `200` kèm manifest của đúng nền tảng đó khi có. GitHub
   lỗi thì nó dùng bản manifest tốt gần nhất đã lưu trong KV.
2. `https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/latest.json` (dự phòng):
   Release mới nhất của repo công khai `vnvr-app/vnvr-desktop`. Chỉ được
   hỏi khi API lỗi mạng, trả mã lỗi (vd. `503` khi Worker chưa có manifest nào) hoặc quá 15 giây
   (`CHECK_TIMEOUT` trong `updates.rs`; tải gói thì không giới hạn thời gian). API trả `204` thì app
   **không** hỏi GitHub: công tắc tạm dừng của API có hiệu lực thật.

App tải gói theo URL trong manifest và **kiểm chữ ký minisign bằng khóa công khai trong
`ui/src-tauri/tauri.conf.json`** trước khi cài. Gói không ký đúng khóa đó thì không bao giờ được cài,
nên endpoint nào bị chiếm cũng không cài được bản giả. Lưu ý: endpoint trả `200` mà không phải JSON
(vd. trang đăng nhập của Wi-Fi công cộng) thì plugin dừng luôn, không hỏi endpoint dự phòng.

### Tạo cặp khóa (một lần)

> Khóa công khai trong `tauri.conf.json` là của VNVR. Bản fork phải tạo cặp khóa riêng. Đổi khóa thì các
> bản đã cài không cập nhật được nữa.

```sh
cd ui
pnpm tauri signer generate -w ~/.tauri/vnvr-updater.key
```

Lệnh hỏi mật khẩu (nên đặt) rồi tạo `vnvr-updater.key` (khóa bí mật) và `vnvr-updater.key.pub`
(khóa công khai).

- **Khóa bí mật và mật khẩu:** cất vào trình quản lý mật khẩu (kèm một bản sao lưu ngoại tuyến),
  rồi xóa khỏi máy nếu không ký tay. **Mất khóa thì các máy đã cài không nhận được cập nhật nữa**:
  phải phát hành bản mới có khóa công khai mới và người dùng tự cài tay. Không bao giờ commit khóa
  bí mật.
- **Khóa công khai:** dán nội dung `vnvr-updater.key.pub` (một dòng base64) vào
  `plugins.updater.pubkey` trong `ui/src-tauri/tauri.conf.json`, rồi commit.

### Secret trên GitHub

*Settings → Secrets and variables → Actions → New repository secret*:

| Secret | Nội dung |
|---|---|
| `TAURI_SIGNING_PRIVATE_KEY` | toàn bộ nội dung file `vnvr-updater.key` |
| `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` | mật khẩu đã đặt (bỏ trống nếu không đặt) |
| `RELEASE_REPO_TOKEN` | fine-grained token, *Repository access* chỉ `vnvr-app/vnvr-desktop`, quyền *Contents: Read and write* (bắt buộc cho job `publish`) |

Tạo `RELEASE_REPO_TOKEN`: <https://github.com/settings/personal-access-tokens/new> → *Resource owner*
`vnvr-app` → *Only select repositories* `vnvr-desktop` → *Repository permissions → Contents: Read and
write* (Metadata: Read tự bật) → đặt hạn → *Generate token*. Nếu tổ chức yêu cầu duyệt token thì một
owner của `vnvr-app` duyệt ở *Organization settings → Personal access tokens → Pending requests*. Rồi
lưu vào repo mã nguồn (lệnh hỏi giá trị, không để token trong lịch sử shell):

```sh
gh secret set RELEASE_REPO_TOKEN -R <chủ>/<repo-mã-nguồn>
```

Job `publish` đưa Release nháp lên `vnvr-app/vnvr-desktop` (đổi bằng biến repo `RELEASE_REPO`).
`GITHUB_TOKEN` không ghi được sang repo khác nên cần `RELEASE_REPO_TOKEN`; thiếu thì job dừng với lỗi.
Token fine-grained có hạn: đặt lịch thay trước khi hết hạn. Tag trong `vnvr-desktop` được tạo trên
nhánh `main` của repo đó lúc bấm *Publish*.

Không có `TAURI_SIGNING_PRIVATE_KEY`: workflow vẫn build bộ cài như cũ, không có gói cập nhật và
không có `latest.json` (app không thấy bản đó). Có secret mà `pubkey` vẫn là chuỗi giả thì workflow
dừng với lỗi. Khi có secret, workflow thêm `src-tauri/tauri.updater.conf.json`
(`createUpdaterArtifacts`) vào lệnh build, nên đóng gói trên máy không cần khóa.

### Phát hành một bản cập nhật

1. Tăng `version` trong `ui/src-tauri/tauri.conf.json` (vd. `0.2.0`; `vnvr-core` lấy cùng số này).
2. Ghi chú phát hành (hiện trong hộp thoại cập nhật của app): tạo `docs/release-notes/v0.2.0.md`,
   hoặc viết vào tag có chú thích.
3. `git tag -a v0.2.0 -m "VNVR 0.2.0" && git push origin v0.2.0`.
4. Workflow build ba bộ cài, ký gói cập nhật (`VNVR_<ver>_aarch64.app.tar.gz`,
   `VNVR_<ver>_x64.app.tar.gz`, `VNVR_<ver>_x64-setup.exe`, mỗi gói kèm `.sig`), chạy
   `ui/scripts/updater-manifest.mjs` để tạo `latest.json`, rồi tạo **Release nháp**.
5. Kiểm Release nháp trong `vnvr-app/vnvr-desktop` (cài thử nếu được), rồi bấm **Publish release**. Từ lúc đó app ở máy người dùng
   thấy bản mới (khi mở app nếu bật tự kiểm tra, hoặc khi bấm *Kiểm tra cập nhật*). Chỉ Release
   *latest* (không nháp, không pre-release) được tính, đó là kênh "Ổn định".

Rút một bản lỗi: chuyển Release đó về nháp hoặc pre-release; `latest` quay về bản trước. Máy đã cập
nhật thì không tự hạ cấp: phát hành bản sửa với số phiên bản cao hơn.

### Điều app làm khi cập nhật

- **Hỏi trước:** hộp thoại có phiên bản, ghi chú phát hành, *Cài và khởi động lại* / *Để sau*. Đang
  ghi hình trên máy thì báo rõ việc ghi sẽ tạm dừng.
- **Windows:** plugin chạy bộ cài NSIS ở chế độ `passive` (UAC hỏi quyền admin) rồi thoát app. Hook
  dừng dịch vụ `vnvr-core` (core tắt go2rtc, vnvr-ai), dừng go2rtc/vnvr-ai còn sót trong thư mục cài,
  chép file, đăng ký và chạy lại dịch vụ, rồi mở lại app.
- **macOS:** tải và kiểm chữ ký xong mới dừng core (kể cả core của LaunchAgent hay core để chạy tiếp
  vì đang ghi), chép `VNVR.app` và `core.db` hiện tại sang
  `~/Library/Application Support/VNVR/updates/previous`, thay bundle, khởi động lại; app mới chạy
  core mới.
- **Sau khi mở lại:** app đợi core trả lời `hello` với đúng phiên bản mới, tối đa 30 giây. Được thì
  báo "VNVR đã lên phiên bản …" và xóa bản chép. Không được thì hiện hộp thoại *Cập nhật chưa hoàn
  tất*: trên macOS có nút **Quay lại phiên bản trước** (đưa app và database cũ về, thay đổi từ lúc
  cập nhật bị mất; lần tự kiểm tra sau bỏ qua bản lỗi), trên Windows có nút mở trang phát hành và
  thư mục log (plugin không giữ bộ cài cũ, cài lại dịch vụ cần quyền admin).

### Thử cập nhật trên máy (không cần khóa thật)

Tạo khóa thử ngoài repo, build hai phiên bản trỏ vào máy chủ `127.0.0.1`:

```sh
cd ui
pnpm tauri signer generate --ci -w /tmp/vnvr-test.key -p test
# /tmp/e2e.conf.json:
# {"plugins":{"updater":{"pubkey":"<nội dung /tmp/vnvr-test.key.pub>",
#   "endpoints":["http://127.0.0.1:8787/latest.json"],"dangerousInsecureTransportProtocol":true}}}
CI=true pnpm bundle --bundles app --config /tmp/e2e.conf.json            # bản 0.1.0, chép VNVR.app ra chỗ khác
go -C ../scripts/build-sidecars run . -version 0.2.0
export TAURI_SIGNING_PRIVATE_KEY="$(cat /tmp/vnvr-test.key)" TAURI_SIGNING_PRIVATE_KEY_PASSWORD=test
CI=true pnpm bundle --bundles app --config /tmp/e2e.conf.json \
  --config '{"version":"0.2.0","bundle":{"createUpdaterArtifacts":true}}'
# đổi tên src-tauri/target/release/bundle/macos/VNVR.app.tar.gz(.sig) thành VNVR_0.2.0_aarch64.app.tar.gz(.sig)
# vào một thư mục, rồi:
node scripts/updater-manifest.mjs --dir <thư mục> --version 0.2.0 --base-url http://127.0.0.1:8787 --out <thư mục>/latest.json
python3 -m http.server 8787 --bind 127.0.0.1 -d <thư mục>
```

Chạy bản 0.1.0 với `VNVR_DATA_DIR=<thư mục thử>` để không đụng dữ liệu thật, vào *Cài đặt → Giới
thiệu → Kiểm tra cập nhật*.
