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
