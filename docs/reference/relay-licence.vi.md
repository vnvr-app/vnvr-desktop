[English](relay-licence.md) · **Tiếng Việt**

# Licence của Relay và hạn mức TURN

Mã nguồn: `relay/internal/licence`, `core/internal/hub/proto/licence.go`. Relay không đặt các biến dưới đây thì không áp gói nào.

## Định dạng

```
vnvr1.<B64 JSON>.<B64 chữ ký Ed25519>
chữ ký trên "vnvr-licence-v1\n" ‖ JSON
```

Tối đa 2048 ký tự.

| Trường | Nghĩa |
|---|---|
| `id` | id licence (cho `LICENCE_REVOKED`) |
| `hub` | id Hub được gắn (bắt buộc) |
| `plan` | tên gói (bắt buộc) |
| `turnBytes` | số byte TURN mỗi tháng UTC |
| `turnSessions` | số phiên TURN cùng lúc |
| `iat`, `exp` | giây unix (`exp` bắt buộc) |
| `acct` | tài khoản; các Hub cùng tài khoản dùng chung số byte tháng |

Trạng thái: `ok`, `invalid`, `expired`, `wrong_hub`, `revoked`.

## Lệnh

```sh
cd relay
go run ./cmd/vnvr-licence keygen -out ~/secure/licence.key     # in LICENCE_PUBLIC_KEY=...
go run ./cmd/vnvr-licence issue -key ~/secure/licence.key -hub <hub_id> -days 31 -turn-gb 100 -turn-sessions 8
go run ./cmd/vnvr-licence verify -pub <khóa công khai> -hub <hub_id> <licence>
```

## Hạn mức

| Điều kiện | Kết quả |
|---|---|
| Vượt số byte tháng hoặc số phiên | Vẫn cấp TURN kèm `limit: "turn_quota"` / `"turn_sessions"`; Hub gửi luồng phụ (`quality: "standard"`) cho phiên đi qua TURN |
| `TURN_REQUIRE_LICENCE=1`, không có licence hợp lệ | Chỉ STUN |
| `TURN_REQUIRE_LICENCE=1`, licence ký bằng `FREE_LICENCE_PUBLIC_KEY` | Luôn là gói `free`, không quá các giá trị `LIMIT_TURN_*`; vượt thì không cấp TURN |
| `SIGNAL_REQUIRE_LICENCE=1`, không có licence hợp lệ | Không nối được Relay |

Biến môi trường: [relay/README.vi.md](../../relay/README.vi.md).
