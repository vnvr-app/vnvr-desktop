# Installing VNVR Server on Linux

VNVR Server is VNVR without a screen: it runs on Proxmox, a mini PC or a NAS, records around the clock and is managed in a web browser on your network. It is free, like the desktop app.

> **Beta**, available from version 0.6.1. 64-bit Intel/AMD (amd64) is supported; arm64 (for example a TV box running Armbian) is experimental. If something fails, please [tell us](https://github.com/vnvr-app/vnvr-desktop/issues).

## Before you start

- A 64-bit Linux machine: **Debian 12, Ubuntu 22.04 or newer**, Proxmox, or a machine with Docker. Docker works on Linux hosts only.
- A large disk: **recording stops while less than 10 GB of the recording disk is free**.
- Give the machine a **fixed address** in your router (DHCP reservation), so you find it again.
- **Keep it on your own network.** Do not forward VNVR's port to the internet. To watch from away, use the [Hub](hub.md) or a VPN.

Each way below is **one command** to paste into the machine's terminal (or SSH), so there is nothing to download and copy into a virtual machine. To download by hand, the files are on the [release page](https://github.com/vnvr-app/vnvr-desktop/releases/latest).

## Install

Pick one of the three ways.

### Proxmox (recommended)

Paste into the **Shell** of the Proxmox host:

```bash
wget -q https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/create-lxc.sh && sh create-lxc.sh https://github.com/vnvr-app/vnvr-desktop/releases/download/v0.7.0/vnvr-server_0.7.0_amd64.deb
```

The script creates a Debian 12 container, installs VNVR and prints the **address** and the **setup code**. `0.7.0` in the command is the version; change it when a newer one is out. To set the address, the disk size or a folder for recordings, put them before `sh create-lxc.sh`, for example:

```bash
IP=192.168.1.50/24 GATEWAY=192.168.1.1 DISK=64 RECORDINGS=/mnt/disk/vnvr sh create-lxc.sh https://github.com/vnvr-app/vnvr-desktop/releases/download/v0.7.0/vnvr-server_0.7.0_amd64.deb
```

### Debian or Ubuntu

```bash
wget -qO- https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/install.sh | sudo sh
```

Signed in as `root` on a machine without `sudo`, leave `sudo` out. The command gets the latest release, picks the package for the machine, checks it and installs it. To read the script first, download it with `wget`, then `sudo sh install.sh`. To see the setup code:

```bash
sudo cat /var/lib/vnvr/web/setup-code
```

Recordings go to `/srv/vnvr`; mount your recording disk there before installing.

### Docker Compose

```bash
mkdir -p vnvr && cd vnvr && wget -q https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/compose.yaml && docker compose up -d
```

The log shows the setup code:

```bash
docker compose logs vnvr
```

The time zone is `Asia/Ho_Chi_Minh` by default; to change it, edit `TZ` in `compose.yaml` and run `docker compose up -d`.

## First visit: set the password

On a computer of the same network open `https://<server address>:8480`. The browser warns about the certificate because the server signed it itself; check that the address is right, then continue.

1. Type the **Setup code** from the installation.
2. Choose an **Administrator password** of 10 characters or more, and type it again. There is no default password.
3. Press **Set password and continue**.

The short first-run setup of the desktop app follows; you can **Skip setup**.

## Add a camera

On the home page press **Add by IP or RTSP**.

1. Choose the **Brand**, or leave **Other or not sure** and VNVR detects it.
2. Type the **IP address or host name** of the camera or recorder.
3. Type the device's **User name** and **Password**.
4. Press **Add device**.

Network scan and the vendor cloud are on the neighbouring tabs, see [Adding devices](adding-devices.md).

## Live view

Open **Live** and pick a camera or recorder in the list on the left.

What plays depends on the browser. A camera with no picture may be sending H.265: set its substream to H.264, or use another browser.

To record, see [Recording](recording.md). To watch on your phone, open **Hub** and pair it.

## Differences from the desktop app

- Some actions (showing a device's QR code, pairing a phone, changing a camera password, backup…) ask for the administrator password again.
- Backup works to a folder of the server, and to WebDAV or S3. **Google Drive, OneDrive and Dropbox cannot be connected from the browser yet**, nor can a configuration be restored straight from a storage: download the file and restore from it.
- AI detection runs on the processor. It needs the internet the first time, to download the models; give it at least 2 cores and 2 GB of memory and try a few cameras first.
- **Camera passwords** are encrypted, but the key is in the server's data folder. Whoever can copy that folder, a virtual machine disk or a snapshot can read them, so guard those copies.

## Upgrade

| Installed with | Command |
|---|---|
| Debian, Ubuntu | Run the install command above again |
| Proxmox | `pct push` the new `.deb` into the container, then `apt install` it |
| Docker | `docker compose pull && docker compose up -d` |

Settings, password, pairings and recordings stay.

## If something is wrong

| Problem | What to do |
|---|---|
| Forgotten administrator password | `sudo runuser -u vnvr -- /opt/vnvr/vnvr-core web-reset --data-dir /var/lib/vnvr` (Docker: `docker compose exec vnvr /opt/vnvr/vnvr-core web-reset --data-dir /data`). Cameras and recordings stay. |
| "Unknown server name" | Open the server by its IP address, or add the name with `--web-host`. |
| The page does not open | Check that you are on the same local network. Read the log: `journalctl -u vnvr` (Docker: `docker compose logs vnvr`). |

Advanced settings (Tailscale, reverse proxy, your own certificate, another disk) are in the [installation reference](https://github.com/vnvr-app/vnvr-desktop/blob/main/docs/reference/server-install.md).
