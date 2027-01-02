**English** · [Tiếng Việt](README.vi.md)

# VNVR Desktop

**One app for every camera.** View, control and play back cameras and recorders (NVRs) on Windows and macOS: Hikvision, Dahua and KBVision natively; Imou, EZVIZ, XMeye and other brands on the local network through their Hikvision- or Dahua-compatible interface, ONVIF or RTSP, depending on what the device offers.

Download: [latest release](https://github.com/vnvr-app/vnvr-desktop/releases/latest) · Website: [vnvr.app](https://vnvr.app)

[![Discord](https://img.shields.io/badge/Discord-Join%20us-5865F2?logo=discord&logoColor=white)](https://discord.gg/Akb7XrJgYg)

## Screenshots

*Demo data.*

| Home | Live view |
|---|---|
| ![Home](docs/images/home.webp) | ![Live view](docs/images/live-wall.webp) |

| Playback | Events |
|---|---|
| ![Playback](docs/images/playback.webp) | ![Events](docs/images/events.webp) |

| AI zones and counting lines | Vehicle counting |
|---|---|
| ![AI zones and counting lines](docs/images/ai-setup.webp) | ![Vehicle counting](docs/images/ai-counting.webp) |

<p><img src="docs/images/phone-live.webp" width="260" alt="Live view on a phone"></p>

## What it does

- Live wall with groups, zoom and two-way talk; playback of recorder footage and recording on this computer.
- Adds cameras by LAN scan, address, serial number (Dahua/KBVision P2P) or QR code.
- AI on your own computer: object, number plate and face events. Off until you turn it on.
- Installer tools: customers, projects, floor plans, calculators, quotes, handover.
- **Hub**: your phone or another computer watches your cameras through this computer.

| Role | What it does |
|---|---|
| Standalone (default) | Cameras on this computer and its network |
| Hub | Remote viewing through a Relay |
| Connect to a Hub | View the cameras of another VNVR Hub |

Video is encrypted between the Hub and your device. A Relay only helps them find each other or passes on encrypted packets.

## VNVR Cloud and your own Relay

Official builds can use VNVR Cloud (`relay.vnvr.app`), which needs a free sign-in. A Hub without a sign-in works on the local network only.

Builds made from this source have no VNVR Cloud address. Run [your own Relay](relay/README.md), for example behind a Cloudflare Tunnel.

## A camera does not work?

In the add-device dialog or the camera's menu, open **Error details**, copy the report and paste it into a [new issue](https://github.com/vnvr-app/vnvr-desktop/issues/new/choose). The report leaves out passwords, user names, addresses and serial numbers. Read it before you send it. For questions, ask on [Discord](https://discord.gg/Akb7XrJgYg).

## VNVR Server for Linux (beta)

VNVR without a screen, on Proxmox, a mini PC, a NAS or Docker, managed in a web browser on your own
network. On Debian or Ubuntu:

```bash
wget -qO- https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/install.sh | sudo sh
```

Proxmox and Docker are in the [guide](docs/guide/en/server.md). See also [installation](docs/reference/server-install.md) and
[the web interface](docs/reference/server.md).

## Build from source

You need Go, Node.js with pnpm, and Rust.

```sh
cd ui
pnpm install
pnpm sidecars
pnpm bundle --bundles app   # macOS
pnpm bundle --bundles nsis  # Windows
```

Details: [docs/release.md](docs/release.md).

## Documentation

- [User guide](docs/guide/README.md)
- [Architecture](docs/architecture.md) · [Reference](docs/reference/README.md)
- [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md)

## License

[GNU AGPL v3](LICENSE): you may use, change and share VNVR; if you distribute a changed version, or let others use it over a network, you must publish its source under the same licence. The name and logo "VNVR" are trademarks and are not covered by the license (see [NOTICE](NOTICE)). Third-party components: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
