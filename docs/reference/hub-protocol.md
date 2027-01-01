**English** · [Tiếng Việt](hub-protocol.vi.md)

# Hub protocol v1

Between the **Hub** (VNVR Desktop in the Hub role), a **Client** (VNVR Desktop connected to another Hub, or a phone app) and the **Relay**.
Code: `core/internal/hub/proto` (test vectors in `testdata/vectors.json`), `core/internal/rpc/hub.go`, `ui/src/core/types.ts`.
After a protocol change run `go test ./internal/hub/proto -update`.

```
Client ──WSS──► Relay ◄──WSS── Hub ──LAN──► NVR/camera
   ╰──────── WebRTC (DTLS/SCTP; host → STUN → TURN) ──────╯
```

## Keys and identifiers

| Key | Type | Vault entry |
|---|---|---|
| Hub key | Ed25519 (32-byte seed stored) | `hub/key` |
| Client key | Ed25519 | `hub/client-key` |

- `ID(pub) = lower(base32_nopad(sha256(pub)))[:16]`, for the Hub and for Clients.
- Binary fields are base64url without padding (`B64`).
- The X25519 sealing key is derived from the Ed25519 key.

## Pairing link

```
vnvr://pair?v=1&hub=<hub_id>&pk=<B64 hub_pub>&t=<B64 16-byte token>&lan=<ip:port>[&lan=…]&n=<Hub name>
```

- The token is single use and expires after 5 minutes.
- `lan`: 1–8 addresses of the pairing server; only private, link-local or loopback.
- `hub` must equal `ID(pk)`. A higher `v` means the app must be updated.
- A handover link adds `ho=1`, optionally `md=<7|30|90>` (maintenance days asked for) and `in=<installer name>`.
- `n` and `in` are cut to 64 bytes.

**SAS:** `HKDF-SHA256(ikm = hub_pub ‖ client_pub ‖ token, info = "vnvr-sas-v1", 4 bytes)`, read as a big-endian number `mod 10^6`, shown as `123 456`.

## Pairing API

HTTPS (TLS 1.3) on the Hub's private addresses, random port, open for 5 minutes or until pairing ends. The self-signed certificate carries the Hub key; the Client pins it to `pk`.

`POST /v1/pair`:

```json
{ "token": "<B64>", "clientPub": "<B64>", "name": "Front desk", "platform": "desktop", "sig": "<B64>", "maintenance": false }
```

- `sig = Ed25519(client_key, "vnvr-pair-v1\n" ‖ token ‖ hub_id ‖ client_pub)`.
- `platform`: `desktop`, `ios`, `android`, `hub`. `maintenance` only for a handover link.
- The request waits up to 2 minutes for the Hub owner to accept.
- Limits: body ≤ 4 KB; 10 requests per minute per IP.

| Answer | Meaning |
|---|---|
| 200 | `PairResponse = {body, sig}` |
| 401 `token` | Token wrong, used or expired |
| 403 `rejected` | Owner rejected |
| 408 `timeout` | Not confirmed in time |
| 409 `busy` | Another request is waiting |

The token is consumed by the first valid request.

`body` is the JSON of `PairGrant` as a string; `sig = Ed25519(hub_key, "vnvr-grant-v1\n" ‖ body)`:

```json
{ "v": 1, "hubId": "…", "hubPub": "…", "hubName": "Home", "clientId": "…", "role": "viewer",
  "channels": [{"deviceId": "ab12cd", "channel": 1}], "relay": "wss://relay.example.com",
  "direct": ["192.168.1.10:41234"], "ts": 1765900000, "handover": {"maintenanceUntil": 0, "removed": 0} }
```

Empty `channels` means every channel. `handover` only after a handover.

## Sealed packet

```json
{ "v": 1, "to": "<recipient ID>", "from": "<sender ID>", "pk": "<B64 sender Ed25519>",
  "eph": "<B64 ephemeral X25519>", "nonce": "<B64 24 bytes>", "ct": "<B64>", "sig": "<B64>" }
```

- `shared = X25519(eph_priv, X25519(recipient_ed_pub))`; `key = HKDF-SHA256(shared, salt = eph_pub ‖ recipient_x_pub, info = "vnvr-seal-v1", 32)`.
- `ct = XChaCha20-Poly1305(key, nonce, payload, aad = H)`, `H = "vnvr-seal-v1\n" ‖ to ‖ "\n" ‖ from ‖ "\n" ‖ eph ‖ nonce`.
- `sig = Ed25519(sender_key, H ‖ ct)`. The receiver checks `from == ID(pk)`, the signature and `to`.
- A Hub accepts paired Clients only; a Client accepts only the pinned `hub_pub`.
- Payload: `{type, session, ts, sdp?, reason?, client?, ownTurn?, ice?}`. Rejected when `ts` differs by more than 60 s or the nonce was seen within 2 minutes.

| `type` | Direction | Content |
|---|---|---|
| `connect` | Client → Hub | `session` (16 random bytes, B64), `client` (version), `ownTurn: true` (takes `ice` from the `accept`) |
| `accept` | Hub → Client | `ice?` ([the owner's own TURN](#the-owners-own-turn)) |
| `reject` | Hub → Client | `reason`: `not_paired`, `clock`, `busy`, `disabled`, `bad_request` |
| `offer` | Client → Hub | `sdp` with ICE gathered (no trickle) |
| `answer` | Hub → Client | `sdp` with ICE gathered |

A Client that receives `not_paired` has been revoked and must pair again on the LAN.

## Relay (WebSocket)

`wss://<relay>/v1/ws`, JSON text messages of at most 64 KB; field `t` is the type.

| Message | Direction | Fields |
|---|---|---|
| `challenge` | Relay → any, on open | `nonce` (32 bytes), `proto: 1`, `relay` (version) |
| `auth` | Hub → Relay | `pk`, `sig = Ed25519(hub_key, "vnvr-relay-auth-v1\n" ‖ nonce)`, `licence?` |
| `client` | Client → Relay | |
| `ready` | Relay → | `hub` + `usage` (Hub) or `conn` (Client) |
| `signal` | Client → Relay | `to: hub_id`, `session`, `packet` |
| `signal` | Relay → Hub | `from: conn`, `session`, `packet` |
| `signal` | Hub → Relay | `to: conn`, `session`, `accept?`, `packet` |
| `signal` | Relay → Client | `from: hub_id`, `session`, `packet`, `ice?`, `limit?` |
| `ice` | Relay → Hub | `session`, `ice`, `limit?` |
| `usage` | Hub → Relay | asks for plan and TURN usage |
| `usage` | Relay → Hub | `usage: {plan, licence?, licenceId?, licenceExp?, metered, turnBytesUsed, turnBytesCap, turnSessions, turnSessionsCap, periodStart, resetAt}` |
| `error` | Relay → | `code`, `session?` |

- Error codes: `unavailable`, `rate_limited`, `bad_request`, `auth`, `replaced`.
- `auth` or `client` must be sent within 10 s. A second login with the same `hub_id` replaces the first (`replaced`).
- An unknown and an offline `hub_id` both give `unavailable`.
- The Hub pings every 25 s and reconnects with 1–60 s backoff, ±30% jitter.
- Default rate limits: 30 packets/min per IP, 120/min per `hub_id` ([relay/README.md](../../relay/README.md#configuration-environment-variables)).

**TURN credentials**, attached when the Hub answers with `accept: true`:

```
username   = "<unix expiry>:<hub_id>.<session>"
credential = base64(HMAC-SHA1(TURN_SECRET, username))
```

Lifetime 600 s by default (`TURN_TTL_SECONDS`). `limit` is `turn_quota` or `turn_sessions` when the Hub is over its plan; see [relay-licence.md](relay-licence.md).

### The owner's own TURN

The owner of a Hub may save their own Cloudflare Realtime TURN key (`hub.turn.set`). For a `connect` with `ownTurn: true` the Hub then asks Cloudflare for credentials (`POST https://rtc.live.cloudflare.com/v1/turn/keys/<key ID>/credentials/generate-ice-servers`, at most 3 s) and puts the ICE servers in the sealed `accept`, where the relay can neither read nor change them. Both ends use these and ignore the relay's `ice` and `limit`: this video costs the relay nothing, so it keeps its quality.

- The API token is kept in the Hub's vault and goes only to Cloudflare. A Client gets credentials that last 24 h; they are not cut short when it is revoked. Cloudflare ends a relayed session when its credentials expire, and the Client connects again.
- When Cloudflare refuses or does not answer, the `accept` has no `ice`, the relay's servers are used, and the Hub does not ask again for 30 s.
- A Client that does not send `ownTurn` gets the relay's servers as before. Sessions through the Hub's direct port need none.

## Opening a session

1. The Client connects, receives `challenge`, sends `client`.
2. It sends `connect`. The Hub checks pairing, clock and the session limit (8 per Hub, one per paired device; a new session replaces that device's old one).
3. Both probe TURN over UDP (at most 0.7 s) and keep the address that answers, else the whole list. The Client opens DataChannel `rpc`, creates the offer, waits for a relay (or server-reflexive) candidate plus 0.3 s, at most 5 s.
4. The Hub answers after gathering.
5. A session not connected within 20 s is dropped.

Path reported: `relay` if either candidate is a relay; `lan` if both are host; otherwise `p2p`.
A Client on the same network connects directly first: [hub-discovery.md](hub-discovery.md#direct-signaling).
`VNVR_HUB_FORCE_RELAY=1` in the core's environment forces TURN (testing).

## DataChannels

### `rpc`

Reliable, ordered. JSON-RPC 2.0 lines as in [local-rpc.md](local-rpc.md), treated as a byte stream: each DataChannel message ≤ 16 KiB, one line ≤ 16 MB.
The first call is `hello {proto: 1, client, caps}` → `{proto, hubId, hubName, version, clientId, role, channels?, perms, caps, direct?}`.
Capabilities: `media-fmp4`, `ai-search`, `ai-stats`, `ai-violations`, `ai-objects`, `phone-camera`, `computer-recordings`.
Before closing a session the Hub sends `session.closed {reason: "revoked"|"closed"|"disabled"}`.

### `media:<trackId>`

Remote `live.open`/`playback.open` return `{trackId, codec}`; the Client opens `media:<trackId>`. Each message starts with one type byte:

| Byte | Direction | Content |
|---|---|---|
| `o` | Client → Hub | JSON `{codecs}` (MSE codecs the player supports) |
| `m` | Hub → Client | MSE MIME string, before any data |
| `c` | Hub → Client | part of a fragment |
| `e` | Hub → Client | last part (or whole) of a fragment |
| `x` | Hub → Client | error text; the Hub closes the channel |

- First fragment: init segment (`ftyp`+`moov`); then `moof`+`mdat`. Data per message ≤ 16 KiB; reassembled fragment ≤ 32 MB.
- Congestion: above 2 MB of send buffer the Hub drops whole fragments up to the next keyframe, and resumes below 512 KB.
- Close with `live.close` or by closing the channel.

## Remote methods and roles

Any other method returns `1002` before reaching a handler.

| Method | Permission |
|---|---|
| `hello` | — |
| `devices.list` (channels filtered; host, port, URL and serial removed) | view |
| `live.open`, `live.close`, `snapshot.get` | view |
| `events.list`, `events.snapshot`, `events.subscribe`, `events.unsubscribe` | view |
| `ai.stats` | view |
| `recordings.search`, `playback.open`; with `source: "computer"` the recordings on the Hub's own computer (its recording folder, disk or NAS) instead of the recorder's. Only when `caps` has `computer-recordings`: an older Hub ignores `source` and answers for the recorder. The track ends at the first gap in the files (`x`); open again at the next recording. | playback |
| `ptz.move`, `ptz.stop`, `ptz.preset.goto` | ptz |
| `talk.open`, `talk.data`, `talk.close` | talk |
| `access.list`, `access.revoke` | admin |
| `ai.status` (state only), `ai.live.start/stop/list`, `ai.search`, `ai.scan.status/cancel/notify`, `ai.appearance.picture` | search |
| `ai.rules.types`, `ai.violations.list/review/picture`, `ai.objects.list`, `ai.plates.search`, `ai.plates.classes.get` | search |
| `discovery.scan`, `devices.add`, `devices.update`, `devices.remove` | devices |
| `phonecam.open`, `phonecam.data`, `phonecam.close` | devices |

`phonecam.*` makes the calling phone a camera of the Hub (vendor `phone`, one per paired client; the first `open` adds it to the device list). `phonecam.open {name}` → `{camId, deviceId, name}`; `phonecam.data {camId, frames?: [{t, d}]}` → `{wanted, key}`, with `t` in ms on a steady clock and `d` one H.264 picture (Annex B, base64, at most 2 MiB; one that stands on its own carries SPS and PPS). The phone makes one call at a time and at least one every 5 s, and sends pictures only after `wanted: true`; `key: true` asks for a picture that stands on its own. The camera closes after 12 s without a call, with the session, or when the device is removed from the Hub.

| Role | Permissions |
|---|---|
| `owner` | view, playback, ptz, talk, admin, search, devices |
| `operator` | view, playback, ptz, talk |
| `viewer` | view |

- `devices` (finding, adding, editing and removing the Hub's devices) is left out of `perms` when the access is limited to some channels. `devices.add` and `devices.update` answer `{device}` with address and serial removed, as in `devices.list`; a `devices.update` that changes the address must carry the password. The login is sent over the end-to-end encrypted session, stored by the Hub only, and the addition is in the Hub's audit log with the Client's name.
- Access can be limited to `[{deviceId, channel}]` (empty: all). Checked on every call and when a media channel opens.
- A Client past `expiresAt` is treated as not paired.
- `access.list` → `{clients: [{id, name, platform, role, access?, expiresAt?, pairedAt, lastSeen?, online, self?}]}`; `access` is `installer` or `maintenance`. `access.revoke {id}` cannot remove the caller.
- When a role or channel list changes, that Client receives `devices.changed {role, perms}`.

## Local RPC `hub.*`

| Method | Params → result |
|---|---|
| `hub.status` | → `HubStatus` |
| `hub.config.set` | `{role?, relayMode?, relayUrl?, name?, discoverable?}` → `HubStatus`. `role`: `standalone`/`hub`/`client`; `relayMode`: `cloud`/`self`/`lan`. A self-hosted URL must be `wss://`, or `ws://` to `localhost`/`127.0.0.1` |
| `hub.turn.set` | `{keyId, token}` → `HubStatus` with `ownTurn {keyId, state?}`. Tries the key with Cloudflare before saving it; both empty removes it. The token is never returned. `state`: `ok`, `refused`, `unreachable` (last request) |
| `hub.pair.start` | `{role, channels?}` → `PairingState` |
| `hub.pair.confirm` / `hub.pair.cancel` | `{accept}` / — |
| `hub.clients.list` / `update` / `revoke` | — / `{id, role, channels}` / `{id}` |
| `hub.sessions.list` / `close` | — / `{id}` |
| `hub.connect.preview` | `{link}` → `{hubId, hubName, sas, handover?}` |
| `hub.connect.pair` | `{link, allowMaintenance?}` → `HubStatus` |
| `hub.connect.forget` | → `HubStatus` |
| `hub.handover.start` | `{maintenanceDays: 0\|7\|30\|90, installer?}` → `PairingState` |
| `hub.remote.access.list` / `revoke` | — / `{id}` |
| `hub.remote.devices.scan` | params and result of `discovery.scan`, run by the viewed Hub |
| `hub.remote.devices.add` | params of `devices.add` without `groupId` (`1200` with it) → `{device}` with a `r-` id. Always adds to the Hub, never to this computer |
| `hub.cloud*` | see [local-rpc.md](local-rpc.md#vnvr-cloud-hubcloud) |

Notifications: `hub.changed`, `hub.clients.changed`, `hub.sessions.changed`, `hub.cloud.changed`.
Settings: `hub.role`, `hub.relay`, `hub.name`, `hub.remote`, `hub.discoverable`, `hub.direct.port` (`settings.set` cannot write `hub.*`).

## A Hub's devices on the Client

- `devices.list` adds them with `id = "r-" + <id on the Hub>` and `remote: {hubId, hubName}`.
- `live.open`/`playback.open` return a ticket of the local gateway (`mseUrl`; `webrtcUrl` empty).
- Events get a `r-` device id and a negative event id.
- `devices.update` and `devices.remove` with a `r-` id change the device on the Hub.
- While the Hub is online, `HubStatus.remote.manage` says whether this Client may manage its devices: `ok`, `role` (not an owner), `cameras` (an owner of some cameras only) or `version` (the Hub's VNVR is too old, before the `devices` permission). Absent when offline. The Client refuses the four calls on its own with `1002` or `1104` when it is not `ok`; the Hub checks again.
- Unsupported on remote devices (`1104`): `devices.refresh`, `recording.*`, AI settings, `clip.start` on a remote track.
- On network loss the core reconnects (1–60 s); playing tracks receive `stream.state` `reconnecting`, then `closed`.

## Errors

| Code | When |
|---|---|
| `1002` | Method not allowed remotely, or role/channel list forbids it |
| `1003` | Unknown (or not granted) device, channel or track |
| `1103` | Hub or Relay unreachable |
| `1200` | Bad, expired or used link; invalid Relay URL |

## Installer handover over Hub pairing

1. On the Hub: `hub.handover.start {maintenanceDays, installer}`. Role granted: `owner`, all channels.
2. The customer's app shows the installer name and asks whether to keep maintenance access (default no). `PairRequest.maintenance` carries the answer.
3. The installer compares the SAS and accepts.
4. Before signing, every other `owner` Client and every Client with `access` becomes `operator` with `access = "maintenance"` and `expiresAt = now + md days` (if allowed and `md > 0`), else it is removed. Other Clients are unchanged. A failure answers 500 and nothing is signed.
5. The Hub removes expired Clients every minute. The new owner can call `access.revoke` at any time.
