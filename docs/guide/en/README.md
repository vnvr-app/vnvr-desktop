# VNVR user guide

VNVR is an open-source (AGPL-3.0) app for viewing, playing back, controlling and recording cameras and recorders (NVRs) from many vendors, on Windows and macOS. It has two parts: the app you use, and the **VNVR service** (`vnvr-core`) running in the background, which holds the connections to your devices, their passwords and recordings. The app only talks to the service on the same computer.

## Contents

1. [Getting started](getting-started.md): installing, first-run setup, the main pages, Help
2. [Adding devices](adding-devices.md): network scan, by hand, through the vendor cloud, and what each means for security
3. [Live view and shortcuts](live-view.md)
4. [Playback and clips](playback.md)
5. [Events and AI](events-and-ai.md)
6. [Recording on this computer](recording.md)
7. [Remote access with the Hub](hub.md)
8. [Telegram alerts](telegram.md)
9. [Backup and restore](backup.md)
10. [Installing VNVR Server on Linux](server.md) (beta): Proxmox, Debian, Ubuntu, Docker
11. [Troubleshooting](troubleshooting.md)

## Conventions

- Buttons and menu items are in **bold**, as the app shows them in English.
- A "recorder" is an NVR/DVR; a "channel" is one camera on a recorder; "main / sub stream" is HD / SD.
- Change the language with the globe icon in the top bar, or in **Settings › General**.
