**English** · [Tiếng Việt](installer.vi.md)

# Guide for installers

For people who install cameras and set up VNVR for customers (shops, workshops, families). Turn on **Settings › Customer setup** to get the tools below; turn it off when the job is done.

## 1. Turn on customer setup

1. Open **Settings › Customer setup** and turn on **I'm installing this for someone else**.
2. Enter **Your name or company**. It is shown to the customer at handover and in the audit log.

Every device paired with the Hub while this is on (for example your laptop or phone) is marked **Installer**, so VNVR knows at handover which devices to remove.

## 2. Add many devices at once

1. Under **Shared login**, enter the user name and password you set on the recorders/cameras and click **Use this login**. The password stays only in the memory of the VNVR service and is not written to disk; it is gone when you turn off customer setup (or restart the computer).
2. Under **Add many devices**, click **Scan network**. Devices already added are not listed again; a **Not activated** device needs a password set with the vendor's tool first.
3. Select the devices and set a **Name pattern** if you want: `Cam {n}` → Cam 1, Cam 2…; `Cam {nn}` → Cam 01, Cam 02…; `{host}` is the IP address. Leave it empty to keep the device's name.
4. Click **Add N devices**. Each device shows its own result: added, already there, or failed with the reason (wrong password, account locked, cannot connect). Each device gets its own saved copy of the password in the computer's secret store, as when adding one at a time.

To change a device's name, address, RTSP path or password later: click the Manage (gear) icon next to the device in the list on the left of Live, the pencil button on a camera tile, or Settings › Devices › Edit.

## 3. Check the site before you leave

Under **Site checklist**, click **Run checks**. For each device:

- **Channels online**: how many channels have a picture, and which have lost signal.
- **Recording**: how many channels record on this computer, and on how many the recorder has footage from the last hour.
- **Clock**: the device's time compared with the computer's. If it is more than 60 seconds off, a **Sync time** button appears. VNVR **never sets the time by itself**; only when you click. Check first that the computer's time and time zone are right.
- **Remote access**: whether this computer is a Hub yet and whether the Relay is connected.
- **Security**: run the security check of each device before handover.

Anything that does not pass is marked **Check**.

## 4. Hand over to the owner

This computer must be a **Hub** (Hub in the left rail › Turn on Hub), and the customer's computer must be on the same LAN during the handover.

1. Under **Hand over to the owner**, click **Start handover**.
2. Choose **Your access after handover**: none, 7, 30 or 90 days. This is only a request: the customer decides.
3. Click **Create handover code**. A link and a QR code appear (they expire after 5 minutes and work once).
4. On the customer's computer: open VNVR › **Hub › Connect to another Hub** and paste the link. It shows your name, a 6-digit code, and a box to **let the installer keep maintenance access for N days** (not ticked by default).
5. On the Hub, compare the 6-digit code with the customer's computer and click **Codes match, hand over**.

The result:

- The customer's computer becomes the **owner** of the Hub.
- Your devices (paired during customer setup) and any previous owner: if the customer allows it, they become **operators** for a limited time (live view, playback, PTZ; no administration) and lose access automatically when it expires; otherwise they are removed at once.
- Ordinary viewer/operator devices (for example a guard's computer) stay as they are.
- The customer can remove your maintenance access at any time: on their computer, **Hub › Connect to another Hub › Who can use…** › **Revoke**.

Then turn off customer setup: the shared password is erased from memory.

## 5. Audit log

**Settings › Audit log** records who did what and when: devices added/removed/edited, device passwords changed, recording settings changed, pairing/revoking/handover, remote viewing sessions, remote PTZ, clip/picture exports. **Passwords are never written.**

- Filter by time, kind of action and actor (this computer, the VNVR service, or each paired device).
- **Check integrity**: every entry holds the hash of the previous one, so editing or deleting an entry in the database is detected.
- **Export CSV** to `Documents/VNVR` to send to the customer or keep on file.
- **Keep entries**: 1 year by default.

The log is per computer: the Hub's log records what was done on the Hub and what remote devices did through it.

## 6. The Installer page

**Installer** in the left rail manages customers and projects (devices, floor plan, checks, papers, handover), with field tools, disk and PoE calculators, bulk changes, a price list, quotes and acceptance records with signatures exported as PDF, and backup and restore of your site book.
