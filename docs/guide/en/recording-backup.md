# Back up recordings to your own storage

With pictures: <https://vnvr.app/guides/recording-backup>

If the computer breaks or is stolen, the recordings on it are gone too. With **Recording backup**, VNVR uploads video to a storage of your own: Google Drive, OneDrive, Dropbox, a NAS (WebDAV) or S3. It goes straight from your computer to that storage, never through a VNVR server.

It is free, has no camera limit, and is off until you turn it on. You pay only your storage provider, if it charges.

To back up settings, cameras and device logins, see [Backup and restore](backup.md).

## Turn on recording backup

Open **Settings › Backup** and switch on **Recording backup**. Four steps appear below. Nothing is uploaded until you press the button at the end.

### Steps 1 and 2: where and what

1. **Where the video goes**: click **Connect** on a service, then choose it. One storage is used at a time. [Backup and restore](backup.md#upload-straight-to-your-own-storage) explains how to connect each kind.
2. **What to send**: choose one or more from the table below.
3. **Cameras**: all of them, or only the ones you choose.
4. **Hours**: all day, or only the hours you paint on the week.

| Content | What it holds |
|---|---|
| **Alerts** | AI rule violations, intrusion, line crossing |
| **Incidents** | A camera that is covered, moved or loses its picture |
| **Events** | People, vehicles and other objects. Plain motion can be added |
| **Everyday recordings** | Everything this computer records |

The first three are short clips, with 5 seconds before and 10 seconds after the event. A long event is uploaded in one-minute parts while it is still going on.

### Steps 3 and 4: storage time and encryption

1. **Keep on the storage** and **Use at most**: beyond either one, VNVR deletes the oldest recordings this computer uploaded. Other files are never touched.
2. **Upload speed**: 10 Mbps by default. VNVR slows down further while somebody watches remotely.
3. **Estimate**: space per day, space needed and average upload. If the storage is too small or the speed too low, VNVR says so here.
4. **Encryption of the recordings**: see below.

### Encrypt or not?

| | Not encrypted (default) | Encrypted with a password |
|---|---|---|
| Watch in the storage's own app or website | Yes, also on your phone | No, only in VNVR |
| If the storage account is broken into | Others can watch the video | They cannot without the password |
| Password | Nothing to remember | Lose both the password and this computer, and nobody can open the video |

You can change this at any time. It applies to new recordings; files already uploaded stay as they are.

> If you encrypt, **write the password down and keep it somewhere else**, not with this computer.

### Confirm and turn on

Click **Turn on recording backup**. VNVR sums up the storage, the content, the cameras and what to be aware of before it starts.

1. **Cameras this computer does not record.** VNVR takes the video from the recordings on the computer, so there is nothing to back up for these yet.
2. **Turn on recording on this computer** for them, in one of two ways:
   - **Record all day** (recommended): you can play back any moment on this computer. Only what you chose in step 2 is uploaded.
   - **Record only when something happens**: saves disk space, but there is no video at other times.
3. Click **Turn on**.

If you back up everyday recordings too, VNVR always records all day. Only video recorded from now on is backed up; older recordings are not uploaded.

Cameras already recorded on this computer keep their current mode. If one records around events only, open its [Event settings](recording.md#choosing-cameras-to-record) and select every kind of event you want backed up.

## Follow the uploads

1. The current **state** and the storage in use.
2. Files **waiting**, **sent** and with **errors**, and the space on the storage.
3. **View recordings** already uploaded.

Without internet, video waits on the computer and is uploaded once the connection is back, also after a restart. Recording on the computer is not affected. If the storage is full or needs you to sign in again, the notification bell tells you.

## Watch, download and delete recordings

Under **Get your data back**, click **View recordings**.

1. Filter by camera or day.
2. **Read the storage again** to find recordings uploaded before.
3. **Watch** in VNVR, or **Download** as an MP4 file.
4. Select files and click **Delete selected** to delete them from the storage for good.

Without encryption you can also open the **VNVR Recordings** folder on the storage itself. Videos are sorted by computer, camera and day, for example `Front gate/2027-01-01/12-39-15 person 18s.mp4`.

## Watch recordings on a new computer

1. Install VNVR, open **Settings › Backup** and click **View recordings**.
2. Connect the storage that holds the recordings. VNVR only reads; nothing is uploaded.
3. Click **Read the storage again**.
4. If the recordings are encrypted, enter the old computer's encryption password and click **Unlock**.

If you restored the old computer's configuration, you do not need the encryption password. Recordings uploaded by another computer can be watched and downloaded, but only deleted from that computer or on the storage itself.

## Change the storage or turn it off

- **Another storage**: choose it in step 1 and click **Save changes**. Recordings on the old one stay, and VNVR no longer deletes old ones there.
- **Turn off**: switch **Recording backup** off and confirm. Recordings already uploaded stay, and files still waiting are not uploaded. Recording on the computer goes on as before.

## If something goes wrong

| What you see | What to do |
|---|---|
| An event has no video on the storage | The computer was not recording that camera then. Turn recording on, or check whether the computer's disk is nearly full: VNVR pauses recording when it is. |
| **The storage is full** | Free some space there, shorten **Keep on the storage** or set **Use at most**, then click **Try again now**. |
| **Sign in to the drive again** | Access expired or was removed. Sign in again in step 1. |
| More and more files are waiting | The upload cannot keep up. Raise **Upload speed**, or send less or fewer cameras. |
| A file ending in `.age` does not open on the storage | It is encrypted. Watch it in VNVR. |
| Space on Backblaze B2 does not shrink after deleting | B2 keeps old versions. Set a lifecycle rule on the bucket to remove them. |
