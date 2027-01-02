**English** · [Tiếng Việt](webhooks-and-files.vi.md)

# Webhooks and backup file

## Alert webhook

`POST` JSON to the address in `notify.config.set`; a 2xx answer is success. With a secret: header `X-VNVR-Signature: sha256=<hex HMAC-SHA256 of the body>`.

```json
{ "type": "vnvr.alert", "version": 1, "text": "…", "picture": "<base64 JPEG>",
  "event": { "id": 1, "kind": "person", "source": "ai", "deviceId": "…", "deviceName": "…",
             "channel": 1, "camera": "…", "start": "2026-01-01T00:00:00Z" } }
```

| `type` | Extra object |
|---|---|
| `vnvr.alert` | `event` (`raw?`, `held?`, `end?` too; `end` when lost video or a covered camera was already over) |
| `vnvr.alert.over` | `event` with `end`: lost video or a covered camera that was told is over |
| `vnvr.scan` | `scan {jobId, failed, found, cameras, from, to}` |
| `vnvr.person` | `person {id, name, deviceId, deviceName, channel, camera, at, test?}` |
| `vnvr.vehicle` | `vehicle {event: "in"\|"out"\|"overstay", unknown?, gate, plate, name?, deviceId, deviceName, channel, camera, at}` |
| `vnvr.scenario` | `scenario {id, name, deviceId, channel, camera, at, speak?, volume?}`; `speak: true` asks the receiver to read `text` aloud at `volume` percent |
| `vnvr.outage` | `outage {state: "lost"\|"back"\|"unstable"\|"steady", items: [{kind, deviceId?, deviceName?, channel?, camera?, start, end?}]}`; `kind` as in `outages.history` |
| `vnvr.test` | none |

## Gate webhook (vehicle log)

Per gate (`gate.webhook`): `enabled`, `url` (http/https, no user info or `#`, ≤ 500), `secret` (16–128, write only), `events` (`in`, `out`, `closed`; empty: all), `pictures`.

Headers: `Content-Type: application/json`, `User-Agent: VNVR-webhook/1`, `X-VNVR-Event`, `X-VNVR-Delivery` (unique id), `X-VNVR-Signature` with a secret. Timeout 8 s; redirects not followed; retries after 5 s, 30 s and 2 min; queue of 1000 in memory.

```json
{
  "event": "out", "delivery": "9f1c…", "sentAt": "2026-01-01T08:40:00Z",
  "gate": {"id": "car-park", "name": "Car park", "kind": "depot", "capacity": 40},
  "visit": {"id": 812, "plate": "51F12345", "display": "51F-123.45", "class": "car",
    "confidence": "high", "known": true, "vehicle": "Van 07", "group": "Delivery",
    "state": "out", "inAt": "…", "inCamera": "Front gate", "outAt": "…",
    "outCamera": "Parking", "minutes": 30, "match": 1, "note": "", "plateJpeg": "<base64>"},
  "status": {"inside": 4, "free": 36}
}
```

## Backup file (`.vnvrbak`)

An [age](https://age-encryption.org) file (scrypt, passphrase ≥ 8 characters) holding a tar.gz, in order: `manifest.json`, `core.db`, `secrets.json`, `pictures/` (optional).

- Name: `vnvr-backup-<machine>-<YYYYMMDD-HHMMSS>.vnvrbak`.
- Includes device passwords and notification tokens; not the Hub identity (`hub/*`), recordings or `audit/head`.
- A backup from a newer schema is refused. Before a restore the current data is saved to `<dataDir>/backups/vnvr-before-restore-*` (3 kept).
- Schedule defaults: daily 02:30, 14 copies kept (at most 90), no pictures.

The installer site-store backup is a different format: [handover.md](handover.md#site-store-backup).
