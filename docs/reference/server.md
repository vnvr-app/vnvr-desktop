# The web interface of VNVR Server (`vnvr-core --web`)

[Tiếng Việt](server.vi.md)

For machines without a screen (LXC, virtual machine, mini PC, NAS). It is
**off** unless `--web` is given; the desktop app is unchanged. Installing:
[server-install.md](server-install.md).

## Flags

| Flag | Meaning |
|---|---|
| `--web :8480` | Turns the web interface on |
| `--web-cert`, `--web-key` | Your own certificate; by default a self-signed one kept in `<data>/web` |
| `--web-http` | HTTP without TLS, for the machine itself and `--web-trusted-proxy` only |
| `--web-trusted-proxy` | A proxy whose `X-Forwarded-For` is believed |
| `--web-host` | One more name accepted in `Host` |
| `--web-allow` | One more network besides the private ones (for example Tailscale, `100.64.0.0/10`) |
| `--web-root` | One more folder that may be chosen for recordings, backups and downloads |
| `--web-dir` | Read the interface from a folder (development) |

`vnvr-core web-reset --data-dir <dir>` removes the password and prints a new
setup code.

## Paths

| Path | Does |
|---|---|
| `GET /` | The interface (built into the program with the `webui` tag) |
| `GET /api/status`, `POST /api/setup`, `/api/login`, `/api/logout`, `/api/password`, `/api/confirm` | Signing in |
| `POST /api/upload?name=….vnvrbak` | Takes a backup file to restore; keeps the newest 3 in `<media-dir>/VNVR Uploads` (removes only `upload-*.vnvrbak`), one upload at a time |
| `GET /rpc` | WebSocket, the JSON-RPC of [local-rpc.md](local-rpc.md), one message per line |
| `GET /media/{mse,file}/…` | Passes on the media gateway ([media.md](media.md)); each stream still needs its ticket |
| `GET /files?path=` | Downloads a file from the allowed folders |
| `GET /health` | Liveness, no sign-in |

## Security

- No default password. The first use needs the setup code printed in the log.
- Password: at least 10 characters, Argon2id (64 MiB, 3 passes), in `<data>/web/password.json`, mode 0600.
- Sessions: 32 random bytes in an `HttpOnly`, `Secure`, `SameSite=Strict` cookie, held in memory
  (sign in again after a restart). They end after 7 days unused and 30 days at most; changing or
  removing the password signs out everywhere.
- Wrong passwords: the address (IPv6 by /64) is locked from the 5th try (30 seconds, doubling, at
  most 15 minutes). After 50 failures in 10 minutes, addresses that never signed in are locked
  together for 5 minutes; addresses that have are not.
- One address holds at most 128 connections (512 in all); the body of a sign-in request must arrive
  within 10 seconds.
- Video that is playing stops within 5 seconds of signing out or changing the password.
- Private network addresses only; `Host` must be an IP address or a known name; `POST` and the
  WebSocket need the same `Origin`; a content security policy blocks outside code.
- Every RPC method is classified in `core/internal/web/policy.go`: allowed, password again, or
  refused. A test fails when a new method is not classified.
- The password is asked again to show a device's QR code, pair a phone, hand over to a customer,
  set up or restore a backup, change a camera's password, link an alert channel, add an HTTP
  detector, change what a Hub client may do or sign in to an account, and whenever a call would send
  a stored password or pictures somewhere new (a camera's address changed, bulk adding with a shared
  password, a new chat or webhook, a new relay).
- `settings.set` from a browser writes only `ui.*` and `audit.retentionDays`.
- Folders and files a browser names must be inside `--media-dir` or a `--web-root`, after resolving
  symbolic links.
- The audit log records a web user as `web` with the browser's address.

## Limits

- The key that decrypts camera passwords is in the same data folder: whoever can copy the folder (or
  a virtual machine snapshot) can read them.
- Do not open this port to the internet; watch from away through the Hub.
- Browsers play through MSE (not WebRTC); H.265 depends on the browser.
- From a browser only WebDAV and S3 can be connected ([cloud-backup.md](cloud-backup.md)); Google Drive,
  OneDrive and Dropbox, and restoring from a storage, cannot be used there.
- After a restart the server has forgotten which addresses signed in before, so someone who keeps
  guessing passwords can hold the owner out for a while.
