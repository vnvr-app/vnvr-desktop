**VNVR Server for Linux, Docker and Proxmox (beta)**
- Run VNVR without a screen: it records around the clock and you manage it in a web browser on your network, in English or Vietnamese.
- Install on Proxmox with one script (LXC container), on Debian or Ubuntu with a .deb, or with Docker Compose.
- Protected by a password you set with a one-time code, over HTTPS; VNVR asks for the password again before it hands out anything sensitive.
- Back up to a folder of the server, download copies, and move over from the desktop app by restoring its backup.
- AI detection of people and vehicles, on the machine itself.
- Pair phones and computers through the Hub, as with the desktop app.
- Free, like the desktop app.

**Good to know**
- AI detection runs on the processor only, so how many cameras it can follow depends on the machine. It downloads its runtime and models when first turned on.
- 64-bit Intel/AMD is supported; arm64 is experimental.
- Keep it on your own network; do not forward its port to the internet.
- Camera passwords are encrypted with a key kept on the server, so guard copies and snapshots of its disk.
