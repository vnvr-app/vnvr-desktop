# VNVR user guide

VNVR is an open-source (AGPL-3.0) app for viewing, playing back, controlling and recording cameras and recorders (NVRs) from many vendors, on Windows and macOS. It has two parts: the app you use, and the **VNVR service** (`vnvr-core`) running in the background, which holds the connections to your devices, their passwords and recordings. The app only talks to the service on the same computer.

## Contents

1. [Getting started](getting-started.md): installing, first-run setup, the main pages, Help
2. [Adding devices](adding-devices.md): network scan, by hand, through the vendor cloud, webcams and capture devices, and what each means for security
3. [Live view and shortcuts](live-view.md)
4. [Camera groups](camera-groups.md): cameras of several recorders, watched together
5. [Playback and clips](playback.md)
6. [Events and AI](events-and-ai.md)
7. [Choose the AI for each camera](ai-models.md)
8. [Scenarios: the camera sees, VNVR acts](scenarios.md)
9. [Recording on this computer](recording.md)
10. [Remote access with the Hub](hub.md)
11. [Use a phone as a camera](phone-camera.md)
12. [Accounts for notifications: Telegram, Zalo Bot, Zalo Chat](telegram.md)
13. [Alerts for lost connections](lost-connections.md)
14. [Connect AI agents (MCP) and smart homes](agents.md)
15. [Backup and restore](backup.md)
16. [Back up recordings to your own storage](recording-backup.md)
17. [Installing VNVR Server on Linux](server.md) (beta): Proxmox, Debian, Ubuntu, Docker
18. [Troubleshooting](troubleshooting.md)

## Conventions

- Buttons and menu items are in **bold**, as the app shows them in English.
- A "recorder" is an NVR/DVR; a "channel" is one camera on a recorder; "main / sub stream" is HD / SD.
- Change the language with the globe icon in the top bar, or in **Settings › General**.
