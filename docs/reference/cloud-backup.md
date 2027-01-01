# Backups to the user's own storage

[Tiếng Việt](cloud-backup.vi.md)

VNVR sends each encrypted `.vnvrbak` file ([format](webhooks-and-files.md)) straight from the computer to the user's account. No VNVR server is involved. Code: `core/internal/backup/remote`.

## Services

| `kind` | Sign-in | Where the files go | Access asked | Removing an old copy |
|---|---|---|---|---|
| `google-drive` | Browser (PKCE, loopback) | Folder `VNVR Backups` | `drive.file`: only what VNVR made | Moved to Drive's bin |
| `onedrive` | Browser (PKCE, loopback) | `Apps/<app name>` | `Files.ReadWrite.AppFolder`, `User.Read`, `offline_access` | Moved to the recycle bin |
| `dropbox` | Browser (PKCE, loopback) | `Apps/<app name>` | App folder access | Deleted (Dropbox keeps it for a while) |
| `webdav` | Address, user, password | The folder of the address | — | Deleted |
| `s3` | Endpoint, bucket, keys | `VNVR Backups/` in the bucket | — | Deleted (kept if the bucket has versioning) |

`http` addresses are accepted only for the local network.

## Behaviour

- A backup is written on the computer first. With no folder chosen it goes to `<dataDir>/backups/outbox` (2 kept).
- A failed upload is retried after 15 minutes, 1 hour, then every 6 hours. It never makes a new backup.
- A sign-in the service no longer accepts is not retried; the app asks the user to sign in again.
- Uploaded files are named `vnvr-backup-<computer>-<installation id>-<date>-<time>.vnvrbak`. Only this installation’s own are removed, beyond the number to keep, and only after the new file is listed there with the right size.
- An S3 upload is a single request: at most 5 GB.
- Tokens and keys are in the vault (Keychain, DPAPI) and are not part of a backup.

## Clips and recordings

Settings › Backup › Recording backup sends clips of events and, if chosen, every recorded file to one of the connected storages. Code: `core/internal/offsite` (what to send, queue, cleaning), `core/internal/backup/remote` (`Objects`: resumable uploads per service), `core/internal/clipfile` (cuts clips from the recordings without re-encoding). Off by default.

- **Where:** `VNVR Recordings/<computer>-<installation id>/<camera>/<date>/<time> <events> <seconds>s.mp4`, ordinary MP4 files. S3 uses the same path in the bucket.
- **What:** `alerts` (violation, intrusion, line), `incidents` (tamper, video loss), `events` (person, vehicle, other), `motion`, and `everyday` (every file). A clip has the seconds before and after that event recording uses; a long event is sent in parts of a minute while it goes on. Only channels recorded on this computer have something to send.
- **Queue:** in the database, so it survives a restart. Clips and recordings have a lane each. Uploads go on where they stopped where the service allows it; WebDAV starts the file again. Without a connection VNVR waits from 10 seconds up to 15 minutes between tries.
- **Speed:** a limit in Mbps (10 unless changed), reduced while somebody is watching through the Hub. Recording never waits for an upload.
- **Cleaning:** by age, size or both. Only files of this installation known to have arrived are deleted, after a new file was checked on the storage with the right size. On Google Drive they skip the bin, which would still use the space.
- **Encryption:** off unless chosen, so that the storage's own app plays the files. When on, files are age-encrypted (`.mp4.age` under `encrypted/`) to a key of the installation, and the camera names are encrypted in the file names. The key lies next to the files as `vnvr-key-<mark of the key>.age`, locked with the user's password, and is part of a configuration backup. Restoring one keeps the keys this computer had: a folder may then hold two key files, each with its own password.
- **Another computer:** connect the storage, then *Read the storage again*. Encrypted files of a computer that was not restored need its password. Files of another installation can be watched but not deleted.

| Service | Upload | Interrupted |
|---|---|---|
| `s3` | Multipart | Goes on |
| `webdav` | One request | Starts again |
| `google-drive` | Resumable session, one week | Goes on |
| `onedrive` | Upload session | Goes on |
| `dropbox` | Upload session, 7 days | Goes on |

To try S3 and WebDAV end to end, see `TestOffsiteReal` in `core/cmd/vnvr-core` and `TestObjectsReal` in `core/internal/backup/remote`.

## App registrations (build time)

A build offers Google Drive, OneDrive and Dropbox only when these are set for `scripts/build-sidecars` (repository variables in the release workflow). WebDAV and S3 need nothing. A fork registers its own applications.

| Variable | From |
|---|---|
| `VNVR_GOOGLE_DRIVE_CLIENT_ID`, `VNVR_GOOGLE_DRIVE_CLIENT_SECRET` | Google Cloud console: enable the Drive API; create an OAuth client of type **Desktop app**. The secret of such a client ships in the app and is not treated as confidential. |
| `VNVR_ONEDRIVE_CLIENT_ID` | Microsoft Entra: app registration for organisational and personal accounts; platform *Mobile and desktop applications* with redirect `http://localhost`; no secret. |
| `VNVR_DROPBOX_APP_KEY` | Dropbox App Console: access type *App folder*; permissions `files.metadata.read`, `files.content.read`, `files.content.write`, `account_info.read`; redirects `http://localhost:53682/`, `http://localhost:53683/`, `http://localhost:53684/`. |

Before real users:

- **Google:** publish the consent screen. While it is in *Testing*, sign-ins expire after 7 days. Branding needs a home page and a privacy policy on a verified domain.
- **Microsoft:** an unverified publisher is shown as such, and some organisations block it. Try a personal and a work account: the app-folder permission with upload sessions has not been tried against the real service.
- **Dropbox:** after 50 linked users, apply for production status.
