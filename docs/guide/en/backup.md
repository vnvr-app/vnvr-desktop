# Backup and restore

With pictures: <https://vnvr.app/guides/backup>

VNVR makes an **encrypted backup** on a schedule: settings, cameras, device logins, alerts, the vehicle log and the audit log. When a computer fails, or you move to a new one, you restore that file instead of setting everything up again.

**Recordings are not in the backup.** Phone and Hub pairing are not either: pair again on a new computer.

You find it in **Settings › Backup**.

## Turn on automatic backup

The top of the page says whether automatic backup is **on** or **off**. To turn it on, do three steps and press the button.

1. **Where backups go**: pick a folder on the computer (the folder of Google Drive, OneDrive or iCloud Drive if installed, a USB drive, a NAS share), or connect your own account in the box below, or both. To upload to the account only, choose **No folder** after connecting.
2. **Backup passphrase**: at least 8 characters.
3. **Backup schedule**: how often, the time and how many copies to keep. If the computer is off then, the backup runs when it is on again.
4. Click **Turn on automatic backup**, read the confirmation and click **Turn on**.

Not ready for a schedule? Click **Save without turning on**: **Back up now** still works. While it is on, apply edits with **Save changes**.

> **Write the passphrase down and keep it somewhere else.** Without it nobody can open the backups, VNVR included.

## Turn off automatic backup

Click **Turn off** at the top of the page. VNVR says what will no longer be saved; confirm and it stops at once. Existing backups and connected accounts stay.

## Upload straight to your own storage

Available in versions after 0.5.1. No drive app is needed: VNVR uploads each backup to your account itself, without going through any VNVR server.

1. **Connect** a service.
2. **Restore** from a copy stored there.
3. **Disconnect**. Copies already uploaded stay in your storage.

VNVR lists only the services your build supports.

### Google Drive, OneDrive, Dropbox

Click **Connect**, read the notes and click **Open sign-in page**. Sign in and agree in your browser, then return to VNVR: the line shows your email address.

VNVR can only see files it created itself. They are in the **VNVR Backups** folder (for OneDrive and Dropbox, inside the app's own folder).

### NAS, Nextcloud (WebDAV) and S3

1. Enter the address. For S3 add the **bucket** name, and the region if your provider needs it. For WebDAV it is the folder address.
2. Enter the access key and secret key (WebDAV: user name and password). Use a key limited to that bucket or folder.
3. Click **Connect**.

The address must be `https`; `http` works only for a server on your own network. S3 takes at most 5 GB per backup.

## Back up now and see your copies

1. **Back up now** to try your settings.
2. **Restore** a copy from the list.
3. **Restore from a file…** when you have a `.vnvrbak` file, for example on a new computer.

Without internet the backup is still written on the computer, and the upload is retried after 15 minutes, 1 hour and then every 6 hours. Copies beyond **Backups to keep** are deleted, in your storage too; only files made by this computer are removed.

## Restore

1. Pick a backup (on a new computer: install VNVR, open **Settings › Backup**, connect your storage or choose the file).
2. Enter the passphrase and click **Check backup**.
3. Read what it holds: the computer it came from, the date, the number of devices.
4. Click **Restore and restart**.

Restoring **replaces all current data** with the backup. VNVR first sets your current data aside in its data folder, so you can go back.

## If something goes wrong

| What you see | What to do |
|---|---|
| **Sign in again** on a service | Access expired or was removed. Click **Sign in again**. |
| A service is missing | Your build does not include it. Use the drive app's folder, WebDAV or S3. |
| VNVR cannot write to the folder | Check the USB drive or NAS is attached and has free space. |
| The passphrase does not open a backup | Each file uses the passphrase set when it was made. Try the old one. |
