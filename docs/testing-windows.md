**English** · [Tiếng Việt](testing-windows.vi.md)

# Testing on Windows

Windows is the main release platform. The public repository builds on GitHub-hosted runners.
There are two layers of testing: automated, and by hand with the installer and real devices.

## 1. Automated checks

```sh
gh workflow run ci.yml --ref <branch> -f runners=github
gh workflow run release.yml --ref <branch> -f mac=github -f windows=github   # builds installers, artifact vnvr-windows_amd64
```

Pass the options: the default for a manual run is the maintainers' own self-hosted runners.

To run them on your own Windows computer you need Git, Visual Studio 2022 **Build Tools** (workload *Desktop
development with C++*), the WebView2 Runtime (included in Windows 11), Go, Node.js with pnpm, and Rust:

```powershell
cd core; go vet ./...; go test ./...
cd ../ui; pnpm install --frozen-lockfile; pnpm check; pnpm test; node scripts/i18n-extract.mjs --strict
pnpm sidecars
cd src-tauri; cargo check --locked; cargo test --locked
cd ..; pnpm bundle --bundles nsis
```

## 2. Manual checks with the installer

Run the installer (on the same LAN as a recorder if you want to test real devices), then check:

- [ ] The installer registers the `vnvr-core` service (*services.msc*: Running, Automatic); uninstalling removes it.
- [ ] Open the app: it connects to the service through the named pipe without asking for admin rights.
- [ ] The LAN scan finds the recorder (including recorders that do not answer multicast, shown as TCP).
- [ ] Add a recorder: the password is stored with DPAPI and it still connects after a reboot.
- [ ] Live: grid, zoom, full screen, HD/SD, no distorted picture when switching cameras.
- [ ] Playback: timeline, 1–8× speed, a saved MP4 clip opens in the Windows player.
- [ ] PTZ and presets.
- [ ] People/vehicle AI uses the GPU (DirectML); watch CPU/GPU use in Task Manager.
- [ ] Recording on this computer: the switch, schedule, event recording; the computer does not sleep while recording.
- [ ] Hub: turn on Hub, pair another computer, watch remotely.
- [ ] In normal use Windows Firewall does not ask to open a port (the core listens on 127.0.0.1 only; receiving a handover over the network temporarily opens a LAN port).
- [ ] Restart Windows: the service starts before sign-in.

## Installers built on a Mac

An installer from `scripts/build-windows-on-mac.sh` has never run on Windows. Before publishing it, install it,
upgrade from an older version and uninstall it on a real Windows computer.
