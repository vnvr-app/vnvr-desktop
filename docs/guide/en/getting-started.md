# Getting started

## Installing

**Windows 10/11 (64-bit).** Run the `.exe` installer. It installs for the whole computer (into `Program Files\VNVR`, which needs administrator rights) and registers the `vnvr-core` service: it starts with Windows, even before anyone signs in. The service is tied to the Windows account that installed it, so install from the account you use every day (see [Troubleshooting](troubleshooting.md)).

**macOS (Apple Silicon and Intel).** Open the `.dmg` and drag VNVR into Applications. macOS has no separate service: the app starts the VNVR service when it opens and stops it when you quit (unless it is recording, see [Recording](recording.md)).

A build that is not code-signed may make Windows SmartScreen or macOS Gatekeeper warn you the first time you open it.

VNVR's data (device list, settings, logs):

| | Data folder | Service log |
|---|---|---|
| Windows | `%LOCALAPPDATA%\VNVR` | `%LOCALAPPDATA%\VNVR\logs\core.log` |
| macOS | `~/Library/Application Support/VNVR` | `~/Library/Application Support/VNVR/logs/core.log` |

Device passwords are not in these files: the service stores them encrypted with the operating system's secret store (DPAPI on Windows, the Keychain on macOS).

## First-run setup

The first time you open VNVR with no devices, a short setup appears. Every step can be skipped (**Skip setup**, or Esc); nothing turns on by itself.

1. **Language and theme.** English or Tiếng Việt; Dark, Light or the system setting.
2. **Add your cameras.** Three ways, the same as the **Add device** dialog (see [Adding devices](adding-devices.md)):
   - **Find my cameras**: scans the network and shows what it finds.
   - **Add by IP or RTSP**: type an address, or paste an RTSP stream address.
   - **Add via vendor cloud (serial)**: for a recorder elsewhere that has the vendor P2P turned on.

   After adding, setup shows how many devices and cameras were added. Add as many as you like, or choose **Add devices later**.
3. **How will you use this computer?** This only decides where VNVR takes you when you finish:
   - **Just view**: live video and the recorders' recordings. Nothing is recorded here and the computer sleeps as usual.
   - **Record on this computer too**: opens **Settings › Recording settings**. Recording stays **off** until you turn on the switch yourself (see [Recording](recording.md)).
   - **Also be a Hub**: opens the **Hub** page to turn on remote access (see [Hub](hub.md)).

Setup appears on its own only once. Open it again at any time with **Help › Run setup again**.

## The main pages

The rail on the left has:

- **Home**: every recorder and camera, with the latest picture of each channel. Click a channel to open it on the live wall.
- **Live**: the live wall (see [Live view](live-view.md)).
- **Playback**: recordings from the recorders, and from this computer if it records (see [Playback](playback.md)).
- **Events**: motion, people, vehicles and more, by day (see [Events and AI](events-and-ai.md)).
- **AI**: what is analysed, search and alerts. Turn detection on per camera (see [Events and AI](events-and-ai.md)).
- **Hub**: remote access (see [Hub](hub.md)).
- **Help** and **Settings** at the bottom.

With no devices, Home, Live, Playback and Events show the three ways to add a device instead of a blank page.

The top bar shows the role of this computer (**Standalone**, **Hub** or **Client**), how many are viewing remotely when it is a Hub, a **Recording now** / **Recording paused** badge while it records, and the theme and language buttons.

## Help

Click **Help** in the rail:

- **Open the user guide**: opens this guide in your browser.
- **Run setup again**.
- **Copy diagnostics**: app and service versions, OS, language, number of devices and channels, how they connect, the role of this computer, relay mode, paired devices by role, and whether it records. **No** IP addresses, serial numbers, names or passwords. The text is shown in the dialog so you can read it first.
- **Report a problem**: opens a new GitHub issue with the diagnostics filled in. Nothing is sent until you submit it on GitHub yourself (you need a GitHub account).
- The keyboard shortcuts (see [Live view](live-view.md#shortcuts)).
