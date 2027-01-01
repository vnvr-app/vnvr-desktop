# Backup and restore

With pictures: <https://vnvr.app/guides/backup>

VNVR makes an **encrypted backup** on a schedule: settings, cameras, device logins, alerts, the vehicle log and the audit log. When a computer fails, or you move to a new one, you restore that file instead of setting everything up again.

**Settings › Backup** has two separate kinds of backup. The settings of each appear only once you switch it on.

1. **Configuration backup**: settings, cameras and device logins. No video. This page is about it.
2. **Recording backup**: video of alerts, incidents and events, and everyday recordings. See [Back up recordings to your own storage](recording-backup.md).
3. **Get your data back**: restore the configuration, or watch recordings already uploaded.

Phone and Hub pairing are not in the backup: pair again on a new computer.

## Turn on configuration backup

Switch on **Configuration backup**, do three steps and press the button. Until you press it, the label **Not on yet** tells you nothing is backed up.

1. **Where backups go**: pick a folder on the computer (the folder of Google Drive, OneDrive or iCloud Drive if installed, a USB drive, a NAS share), or connect your own account right below, or both. To upload to the account only, choose **No folder** after connecting.
2. **Backup passphrase**: at least 8 characters.
3. **Backup schedule**: how often, the time and how many copies to keep. If the computer is off then, the backup runs when it is on again.
4. Click **Turn on configuration backup**, read the confirmation and click **Turn on**.

While it is on, apply edits with **Save changes**.

> **Write the passphrase down and keep it somewhere else.** Without it nobody can open the backups, VNVR included.

## Turn off configuration backup

Switch **Configuration backup** off. VNVR says what will no longer be saved; confirm and it stops at once. Existing backups and connected accounts stay.

## Upload straight to your own storage

No drive app is needed: VNVR uploads to your account itself, without going through any VNVR server. A connected storage can be used by both kinds of backup.

1. **Connect** a service.
2. **Restore** from a copy stored there.
3. **Disconnect**. Copies already uploaded stay in your storage.

VNVR lists only the services your build supports.

### Google Drive, OneDrive, Dropbox

Click **Connect**, read the notes and click **Open sign-in page**. Sign in and agree in your browser, then return to VNVR: the line shows your email address.

VNVR can only see files it created itself. Configuration backups are in the **VNVR Backups** folder, recordings in **VNVR Recordings** (for OneDrive and Dropbox, inside the app's own folder).

### NAS, Nextcloud (WebDAV) and S3

1. Enter the address. For S3 add the **bucket** name, and the region if your provider needs it. For WebDAV it is the folder address.
2. Enter the access key and secret key (WebDAV: user name and password). Use a key limited to that bucket or folder.
3. Click **Connect**.

The address must be `https`; `http` works only for a server on your own network. S3 takes at most 5 GB per configuration backup.

## Back up now and see your copies

1. **Back up now** to try your settings.
2. **Restore** a copy from the list.

Without internet the backup is still written on the computer, and the upload is retried after 15 minutes, 1 hour and then every 6 hours. Copies beyond **Backups to keep** are deleted, in your storage too; only files made by this computer are removed.

## Restore

1. Pick a backup. On a new computer: install VNVR, open **Settings › Backup**, go to **Get your data back** and click **Restore from a file…** if you have the `.vnvrbak` file, or **Restore from a storage…** to connect the storage that holds it.
2. Enter the passphrase and click **Check backup**.
3. Read what it holds: the computer it came from, the date, the number of devices.
4. Click **Restore and restart**.

Restoring **replaces all current data** with the backup. VNVR first sets your current data aside in its data folder, so you can go back.

For safety, a restore does not bring back the keys of [AI agents and smart homes](agents.md), nor your consent to Python code in scenarios. Create the keys and confirm the code again.

## If something goes wrong

| What you see | What to do |
|---|---|
| **Sign in again** on a service | Access expired or was removed. Click **Sign in again**. |
| A service is missing | Your build does not include it. Use the drive app's folder, WebDAV or S3. |
| VNVR cannot write to the folder | Check the USB drive or NAS is attached and has free space. |
| The passphrase does not open a backup | Each file uses the passphrase set when it was made. Try the old one. |
