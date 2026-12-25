**English** · [Tiếng Việt](handover.vi.md)

# Installer handover and site store, version 1

An installer keeps customers, sites ("projects") and devices on their phone, and hands the camera configuration to the customer's phone or desktop in a sealed package. No account and no server.

Code: `core/internal/installer` (store and rules), `core/internal/installer/handover` (protocol), `core/mobile/installer.go` (bridge). Test vectors: `core/internal/installer/handover/testdata/vectors.json`.

## 1. Flow

1. The customer opens **Receive handover**. The app makes a temporary Ed25519 key and shows a receive code. It keeps the private seed in secure storage until the code expires or the package is accepted, then deletes it.
2. The installer chooses projects and devices and scans or pastes the code, sees the device name and fingerprint in it, and confirms them.
3. The installer's app seals and signs a package and sends it as a QR, a `.vnvrh` file or over the LAN to a desktop.
4. The customer opens it, sees who made it and what is in it, and accepts.
5. The installer marks it delivered.

A project that uses a Hub is handed over with [Hub pairing](hub-protocol.md#installer-handover-over-hub-pairing), which sends no password.

## 2. Receive code

```
vnvr://receive?v=1&pk=<B64 Ed25519>&exp=<unix>&n=<device name>[&lan=<ip:port>…]
```

- `B64` is base64url without padding, as everywhere in [hub-protocol.md](hub-protocol.md).
- A code lives 10 minutes when shown as a QR, at most 24 hours when sent as a link. An expired code, or one that claims more than 24 hours (plus 10 minutes of clock slack), is refused.
- `exp` is compared as an integer, so a huge value cannot overflow past the limit.
- `n` is at most 64 bytes; control and bidirectional characters are removed.
- `pk` must be a point on the curve that yields a non-zero shared secret; otherwise the link is refused.
- `lan` is set only by a desktop: at most 8 private or link-local `ip:port` addresses.

## 3. Package

The [sealed packet](hub-protocol.md#sealed-packet) (ephemeral X25519, XChaCha20-Poly1305, Ed25519 signature) under its own domain label **`vnvr-handover-v1`**, which replaces `vnvr-seal-v1` in the HKDF info, the AEAD additional data and the signed bytes. A signaling packet and a handover package therefore never stand in for each other.

`pk` is the installer's handover key: long-lived, kept in the site store, separate from Hub pairing keys. `to` is `ID(pk of the receive code)`.

The plaintext is gzip-compressed JSON:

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
    "removed": ["<device id>"]
  }]
}
```

- A `p2p` device has `serial`, and `host`, `port`, `rtspPort` are null.
- Without passwords, `password` is `""`.
- Never included: other customers, notes, floor plans, prices, the installer's own cameras, private keys.
- `exp` is `ts` + 24 hours. A reader refuses a longer lifetime. Only official apps honour expiry.
- Limits: JSON ≤ 256 KB, ≤ 20 projects, ≤ 256 devices; the file or link read at all ≤ 1 MiB.
- A reader decides on `v` and `type` first and ignores unknown fields inside.

### Content checks

A valid signature does not make content safe: anyone holding the receive code can sign a package. The reader refuses the whole package, and the sender does not build one, unless:

- project, device and removed ids are 1–64 of `A–Z a–z 0–9 - _ .`, not `.` or `..`; no project id twice; no id twice within a project's `devices` and `removed`;
- `vendor` is `dahua`, `hikvision`, `onvif` or `xmeye`;
- a `p2p` device has a serial of 1–64 `A–Z a–z 0–9 - _`, and no `host`, `port` or `rtspPort`;
- an `address` device has a `host` that is a bare IP address (no brackets, no zone) or a host name (labels of letters, digits, `-`, `_`), with no scheme, port, path or user; ports are 1–65535;
- no string has control characters, line separators or bidirectional formatting characters;
- in characters: names, phone and channel names ≤ 100, project address ≤ 2000, `user` ≤ 128, `password` ≤ 256, serial ≤ 64;
- ≤ 256 channels per device, numbered 0–1024; ≤ 1024 `removed` per project; `revision` 1–1 000 000 000; `warrantyUntil` empty or `YYYY-MM-DD`.

The sender cleans and shortens names and takes an old stored address apart (`http://name:8080/`); it never alters a login, serial or address it cannot send, and refuses to build instead.

### Transport

| Way | Format |
|---|---|
| QR | `vnvr://handover?d=<B64 of the Packet JSON>`, only when the link is ≤ 1800 bytes |
| File | `.vnvrh`: the `Packet` JSON |
| LAN to a desktop | `POST /v1/handover` over HTTPS, certificate carrying the receive key (pinned), port open only while waiting. |

A link or file from outside never imports by itself; a person confirms.

## 4. Fingerprints

The package is encrypted, so the risk is a **swapped code**. Each key has a 20-digit fingerprint in five groups of four (about 66 bits):

```
decimal( top 66 bits of SHA-256("vnvr-fp-v1" ‖ public key) ), zero-padded to 20 digits
```

- The installer's app shows the receive code's device name and fingerprint and has them confirmed **before** anything is sealed; the core builds only with that fingerprint.
- On site, scanning each other's screens is a trusted channel: nothing more to compare.
- Remotely, both are read over the phone: the **receive code's** fingerprint, checked by the installer before sending, and the **installer's**, checked by the customer before accepting.
- The receiver remembers the installer's key and warns only when it differs.

## 5. Revisions and receiving

The installer's core numbers each project: a package whose content differs from the last one built (devices, logins, names, chosen devices, with or without passwords, removals, installer details) gets the next revision; the same content keeps it. `removed` lists devices that were in an earlier package and are no longer in the project (the latest 1024).

**Only `removed` removes.** A package may carry some of a project's devices: a device that is absent from `devices` stays as it is.

**Empty passwords.** A package made without passwords carries `""`. On an update, a receiver keeps the password it has only if `link`, `host`, `port`, `rtspPort`, `serial` and `user` are all unchanged; otherwise it asks. A stored password is never sent to a new address or login on the package's word.

| Case | Receiver does |
|---|---|
| Expired, bad signature, other recipient | Refuse, import nothing |
| New project | A new device group named after the project |
| Same `project.id`, same installer key, higher `revision` | Show what is added, changed and removed, then apply |
| Same or lower `revision` | Say this or a newer version was already received |
| Same `project.id`, another installer key | Warn; import only as a new group |
| The customer renamed a camera | Keep the customer's name |
| The customer deleted a device the update still has | Ask before adding it back |

Everything in a package comes from whoever holds the sending key. A receiver must match devices by (installer key, project id, device id), never by device id alone, and apply `removed` only to devices that came from that installer and project.

The installer's core records, per device, what the customer received: a delivery updates the devices it sent and drops those it removed, on top of earlier deliveries. After a first delivery the project is **dirty** when its devices differ from that record: one never sent, one gone, or one whose address, ports, login, serial number or channel names changed since it was last sent.

## 6. Site store

One file, `installer.vnvr`, in a directory the app chooses:

```
"VNVRSITE1" ‖ nonce (24 bytes) ‖ XChaCha20-Poly1305(JSON, aad = "VNVRSITE1")
```

- The 32-byte key is made by the app and kept in this-device-only secure storage.
- Every write goes to a temporary file that is renamed over the store; the previous version is kept as `installer.vnvr.bak`.
- The directory is synced after each rename, where the system allows it.
- A store that cannot be read (wrong key, damaged, newer format, or only the copy present) is never written over by the other methods.
- `store.restorePrevious`, on a person's request after a warning, puts the copy in place of a damaged or missing store. It keeps the damaged file as `installer.vnvr.damaged-<unix ms>` and the copy as it is. It refuses a readable store, a store from a newer version and a copy the key cannot read. The copy is one write behind, so the last change is lost; revision numbers that may have been used are skipped.

- `store.setAside`, on a person's request after a warning, renames an unreadable store and its copy to `*.unreadable-<unix ms>` and opens an empty one, so that a backup can be restored (a phone set up from a system backup has the file but not its this-device-only key). It refuses a store the key reads and one from a newer version.

### Site store backup

One `.vnvrbak` file: an age file under a password (scrypt, log2 N = 16; a reader accepts up to 18) holding gzip JSON `{type: "vnvr-installer-backup", v: 1, at, state}`, where `state` is the whole store: customers, projects, devices with their logins, handover records and the installer's handover key, so customers recognise the installer after a change of phone. The password has at least 8 characters, is not one tried first (a repeat, a straight run, a common word with digits) and cannot be recovered.

`store.restore` takes a `mode`: `replace` puts the backup in place of the store; `merge` adds the customers, projects and devices whose ids the store lacks and changes nothing it has (by default the handover key is taken only when the store has none). `key: "phone" | "backup"` says whose handover key stays; empty is `phone` for `merge` and `backup` for `replace`, and a side without a key never wins. `store.inspectBackup` returns both handover codes so the person can choose knowingly. A package may have been built since the backup, so restored revision numbers are moved up by one.

## 7. Bridge

`Installer(method, paramsJSON) (resultJSON, error)` in `core/mobile`. Errors are English keys (check messages start with `Invalid: `); they never carry a parameter value. Nothing is logged.

| Method | Params → result |
|---|---|
| `store.open` | `{dir, key}` (key: 32 bytes, B64) → `{}` |
| `store.restorePrevious` | `{dir, key}` → `{}`; restores the copy and opens the store ([site store](#6-site-store)) |
| `store.setAside` | `{dir, key}` → `{}`; renames an unreadable store and opens an empty one ([site store](#6-site-store)) |
| `store.snapshot` | `{}` → `{customers, projects, devices, activeProjectId}` |
| `customer.save` | `Customer` (no `id` creates) → `Customer` |
| `customer.delete` | `{id}` → `{}`; only without projects |
| `project.save` | `Project` → `Project`. `status` is `quote`, `booked`, `doing` or `done`. Left out: `status`, `warrantyMonths` (new: `doing`, 12) and `plan` keep their value. `revision` and `dirty` are ignored |
| `project.delete` | `{id}` → `{}`; its devices become unassigned |
| `project.setActive` | `{id \| null}` → `{}` |
| `device.save` | `Device` (+ `force`) → `{device, duplicate?: {id, projectId}}`. With `duplicate`, **nothing was saved**; `force: true` saves. Left out: `cached` and `addedAt` keep their value |
| `device.delete` | `{id}` → `{}`. In a packaged project the entry stays with `removedAt` and without password until deleted again |
| `device.assign` | `{ids, projectId \| null, mine?}` → `{}` |
| `store.importLegacy` | `{devices}` → `{imported}`; running it again adds nothing |
| `handover.receiveCode` | `{deviceName, ttlSeconds}` → `{link, secret, exp, fingerprint}`; `ttlSeconds` 0 means 600. No store needed |
| `handover.readCode` | `{receiveLink}` → `{name, fingerprint, exp}`. No store needed |
| `handover.build` | `{projectIds, deviceIds?, receiveLink, receiverFingerprint, withPassword, keepsPassword, installer: {name, phone}}` → `{packet, qrLink?, fingerprint, receiverFingerprint}`. `receiverFingerprint` is the confirmed one (spaces optional). `deviceIds` left out: every device; `[]`: only removals |
| `handover.delivered` | `{projectIds, receiverName}` → `{}`; refers to the last package built |
| `handover.send` | `{receiveLink, packet}` → `{}`; posts the package to a desktop waiting at the `lan` addresses of the code. Success means it has the package, not that it was accepted |
| `store.backup` | `{path, password}` → `{at, customers, projects, devices}` |
| `store.inspectBackup` | `{path, password}` → the same counts, `fingerprint` (the backup's key) and `currentFingerprint` (this store's), `""` for none. No store needed |
| `store.restore` | `{path, password, mode: "replace" \| "merge", key?: "phone" \| "backup"}` → the backup's counts ([backup](#site-store-backup)) |
| `handover.open` | `{packet \| link, secret, known?: [{projectId, installerKey, revision}]}` → `{payload, installerKey, fingerprint, projects: [{id, state}]}`; `state` is `new`, `update`, `old` or `other_installer`. No store needed |

Duplicates: the same serial number, then the same MAC address (anywhere), then the same address and port within one project. The same LAN address at two sites is not a duplicate. Removed entries do not count.

`ErrorCode` codes: `invalid`, `store_unreadable`, `store_save`, `store_closed`, `not_found`, `receive_code`, `newer_version`, `code_expired`, `package_damaged`, `package_signature`, `package_recipient`, `package_expired`, `package_too_large`, `receiver_unreachable`, `receiver_busy`, `backup_password`, `not_backup`, `backup_newer`.

### 7.1 Price list, documents and field tools

| Method | Params → result |
|---|---|
| `price.save` / `price.delete` | `{id?, name, unit?, price}` → the price (no `id` = new) / `{id}` |
| `model.save` / `model.delete` | the installer's model notes, never bundled or downloaded: `{id?, name, brand?, resolutionMp?, hfovDeg?, watts?, note?}` → the model / `{id}`. At most 500; `store.snapshot` lists them as `models` and backups carry them |
| `doc.save` | `{id?, projectId, kind: "quote" \| "acceptance" \| "check" \| "survey", data}` → the document. `data` is a JSON object of the app's, at most 256 KB, without passwords. A project keeps at most 100 documents and its last 10 check runs |
| `doc.list` / `doc.delete` | `{projectId}` → `{documents}`, newest first / `{id}` |
| `net.ping` | `{host, ports?}` → `{sent, received, ms?}`: TCP connects, an accepted or refused one is an answer |
| `net.ports` | `{host, ports?}` → `{ports: [{port, open}]}` |

Also on the bridge, outside the store: `net.ping`, `net.ports` and `net.trace` `{host}` →
`{supported, reached, hops: [{ttl, ip?, ms?}]}` (ICMP with a rising TTL; `supported` is false on
Android). On a device (`Direct.Call`): `installer.check`, `installer.diagnose` and
`installer.audit` → `{code?, findings, checked}`, the desktop's security check; none changes the
device. `DeviceTool` adds `activate` `{host, port, vendor, mac, newPassword}` and `user.add`
`{…login, newUser, newPassword}`, offered (`caps.viewer`) for ONVIF only.

`store.snapshot` also returns `prices`, and a project with a package built and not yet marked delivered has `pending: {at, receiverName, devices}`. Documents are in backups and are deleted with their project; they never go into a package.

"Check before leaving" (`installer.check`) and camera diagnostics (`installer.diagnose`) are methods of the direct-device bridge, including over vendor P2P. Both take a device's login as `Direct.Add` does, plus `offsetSec`, change nothing, add no device, and return no password, user name, serial number, address or raw error text.

## 8. Receiving on the desktop

Code: `core/internal/app/handover_receive.go`, `handover_import.go`, `core/internal/installer/handover/lan.go`. Methods are in [local-rpc.md](local-rpc.md); none is open to remote access.

### The code and the port

- The receive code (private seed, expiry, port, addresses) is kept in the vault. It is shown again while valid, replaced only on request, and deleted when a package is accepted or it expires.
- The port listens on this computer's private and link-local IPv4 addresses, never on all interfaces, and only while the Receive handover dialog is open. It closes when the dialog closes, the UI disconnects, the code expires or a package is applied.
- Requests from other than private, link-local or loopback addresses are refused.
- `handover.Send(ctx, receiveLink, packet)` is the sending side: TLS 1.3 with the certificate's key pinned to `pk` of the code.

| `POST /v1/handover` answers | Meaning |
|---|---|
| 200 `{"status":"received"}` | The package opened and waits for a person. It does **not** mean it was accepted |
| 409 | Another package is already waiting. A package arriving from the network never replaces one |
| 410 | No valid receive code |
| 413 | Over 1 MiB |
| 400 | Cannot be opened with this code |

The same package sent again answers 200. A link or file chosen on the desktop replaces a waiting package. Only one package waits, in memory: quitting the app drops it.

### Confirming and applying

The preview lists, per site, what would be added, changed and removed, and both fingerprints. It never holds a password. Applying names the preview's `plan` hash and is refused when the list no longer matches.

- Imported devices are ordinary devices. What came from whom is recorded in the `handover.received` setting by (installer key, project id, device id); the login last sent is in the vault under `handover/base/<deviceId>`. Only recorded devices are ever changed or removed. `settings.set` cannot write `handover.*`.
- An update applies what the installer changed since the last package; what the owner changed (name, address, password) stays.
- A device already added by other means, or one the owner removed, is left out unless ticked.
- Single cameras join a camera group named after the project.
- Devices are saved without being contacted, then each is probed once in the background; a refused login ends the probe. A device without a password is not contacted at all until the owner enters one.
- Applying writes an audit entry (`handover.receive`).

### Limits

- The desktop has no per-device RTSP port: a package's `rtspPort` other than 554 is only reported in the preview.
- `.vnvrh` files and `vnvr://handover` links are opened from the dialog; the desktop registers neither with the operating system.
- On Windows, a firewall may block the listening port; the file or link still works.

## 9. Handing over and backing up on the desktop

Code: `core/internal/app/site_handover.go`. The store methods of the [bridge](#7-bridge) are offered as `site.*`, for apps on this computer only. The UI never names a path: files to keep are written to the `Installer` folder of the media folder, and a backup to restore is sent as bytes.

| Method | Params → result |
|---|---|
| `site.handover.send` | `{receiveLink, packet}` → `{}`, as `handover.send` |
| `site.handover.qr` | `{link}` (a `vnvr://handover` link) → `{qr, qrSize}` |
| `site.handover.saveFile` | `{name, packet}` → `{path}` of a new `.vnvrh` |
| `site.store.backup` | `{password}` → the counts and `path` of a new `.vnvrbak` ([backup](#site-store-backup)) |
| `site.store.inspectBackup` | `{data, password}` (the file, base64, at most 11 MiB) → as `store.inspectBackup` |
| `site.store.restore` | `{data, password, mode, key?}` → as `store.restore` |

The computer's own backup ([backup file](webhooks-and-files.md#backup-file-vnvrbak)) holds the site book file and its key. A restore takes both or neither: a backup without a book leaves the current one, and a replaced book is kept with the previous data.
