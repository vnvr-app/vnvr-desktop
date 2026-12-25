**English** · [Tiếng Việt](relay-licence.vi.md)

# Relay licence and TURN limits

Code: `relay/internal/licence`, `core/internal/hub/proto/licence.go`. A Relay without the settings below applies no plan.

## Format

```
vnvr1.<B64 payload JSON>.<B64 Ed25519 signature>
signature over "vnvr-licence-v1\n" ‖ payload
```

At most 2048 characters.

| Claim | Meaning |
|---|---|
| `id` | licence id (for `LICENCE_REVOKED`) |
| `hub` | Hub id it is bound to (required) |
| `plan` | plan name (required) |
| `turnBytes` | TURN bytes per UTC month |
| `turnSessions` | simultaneous TURN sessions |
| `iat`, `exp` | unix seconds (`exp` required) |
| `acct` | account; its Hubs share the monthly bytes |

Status values: `ok`, `invalid`, `expired`, `wrong_hub`, `revoked`.

## Commands

```sh
cd relay
go run ./cmd/vnvr-licence keygen -out ~/secure/licence.key     # prints LICENCE_PUBLIC_KEY=...
go run ./cmd/vnvr-licence issue -key ~/secure/licence.key -hub <hub_id> -days 31 -turn-gb 100 -turn-sessions 8
go run ./cmd/vnvr-licence verify -pub <public key> -hub <hub_id> <licence>
```

## Limits

| Condition | Effect |
|---|---|
| Over the monthly bytes or session count | TURN still issued with `limit: "turn_quota"` / `"turn_sessions"`; the Hub sends the sub-stream (`quality: "standard"`) for sessions through TURN |
| `TURN_REQUIRE_LICENCE=1`, no valid licence | STUN only |
| `TURN_REQUIRE_LICENCE=1`, licence signed by `FREE_LICENCE_PUBLIC_KEY` | Always plan `free`, capped by the `LIMIT_TURN_*` values; over the limit no TURN is issued |
| `SIGNAL_REQUIRE_LICENCE=1`, no valid licence | Cannot connect to the Relay |

Variables: [relay/README.md](../../relay/README.md#configuration-environment-variables).
