# VNVR Server: installation (beta)

[Tiếng Việt](server-install.vi.md)

VNVR Server is VNVR without a screen: it runs on Proxmox, a mini PC or a NAS,
records around the clock and is managed in a web browser on your network.
It is free, like the desktop app. 64-bit Intel/AMD (amd64) is supported;
arm64 (for example a TV box running Armbian) is experimental. AI detection
runs on the processor; no graphics card is used yet.

## Before you start

Recording stops while less than 10 GB of the recording disk is free, so give
the machine a disk with room well above that.

- **Keep it on your own network.** Do not forward its port to the internet.
  To watch from away, use the Hub (pair your phone) or a VPN.
- **Camera passwords** are encrypted, but the key lies in the server's data
  folder. Whoever can copy that folder, a virtual machine disk or a Proxmox
  snapshot or backup can read them. Guard those copies.
- You need the address of the server afterwards: give it a fixed address in
  your router or pfSense (a DHCP reservation).

## One command

Without downloading anything first. On the Proxmox host (the version is in the second address):

```bash
wget -q https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/create-lxc.sh && sh create-lxc.sh https://github.com/vnvr-app/vnvr-desktop/releases/download/v0.7.0/vnvr-server_0.7.0_amd64.deb
```

On Debian or Ubuntu:

```bash
wget -qO- https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/install.sh | sudo sh
```

With Docker Compose:

```bash
mkdir -p vnvr && cd vnvr && wget -q https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/compose.yaml && docker compose up -d
```

## Proxmox (recommended): an LXC container

1. From the release page, download `vnvr-server_<version>_amd64.deb` and
   `create-lxc.sh` to the Proxmox host (the host's Shell).
2. Run:

   ```bash
   sh create-lxc.sh vnvr-server_<version>_amd64.deb
   ```

   It creates a Debian 12 container, installs VNVR and prints the address and
   the setup code.

Settings are given before the command, for example a fixed address, a bigger
disk, or a folder of the host for the recordings:

```bash
IP=192.168.1.50/24 GATEWAY=192.168.1.1 DISK=64 RECORDINGS=/mnt/disk/vnvr sh create-lxc.sh vnvr-server_<version>_amd64.deb
```

Others: `CTID`, `NAME`, `CORES`, `MEMORY`, `BRIDGE`, `STORAGE`,
`TEMPLATE_STORAGE` (described at the top of the script). The bridge must
reach the cameras' network.

## Debian or Ubuntu (virtual machine, mini PC, Armbian)

```bash
sudo apt install ./vnvr-server_<version>_amd64.deb
```

Recordings go to `/srv/vnvr`; mount your recording disk there before
installing, or add it later (see "Another disk"). The setup code:

```bash
sudo cat /var/lib/vnvr/web/setup-code
```

Or let the script do it: download `install.sh` from the release page and run
it. It picks the package for the machine, checks the download and installs it;
running it again upgrades.

```bash
sudo sh install.sh
```

## Docker Compose

Linux hosts only (the server uses the host's network). Download
`compose.yaml` from the release page, set your time zone in it, then:

```bash
docker compose up -d
```

```bash
docker compose logs vnvr
```

The log shows the setup code.

## First sign-in

1. On a computer of the same network open `https://<server address>:8480`.
2. The browser warns about the certificate: the server signed it itself. The
   server's log shows its SHA-256 fingerprint if you want to compare; then
   continue.
3. Type the setup code and choose an administrator password (10 characters or
   more). There is no default password.
4. Add cameras, turn on recording, and if you like pair your phone under Hub.

## Settings of the server

Debian and LXC: in `/etc/default/vnvr`, line `VNVR_ARGS=`, then
`sudo systemctl restart vnvr`. Docker: `command:` in `compose.yaml`.

| Flag | For |
|---|---|
| `--web-allow=100.64.0.0/10` | opening it through Tailscale |
| `--web-host=camera.home.example` | opening it by a name of your own |
| `--web-root=/mnt/disk2` | another folder for recordings or backups |
| `--web-cert=… --web-key=…` | your own certificate |
| `--web-http --web-trusted-proxy=192.168.1.5` | behind a reverse proxy at that address |
| `--scan-subnets=192.168.1.0/24,192.168.10.0/24` | TCP vendor-port discovery across routed RFC1918 `/24` subnets (max 8) for NAT VMs / L3 Mesh |
| `--ai-threads=2 --ai-fps=2 --ai-model=nano` | bound ONNX CPU threads (`0`: cgroup `cpu.max` aware, capped at `2`) and AI FPS on VMs |
| `--min-free-gb=10` | absolute free-space pause floor (`1..100` GiB) with resume hysteresis |
| `--vault-passphrase-file=/etc/vnvr/vault.passphrase` | wrap the master Vault key in `vault.key.sealed` (or supply `CREDENTIALS_DIRECTORY/vault-passphrase`). Note: without a vTPM, `systemd-creds` host-key encryption remains recoverable from the same VM disk image/snapshot |

Opt-in shared-VM cgroup v2 limits live at `/usr/share/doc/vnvr-server/vnvr-vm.conf` (copy to `/etc/systemd/system/vnvr.service.d/10-vm.conf`, then `systemctl daemon-reload && systemctl restart vnvr`).

Without the last one, only private network addresses are answered and only
over HTTPS.

### Another disk

Mount it, give it to the server (`sudo chown vnvr:vnvr /mnt/disk2`; Docker:
`chown 10001:10001`, and mount it in `compose.yaml`), add `--web-root=/mnt/disk2`,
restart, then choose the folder under Settings, Recording.

## Backup, and moving from the desktop app

Settings, Backup: choose a folder of the server (best on another disk), set a
passphrase, and download a copy now and then. To move from VNVR on a computer,
back it up there, then on the server choose "Restore from a file…" and pick
that file. Recordings are not part of a backup; pair phones again.

Uploading to Google Drive, OneDrive, Dropbox, WebDAV or S3
([cloud-backup.md](cloud-backup.md)) is not offered in the browser yet.

## AI detection

Turn it on for each camera. The first time, the server downloads the AI
runtime and models, so it needs the internet then. It runs on the processor:
give the container or virtual machine at least 2 cores and 2 GB of memory,
turn AI on for a few cameras first, and watch the processor load.

## Upgrade

- Debian and LXC: `apt install ./vnvr-server_<new version>_amd64.deb` (in
  Proxmox: `pct push` the file into the container first). Settings, password,
  pairings and recordings stay.
- Docker: `docker compose pull && docker compose up -d`.

## Forgotten password

This clears the web password and prints a new setup code; cameras and
recordings stay.

```bash
sudo runuser -u vnvr -- /opt/vnvr/vnvr-core web-reset --data-dir /var/lib/vnvr
```

In Proxmox, put `pct exec <container id> --` in front and leave out `sudo`.
Docker:

```bash
docker compose exec vnvr /opt/vnvr/vnvr-core web-reset --data-dir /data
```

## If something is wrong

- The log: `journalctl -u vnvr` (Docker: `docker compose logs vnvr`).
- "Unknown server name": open the server by its IP address, or add the name
  with `--web-host`.
- A video does not play: the browser may not play H.265; choose the
  substream as H.264 on the camera, or use another browser.

## Remove

`sudo apt remove vnvr-server` removes the program. Settings (`/var/lib/vnvr`)
and recordings (`/srv/vnvr`) stay until you delete them.
