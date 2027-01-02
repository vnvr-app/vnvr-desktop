**English** · [Tiếng Việt](local-rpc.vi.md)

# Local RPC v1 (vnvr-core ⇄ desktop UI)

Go types: `core/internal/rpc`, `core/internal/model`. TypeScript types: `ui/src/core/types.ts`. Change all three together with this document.

## Transport

- JSON-RPC 2.0, one JSON message per line (`\n`), at most 16 MB.
- Windows: named pipe `\\.\pipe\vnvr-core`. macOS/Linux: unix socket `<dataDir>/core.sock`, mode `0600`.
- `<dataDir>`: `%LOCALAPPDATA%\VNVR`, `~/Library/Application Support/VNVR`, `$XDG_DATA_HOME/vnvr`.
- `vnvr-core` writes `<dataDir>/core.token` (32 random bytes, hex) at start. The first call must be `hello` with it, else `1001` and the connection closes.
- In the app, the Tauri shell reads the token and exposes `rpc(method, params)` and the `core://notify` event to the webview.

Times are RFC 3339; `data` fields are base64; channels start at 1.

## Error codes

`1001` bad token · `1002` forbidden · `1003` not found · `1101` wrong device login · `1102` device account locked · `1103` unreachable · `1104` unsupported · `1105` encrypted video, its password missing or wrong · `1200` invalid parameters.
`message` is an English sentence usable as a translation key.

## Devices and discovery

| Method | Params → result |
|---|---|
| `hello` | `{proto: 1, client, token}` → `{proto, coreVersion, role}` |
| `devices.list` | → `{devices, groups?, order?: {[unitId]: string[]}}`; keys are `<deviceId>:<channel>`, unit is a recorder id or `g:<groupId>` |
| `devices.add` | `{host, port?, vendor?, username, password, name?, rtspUrl?, groupId?, source?, videoKey?, askVideoKey?}` → `{device}`; `videoKey` is the password of the device's stream encryption. With `askVideoKey` a missing one answers `1105`, without it the device is added with `info.videoLock` `"needed"`. `videoLock`: `""`, `"open"`, `"needed"`, `"wrong"`, `"foreign"` (cannot be opened) |
| `webcams.list` | → `{supported, webcams: [{id, name, deviceId?}]}`: cameras of this computer (Windows, macOS), without opening them. Add one with `devices.add` `{vendor: "webcam", serial: <id>, host: "", username: "", password: "", name?}`, which opens it once. This computer only. Vendor `phone` is a paired phone's own camera: only the phone adds it (`phonecam.*`, [hub-protocol.md](hub-protocol.md)) |
| `devices.update` | `{deviceId, name?, username?, password?, host?, port?, rtspUrl?, serial?, groupId?, videoKey?}` → `{device}`; a new address, login or `videoKey` is tested before saving (`videoKey: ""` forgets it) |
| `devices.remove` / `devices.refresh` | `{deviceId}` |
| `devices.events.get` | `{deviceId}` → `{on, recording: [{channel, ai}], alerts: number[], flows: [{id, name}], clips: number[]}`: whether VNVR listens to the device's own events, and what relies on them. `recording`: channels recorded around events (`ai`: VNVR's AI still starts them); `alerts`: channels with a camera alert rule, `0` is the device itself; `clips`: channels whose event clips go to the user's storage. Only devices with `"events"` in `capabilities` report any |
| `devices.events.set` | `{deviceId, on}` → `{device}`; applied at once and kept over a restart. Off closes the subscription and ends the events still open: nothing from the device is stored, published or pictured, and nothing is triggered by it. VNVR's own AI events go on. An off device has `eventsOff: true`. This computer only |
| `devices.order.set` | `{unitId, keys}`; empty `keys` restores the default order |
| `devices.exportQr` | `{deviceId}` → `{qr, qrSize, serial, name}` (Dahua/KBVision) |
| `groups.add` / `update` / `remove` | `{name, deviceIds?, channels?}` / `{groupId, name, channels?}` / `{groupId}`; names 1–100 characters. `deviceIds`: single-channel devices, which move into this one group (`groupId`). `channels`: `[{deviceId, channel}]` of recorders, which stay in their recorder and may be in several groups; `update` replaces the list, and leaves it when absent |
| `discovery.scan` | `{timeoutMs?}` (default 3000, max 10000) → `{found}` |
| `diag.report` | `{deviceId?, reportId?, labelModel?, symptom?, appVersion?}` → `{reportId, text}`; no passwords, user names, serials or addresses |
| `diag.debug.get` / `set` | — / `{on}` → `{on, until?}`; turns off after 24 hours |
| `devices.time.get` / `sync` | `{deviceId}` → `{supported, deviceTime?, computerTime, driftSeconds, zoneDiffers?, ok}`; `ok` within 60 s |
| `system.info` | → `{coreVersion, go2rtcVersion?, clipBoxes?}`; `clipBoxes`: this computer can draw AI boxes on a clip |

## Video, audio and PTZ

| Method | Params → result |
|---|---|
| `live.open` | `{deviceId, channel, stream: "main"\|"sub", check?, again?}` → `{trackId, webrtcUrl, mseUrl, token, expiresAt, codec, quality?}` |
| `live.close` | `{trackId}` |
| `snapshot.get` | `{deviceId, channel}` → `{mime, data}` |
| `recordings.search` | `{deviceId, channel, from, to, source?}` (≤ 8 days) → `{recordings: [{start, end, event}]}`; `source: "computer"`: this computer's own recordings |
| `playback.open` | `{deviceId, channel, start, stream, speed?, source?, check?}` (`check` first looks whether the recording is encrypted: `1105`; `speed` 1, 2, 4, 8) → as `live.open`; `source: "computer"` plays this computer's files and ends at the first gap |
| `clip.start` / `clip.stop` | `{trackId, boxes?}` → `{clipId, path}` / `{clipId}` → `{path, bytes, sha256}`; MP4 in `Movies/VNVR` or `Videos/VNVR`, at most 2 hours |
| `clip.boxes.cancel` | `{clipId}`. With `boxes` (live only: `{people, vehicles, others, zones?, trimMs?, labels?, glyphs?, plates?, icons?, badge?, brand?}`), a second file `…-AI.mp4` is made after the clip stops; the clip itself is unaltered. `clip.stop` then answers `boxes: true` and `clip.boxes` notices follow: `{clipId, state, progress, path?, bytes?}` |
| `image.save` | `{deviceId, channel, data}` (JPEG/PNG ≤ 10 MB) → `{path, sha256}` in `Pictures/VNVR` |
| `ptz.move` | `{deviceId, channel, pan, tilt, zoom}` (−1…1); resend every ≤ 300 ms, stops after 500 ms of silence |
| `ptz.stop` / `ptz.preset.goto` | `{deviceId, channel}` / `{deviceId, channel, preset}` (from 1) |
| `talk.open` | `{deviceId, channel}` → `{talkId, sampleRate}` |
| `talk.data` / `talk.close` | `{talkId, data}` (16-bit mono PCM, little-endian) / `{talkId}`; closes after 5 s of silence |

Playback in the webview: MSE over `mseUrl?token=…` (go2rtc `/api/ws` protocol). The token works once, for 60 s. See [media.md](media.md).

## Events, alerts and notifications

| Method | Params → result |
|---|---|
| `events.list` | `{deviceId?, channel?, kind?, from, to, limit?}` (≤ 31 days; limit 200, max 1000) → `{events}`, newest first; kept 30 days. Reports of a device that repeat (same channel and kind, short pause) are one event: `events.new` comes again with the same `id` and no `end` when it goes on |
| `events.snapshot` | `{id}` → `{mime, data}`; at most one picture per channel per 15 s; none for `videoloss`, only for an alert about to be sent for the device's `motion` and `other`, and black ones are dropped |
| `alerts.rules.list` | → `{rules: [{deviceId, channel, rule: {camera?, ai?}}]}`; channel 0 is the device default |
| `alerts.rules.set` | `{deviceId, channel, scope: "camera"\|"ai", part\|null}` → `{rules}` |
| `alerts.recent` | `{limit?}` → the last 50 checks: `sent`, `no-rule`, `rule-off`, `kind`, `zone`, `schedule`, `stale`, `cooldown`, `no-provider`, `quiet` |
| `notify.config.get` | → `{identities: NotifyIdentity[], webhook, ready}`; tokens, sign-ins and URLs are never returned. `ready`: ids that are on and can send |
| `notify.config.set` | `{webhook?: {enabled, url?, secret?, quietStart?, quietEnd?}}`. Absent secret: keep; `""`: delete. URL ≤ 2048; secret 8–256; times `HH:MM` |
| `notify.identity.set` | `{id?, provider?, name, enabled, chats: [{id, name?}], quietStart?, quietEnd?, token?}` → `NotifyIdentity`. No `id`: adds a bot (`telegram`, `zalo`; `token` required). A token is checked with the provider before it is saved; absent: keep. ≤ 10 chats |
| `notify.identity.remove` | `{id, accept?}`. `1200` without `accept` while scenarios use it (`usedBy`). Removes the token or sign-in too |
| `notify.test` | `{id}` (an identity, or `webhook`) → `{sent}` |
| `notify.verify` | `{provider: "telegram"\|"zalo", token}` → `{botId, botName}`; saves nothing |
| `notify.link.start` | `{id, removeWebhook?}` → link state with a 6-digit `code`, valid 10 min; the chat that sends it is added |
| `notify.link.status` / `cancel` | `{id}` |
| `notify.signin.start` | Zalo Chat: `{id?, enabled, accept}` → sign-in state. `accept: true`: the user was told of the risk, else `1200`. `id`: sign the same account in again |
| `notify.signin.status` / `cancel` | → `{state, qr?, name?, id?, error?}`; `state`: `starting`, `qr` (`qr`: PNG, base64), `scanned`, `done` (`id`), `expired`, `declined`, `other` (not the account of `id`), `failed`, `stopped`. One sign-in at a time |
| `notify.threads` | `{id}` → `{items: [{id, name}]}`: friends (`user:…`) and groups (`group:…`) of a Zalo Chat account |
| `notifications.list` | `{limit?}` (100, max 200) → `{items, unread}` |
| `notifications.add` | `{kind, level: "info"\|"ok"\|"warn"\|"error", params?, link?, key?}` → `{item}` |
| `notifications.markRead` / `clear` | `{ids?}` / — → `{unread}` |
| `outages.get` | → `{config, status}`. `config`: `{enabled, waitSec (60–3600), send, to: [{account, chat}] (`{account: "webhook"}` for the webhook; with `send` at least one), quietStart?, quietEnd?, offDevices, offCameras: [{deviceId, channel}]}`. `status`: `{checked?, devices: [{id, name, state, since?, unstable?, refused?, cameras}], other}`; `state`: `ok`, `failing` (not long enough to tell), `lost`, `unknown`, `off`, `skipped` |
| `outages.history` | `{before? (id), limit? (≤ 200)}` → `{items: [{id, kind, deviceId?, channel?, device?, camera?, cameras?, start, end?, reason?}], more}`; `kind`: `device`, `camera`, `recording`, `diskFull`, `diskAway`, `vnvr`. Kept 365 days |
| `outages.config.set` | `config` → as `outages.get` |

- An alert goes to every ready provider outside its quiet hours. One alert per channel and part (camera, AI) within `cooldownSec` (0 → 60, max 86400). Events older than 5 minutes are dropped; the send queue holds 32; network and 5xx errors are retried (up to 4 attempts).
- Webhook body and signature: [webhooks-and-files.md](webhooks-and-files.md).
- The 200 newest notifications are kept. Kinds: `update.available`, `update.installed`, `update.failed`, `update.rolledBack`, `recording.paused`, `recording.offline`, `recording.online`, `ai.failed`, `relay.disconnected`, `hub.pairRequest`, `outage.lost`, `outage.back`, `outage.unstable`, `outage.steady`.
- Lost connections: a round every 30 s opens one TCP port per device; recorders with several channels are asked for the state of their cameras once a minute (linked devices every 2 minutes). A refused login is not tried again for 1 hour. `outages.changed` (no params) says that the answer of `outages.get` changed.

## AI

`ai.status`, detectors and model files: [ai-detectors.md](ai-detectors.md).

| Method | Params → result |
|---|---|
| `ai.settings.get` | `{deviceId, channel}` → `{enabled, available, running, provider?, error?, config, classes, download?}` |
| `ai.settings.set` | `{deviceId, channel, enabled?, kinds?, sensitivity?, zones?, cooldownSec?, rules?, plates?, people?}`; ≤ 4 zones of 3–12 points, `cooldownSec` 0–3600, ≤ 16 rules |
| `ai.download` | → `{state: "idle"\|"downloading"\|"done"\|"failed", received, total, error?}` |
| `ai.pause` | `{paused}` → status |
| `ai.background.set` | `{on}`: keep monitoring after the app closes |
| `ai.search` | `{channels (1–16), from, to (≤ 7 days), kinds?}` → `{results, coverage, jobId?}`; ≤ 1000 results per channel |
| `ai.scan.status` / `cancel` / `list` / `notify` | `{jobId}` / `{jobId}` / — / `{jobId, notify}`; finished jobs listed for 7 days |
| `ai.live.start` | `{channels (1–64), kinds?, notify?}` → `{watchId, since}`; ends with the connection |
| `ai.live.stop` / `list` | `{watchId}` / — |
| `ai.watch` | `{deviceId, channel, on}`; boxes arrive as `ai.tracks` |
| `ai.appearance.picture` | `{id}` → `{mime, data}` |
| `ai.objects.list` | `{channels, from, to, kinds?, classes?, colors?, colors2?, exactColor?, dirs?, confidence?, cursor?, limit?}` |
| `ai.seen.recent` | `{channels (1–64), before? (id), limit? (50, max 50), from?, to?, kinds?, classes?, violations?, object? (id), text? (max 40: part of a plate, known vehicle's or person's name)}` → `{seen, more}`: who and what left the picture last, newest first, each with `crossings`, `plate`, `vehicle` (known vehicle), `person` (recognised) and `violations`; notification `ai.seen.new` `{deviceId, channel}` when there is a new one. Not offered to paired phones |
| `ai.seen.scene` | `{id}` → `{mime, data, box}`: the camera's whole view when that object was seen best, unaltered, and the object's place in it (0..1). Kept in memory for the last 200; `not_found` for the others |
| `ai.stats` | `{channels, from, to, bucket?, utcOffsetMin?, classes?}`: counts per hour or day |
| `ai.counts.adjust` | `{deviceId, channel, from, vehicle?, person?, clear?}` |
| `ai.plates.search` | `{channels (1–64), from, to (≤ 31 days), plate: {text, mode: "exact"\|"prefix"\|"fuzzy"\|"pattern", maxDistance? (≤ 2, default 1)}, confidence?, classes?, colors?, limit? (50, max 200)}`; `mode: "all"` with `classes` or `colors` |
| `ai.plates.recent` | `{before? (id), readOnly?, limit? (50, max 200)}` → `{plates, more}`: vehicles read live, newest first; notification `ai.plates.changed` when there is a new one |
| `ai.plates.log` | `{text?, near?, status?: "read"\|"unread", deviceId?, channel?, class?, from?, to?, fromTime?, toTime? ("HH:MM"), list?: "yes"\|"no", group?, offset?, limit? (50, max 200)}` → `{plates, total, counts: {total, today, read, unread, listed}}`: every vehicle kept (30 days) on all cameras, newest first. `text` is any part of the plate or a pattern with `?` and `*`; `near` adds nearly equal plates; `fromTime` later than `toTime` runs over midnight; `list` and `group` match the vehicle list. `counts` ignore the filters. This computer only |
| `ai.plates.classes.get` / `set` | — / `{scheme: "off"\|"vn"\|"custom", classes?}`; ≤ 16 classes, id `[a-z0-9_-]{1,24}`, name ≤ 40 |
| `ai.rules.types` | → `{types: [{type, group, zone, classes, choices?, params, ready}]}` |
| `ai.violations.list` | `{channels? (≤ 64), from?, to?, status?: "new"\|"confirmed"\|"dismissed", types?, before?, limit? (≤ 200)}` → `{violations, unreviewed}` |
| `ai.violations.review` / `picture` | `{id, status, note? (≤ 500)}` / `{id}` |

### Known people (`ai.people.*`, this computer only)

| Method | Params → result |
|---|---|
| `list` | → `{people, review, available, maxPeople, maxFaces, goodFaces}`; face vectors are never returned |
| `add` / `rename` / `remove` | `{name ≤ 40, agreed: true}` / `{id, name}` / `{id}` |
| `face.add` / `face.remove` | `{personId, data}` (≤ 8 MB) → `{face?, reason?, like?, unlike?}` / `{id}`. `reason`: `no_face`, `many_faces`, `small`, `turned`, `dark`, `bright`, `blurred` |
| `seen` / `review` | `{review?, personId?, before?, limit?}` / `{id, right, learn?}` |
| `recent` / `learn` | — / `{id, personId}` |
| `actions.set` / `actions.test` | `{id, actions: {notice, message, picture, gapMin}}` (`gapMin` 10, 30, 60, 240, 720) → `{}` / `{sent}` |

### Vehicle log (`ai.gates.*`, `ai.visits.*`, `ai.vehicles.*`)

A core without it answers `1104`.

| Method | Params → result |
|---|---|
| `ai.gates.list` | `{utcOffsetMin}` → `{gates, paused}` with status and problems; the webhook secret is never returned |
| `ai.gates.set` | `{gate, turnOnPlates?}`; id `[a-z0-9_-]{1,32}`, name ≤ 60, 1–8 lanes, ≤ 32 gates, one gate per camera |
| `ai.gates.delete` | `{id}`; deletes its visits |
| `ai.gates.rollcall` | `{gateId, from, to}` (≤ 32 days) |
| `ai.gates.webhook.test` | `{gateId?, webhook}` → `{code, ms, error?}` |
| `ai.visits.list` | `{gateId, from, to, plate?, states?, unknown?, inside?, limit ≤ 500, pictures?}` |
| `ai.visits.update` | `{id, plate}` or `{id, close: true, note ≤ 200}` |
| `ai.visits.export` | filters + `{utcOffsetMin, format: "csv"\|"xlsx", labels?, words?}`, limit ≤ 50 000 |
| `ai.visits.alerts.get` / `set` | `{in, out, unknown, overstay, notice, message, picture, schedule?}` |
| `ai.vehicles.list` | `{query?}` |
| `ai.vehicles.set` | `{vehicles: [{plate, name, group, note}]}` (≤ 5000) → `{added, updated}` |
| `ai.vehicles.delete` | `{id}` |
| `ai.vehicles.export` / `parse` | `{format, labels?, template?}` / `{name, data}` (≤ 8 MB; `.xlsx`, `.csv`, `.tsv`, `.txt`) |

Notification `ai.gates.changed`. Visits are kept 400 days. Gate webhook: [webhooks-and-files.md](webhooks-and-files.md#gate-webhook-vehicle-log).

### Video analysis (`ai.lab.*`)

| Method | Params → result |
|---|---|
| `open` | `{path}` or `{url}`, `startSec?`, `seconds?` → status |
| `preview` | `{id}` → `{mime, data, videoUrl}` |
| `start` | `{id, kinds, sensitivity, zones, fps}` |
| `stop` / `cancel` / `close` / `status` | `{id}` |
| `list` | → `{jobs}` |
| `result` | `{id}` → totals, lines, objects, timing |
| `frames` / `picture` | `{id, from?, to?}` / `{id, object, n}` |
| `save` | `{name, text?, data?, folder?}` → `{path}` |

- Files: absolute path to a regular file (`mp4 m4v mov mkv ts mts m2ts 3gp h264 264 h265 265 hevc`), ≤ 64 GB.
- URLs: `rtsp`, `rtsps`, `http`, `https`, ≤ 2048 characters; encrypted HLS is refused.
- Analysis ≤ 600 s per video; stream capture 5–600 s (default 60); download ≤ 4 GB; one busy job, ≤ 4 sessions.

## Recording on this computer

| Method | Params → result |
|---|---|
| `recording.config.get` / `set` | `{enabled?, dir?, login?: {username, password}, retentionDays? (0–3650), minFreePercent? (5–90)}` → `{enabled, dir, defaultDir, offline?, fallback?, network?, retentionDays, minFreePercent, free, total, used, paused?, channels, keepAwake, background}`. `offline`: the chosen folder does not answer and recordings go to `fallback` until it does. `login` is for a Windows share, kept in the vault, never returned |
| `recording.folder.check` | `{dir, login?}` → `{dir, network, free, total, speed}`: tries a folder (writes and deletes a test file, `speed` in bytes/s) without choosing it |
| `recording.settings.get` / `set` | `{deviceId, channel, enabled, stream?, mode?: "continuous"\|"schedule"\|"events", schedule?, eventKinds?, preSeconds? (0–30), postSeconds? (0–120)}` → settings, `state`, `bitrate` |
| `recording.list` | `{deviceId, channel, from, to}` (≤ 31 days) → `{files: [{id, start, end, size, stream, trigger}]}` |
| `recording.open` | `{id}` → `{url, mime}`, valid 1 hour, supports Range |
| `storage.get` | `{refresh?}` → `{measuring, measuredAt?, error?, pictures: [{kind, count, bytes, kept, ages: [{days, count, bytes}]}], recordings: [{trigger, count, bytes}], saved, disk: {free, total}, recordingDisk?, clearing?, cleared?}`; measured in the background, ask again while `measuring` |
| `storage.folder.get` | — → `{dir, defaultDir, inUse, offline?, network?, free, total, away?}`: where automatic pictures go; `away`: earlier folders that do not answer |
| `storage.folder.set` | `{dir, login?}` → as `get`; `dir: ""` is the default. New pictures go to `VNVR-pictures-<id>` in it, or to the default folder while it is offline. Nothing is moved. Audited as `pictures.folder` |
| `storage.folder.check` | `{dir, login?}` → as `recording.folder.check` |
| `storage.pictures.clear` | `{kinds, before}` → as `storage.get`; runs in the background. Kinds: `events`, `objects`, `plates`, `violations`, `scan`, `people`. Records stay without a picture; confirmed violations, faces waiting for an answer and enrolled faces keep theirs. This computer only; the web interface asks for the password again. Audited as `pictures.clear` |

- Off by default. Defaults: `main`, `continuous`, pre 5 s, post 10 s.
- `schedule`: 168 characters from Monday 00:00 local; `-` off, `c` continuous, `e` events only.
- Files of about 10 minutes: `<dir>/<device>/<channel>/<day>/<time>-<main|sub>.mp4`. Recording pauses when the disk has under 10% or 10 GB free.

## Device tools and configuration

| Method | Params → result |
|---|---|
| `tools.scan` | `{timeoutMs?}` (3000, max 10000; whole scan ≤ 15 s) → `{hosts}` |
| `tools.connect` / `close` | `{host, port?, vendor?, mac?, username, password}` → `{id, vendor, info, caps}` / `{id}`; the login stays in memory for 30 idle minutes |
| `tools.activate` | `{host, port?, vendor: "hikvision"\|"dahua", mac?, password}` → `{username: "admin"}` |
| `tools.speed.start` / `cancel` | internet speed test against `speed.cloudflare.com`; progress as `tools.speed` |
| `devices.config.get` | `{deviceId, channel?, sections?}` |
| `devices.config.check` / `set` | `{deviceId, channel?, section, values, force?}` → `{ok, errors, warnings}`; `set` with warnings needs `force` |
| `devices.password.change` / `devices.reboot` | `{deviceId, password}` / `{deviceId}` |
| `discovery.network.set` | `{host, vendor, mac, username, password, network}` |

`devices.follow` reports `waiting` → `back`, `unchanged` or `lost` (up to 3 minutes).

## Security checks

| Method | Params → result |
|---|---|
| `security.report` | `{deviceId?}` → `{devices, lastRunAt?, nextRunAt?}` |
| `security.audit` | `{deviceId?}`: check now; read only; 40 s per device, 4 at a time, answers within 25 s |
| `security.fix` | `{deviceId, action: "upnp.off"\|"p2p.off"}` |
| `security.ack` | `{deviceId, findingId, ack}` |

| Finding | Severity | Check |
|---|---|---|
| `p2p` | info | vendor P2P/cloud is on |
| `upnp` | warn | UPnP is on |
| `password.default` / `password.weak` | critical / warn | the stored password is compared with lists; no other password is tried |
| `firmware.<CVE>` | per CVE | build date against `core/internal/security/vulns.json` |
| `telnet` / `ssh` | warn / info | TCP connect to 23 / 22 |
| `http` | info | port 443 closed |
| `onvif.anonymous` | warn | device information readable without a login |

Checks run 2 minutes after start (or a day after the last run), then every 24 hours.

## Installer, site and handover

| Method | Params → result |
|---|---|
| `installer.status` / `set` | — / `{enabled, name?}` |
| `installer.credentials.set` | `{username, password}`; memory only |
| `installer.bulkAdd` | `{devices (≤ 256), namePattern?, startNumber?, username?, password?}` → job; 4 at a time; `{n}`, `{nn}`, `{host}` |
| `installer.bulk.status` / `checklist` | → job / per-device checks |
| `handover.receive.start` | `{long?, fresh?}` → `{link, qr, qrSize, fingerprint, exp, long, listening, port?, pending}`; code lives 10 min, or 24 h with `long` |
| `handover.receive.stop` / `discard` / `preview` | — |
| `handover.receive.open` / `apply` | `{data}` / `{importId, plan, include?}` |
| `site.field.check` / `diagnose` / `audit` / `connect` / `clockSync` | `{deviceId}` |
| `site.field.ping` / `ports` / `trace` / `wan` | `{host}` / `{host, ports?}` (≤ 32) / `{host}` (macOS only) / — |
| `site.field.password` / `network` / `viewer` | `{deviceId, newPassword}` / `{deviceId, network}` / `{deviceId, newUser, newPassword}` |

`site.*` store methods and the package format: [handover.md](handover.md).

## Audit log and backup

| Method | Params → result |
|---|---|
| `audit.list` | `{from?, to?, kinds?, actor?, before?, limit? (100, max 500)}` → `{entries, next?}` |
| `audit.verify` | → `{ok, checked, firstId?, lastId?, badId?, problem?}`; `problem`: `edited`, `missing`, `start`, `truncated` |
| `audit.export` | `{from?, to?, kinds?, actor?}` → `{path, count}` (CSV in `Documents/VNVR`) |
| `backup.get` / `set` / `run` | scheduled backup settings and status |
| `backup.inspect` / `restore` | `{path, passphrase}` |
| `backup.connect` | `{kind, url?, user?, password?, region?, bucket?, vietnamese?}` → `{url?, info}`; `url` is the sign-in page to open. Local only, as all `backup.*`. See [cloud-backup.md](cloud-backup.md) |
| `backup.disconnect` | `{kind}` → backup info |
| `backup.remoteFiles` / `fetch` | `{kind}` → `{files}` / `{kind, id}` → `{path}` of the downloaded file, ready for `backup.restore` |
| `offsite.get` | → `{config, hasPassword, status, cameras}`. Clips and recordings on the user's storage; local only, as all `offsite.*`. See [cloud-backup.md](cloud-backup.md) |
| `offsite.set` | `{config, password?}` → as `offsite.get`; the storage is connected with `backup.connect` |
| `offsite.estimate` | `{config}` → space and bandwidth it would use, and what it would delete at once |
| `offsite.retry` / `scan` | try failed files now / read the storage for files not known here → `{added}` |
| `offsite.files` | `{from?, to?, deviceId?, channel?, kind?, limit?}` → `{files}`, newest first |
| `offsite.unlock` | `{password}` → `{opened}`; files another computer encrypted |
| `offsite.open` / `save` / `delete` | `{id}` → `{url, mime}` / `{id}` → `{path}` / `{ids}` → `{deleted}` (only this installation's) |
| `stats.get` / `set` | — / `{enabled}` → `{available, asked, enabled}` (anonymous install statistics) |

Entries are hash-chained (SHA-256) and never contain secrets. Retention: `audit.retentionDays` 30–3650, default 365.

## Settings

`settings.get {key}` / `settings.set {key, value}`: `ui.language`, `ui.theme` (`system`, `dark`, `light`), `ui.wall.layout` (`1`, `4`, `9`, `16`), `ui.wall.tourSeconds`, `audit.retentionDays`. Keys owned by other methods (`hub.*`, `notify.*`, …) cannot be written.

## VNVR Cloud (`hub.cloud*`)

Other `hub.*` methods: [hub-protocol.md](hub-protocol.md#local-rpc-hub).

| Method | Params → result |
|---|---|
| `hub.cloud` | `{refresh?}` → `HubCloud` |
| `hub.cloud.licence` | `{licence}` → `HubCloud`; stored in the vault; `""` removes it |
| `hub.cloud.login` / `login.cancel` | → `HubCloud` with `account.login {url, code, expires}` |
| `hub.cloud.signout` | `{delete?}` |

```ts
HubCloud = {
  relayMode: "cloud" | "self" | "lan",
  relayState: "off" | "connecting" | "online" | "error",
  plan: "free" | "cloud" | "unlimited" | "",
  usage?: { metered, turnBytesUsed, turnBytesCap, turnSessions, turnSessionsCap, periodStart, resetAt }, // cap 0 = unlimited
  licence?: { id, plan, turnBytes, turnSessions, expires, status },
  lastLimit?: "turn_quota" | "turn_sessions", lastLimitAt?: string,
  upgradeUrl: string
}
```

## Notifications from the core

`devices.changed`, `devices.follow`, `stream.state {trackId, state: "playing"|"reconnecting"|"offline"|"closed", reason?}`, `events.new {event}` (again with the same id when it ends), `ai.status`, `ai.download`, `ai.result`, `ai.scan.progress` (≤ 1/s per job), `ai.tracks`, `ai.gates.changed`, `ai.lab.progress`, `tools.speed`, `security.changed`, `security.alert`, `installer.changed`, `installer.bulk`, `audit.new`, `backup.status`, `backup.signInFailed {kind, error}`, `offsite.status`, `notification`, `notifications.changed`, `handover.receive.changed`, `hub.changed`, `hub.clients.changed`, `hub.sessions.changed`, `hub.cloud.changed`.

Accounts messages are sent from: any number of `telegram` (bot), `zalo` (Zalo Bot) and `zalochat` (a personal Zalo account, through the unofficial library zca-js), and one webhook. Alerts go to every account that is on; scenarios name theirs. Settings key `notify.identities`; the token or sign-in is only in the vault (`notify/<id>/token`). The single bots of older versions (`notify.telegram`, `notify.zalo`) are taken over and keep the ids `telegram` and `zalo`. Zalo Chat runs zca-js inside the core (goja), may reach only https hosts of `zalo.me`, `zaloapp.com`, `zadn.vn`, `zdn.vn`, and only sends. When a token or sign-in is no longer accepted, `state` becomes `lost` and one notification (`identity.lost`) says so.

Device events: one connection per device that supports them (Dahua `eventManager.cgi`, Hikvision `alertStream`); reconnect 1 s doubling to 1 min, 15 min after a refused login.

## Data types

```ts
interface NotifyChat { id: string; name?: string }
interface NotifyIdentity {
  id: string; provider: 'telegram' | 'zalo' | 'zalochat'; name: string; enabled: boolean;
  chats: NotifyChat[]; quietStart?: string; quietEnd?: string;
  account?: string; tokenMasked?: string;  // the bot's or Zalo account's name
  state: 'ok' | 'chats' | 'token' | 'lost'; usedBy: string[];  // scenarios
}
interface WebhookConfig {
  enabled: boolean; hasUrl: boolean; urlMasked?: string; hasSecret: boolean;
  quietStart?: string; quietEnd?: string;
}
interface ZonePoint { x: number; y: number }            // 0–1, origin top left
interface Zone { id: string; name?: string; points: ZonePoint[] } // id [a-z0-9]{1,16}, 3–12 points
interface AIChannelConfig {
  kinds: string[];                                        // empty = every class
  sensitivity: 'low' | 'medium' | 'high'; zones: Zone[];  // at most 4 zones
  cooldownSec: number;                                    // 0–3600, between AI events of one kind
}
interface AlertPart {
  enabled: boolean; kinds: EventKind[];   // 'ai' part: person, vehicle, other only
  zones?: string[];        // AI zone ids; 'ai' part of a channel rule only
  schedule?: string;       // '' = always; or 168 'a'/'-' from Monday 00:00 local
  cooldownSec: number;     // 0 → 60, max 86400
}
interface AlertRule { camera?: AlertPart; ai?: AlertPart }
interface AlertCheck { eventId: number; at: string; deviceId: string; channel: number; kind: EventKind; source: 'ai' | 'device'; result: string }
type SecuritySeverity = 'info' | 'warn' | 'critical';
interface SecurityFinding {
  id: string; severity: SecuritySeverity; title: string; detail?: string; fix: string;
  params?: Record<string, string>; links?: { label: string; url: string }[];
  action?: 'upnp.off' | 'p2p.off'; uncertain?: boolean; acknowledged?: boolean;
}
interface DeviceSecurity { deviceId: string; checkedAt: string; findings: SecurityFinding[]; checked: string[]; error?: string }
type Vendor = 'hikvision' | 'dahua' | 'onvif' | 'rtsp';
interface StreamInfo { codec?: 'h264' | 'h265'; width?: number; height?: number }
interface Channel { index: number; name: string; online: boolean; main: StreamInfo; sub: StreamInfo; hasPtz: boolean; hasAudio: boolean }
interface Device {
  id: string; name: string; host: string; port: number;
  info: { vendor: Vendor; model?: string; serial?: string; firmware?: string; channelCount: number; noApi?: true };  // noApi: read over RTSP only, its HTTP port did not answer
  channels: Channel[]; rtspUrl?: string;
}
type EventKind = 'motion' | 'line' | 'intrusion' | 'videoloss' | 'tamper' | 'person' | 'vehicle' | 'other';
// channel from 1; 0: whole device. raw: vendor event code.
// source 'ai': VNVR's detector; absent: reported by the device.
// snapshot: get the picture with events.snapshot.
interface Event { id: number; deviceId: string; channel: number; kind: EventKind; start: string; end?: string; raw?: string; source?: 'ai'; snapshot?: boolean }
interface Found { via: 'onvif' | 'sadp' | 'dhip' | 'port' | 'vnvr'; vendor?: Vendor; host: string; port?: number; mac?: string; model?: string; serial?: string; interface: string; activated?: boolean; hub?: FoundHub }
interface FoundHub { id: string; name: string; verified: boolean; pk?: string; hs?: boolean } // a VNVR Hub on the LAN
```
