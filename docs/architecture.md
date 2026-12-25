**English** · [Tiếng Việt](architecture.vi.md)

# Code architecture

This repository holds the core `vnvr-core` (Go), the desktop UI, the Relay and the account API.

```
vnvr-desktop/
├── core/                  Go module: github.com/vnvr-app/vnvr-desktop/core
│   ├── cmd/               vnvr-core (Windows service / process started by the app), vnvr-ai, development tools
│   ├── internal/
│   │   ├── app/           implements the local RPC methods
│   │   ├── rpc/, ipc/     JSON-RPC; named pipe (Windows) or Unix socket
│   │   ├── discovery/     ONVIF WS-Discovery, SADP, DHIP, port scan
│   │   ├── drivers/       hikvision/, dahua/, onvif/, rtsp/
│   │   ├── link/          vendor P2P (Dahua)
│   │   ├── stream/        go2rtc sidecar + media gateway (docs/reference/media.md)
│   │   ├── hub/           pairing, access rights, relay client, remote sessions
│   │   ├── cloud/         calls to api.vnvr.app (official builds)
│   │   ├── vault/         device secrets (DPAPI on Windows, Keychain on macOS)
│   │   ├── recorder/      recording on this computer
│   │   ├── ai/            detection, plates, faces, counting and rules (ONNX Runtime)
│   │   ├── security/      device security check
│   │   ├── installer/     customers, projects, handover packages
│   │   └── …              alerts, notify, audit, backup, store and others
│   └── testdata/          redacted device responses used as fixtures
├── ui/                    desktop UI: Tauri 2 (src-tauri/, a thin Rust shell) + web UI
│   ├── design/            design system: tokens.json (single source) + README
│   ├── src/               Svelte components, styles, i18n
│   ├── locales/           translations: vi.json (keys are the English sentences)
│   ├── preview/           page showing the components in both themes
│   └── scripts/           build-tokens.mjs, i18n-extract.mjs and others
├── relay/                 Relay server (separate Go module, see relay/README.md)
├── api/                   Cloudflare Worker for api.vnvr.app (updates, sign-in, licences)
├── models/                manifest of AI models (files are downloaded, not committed)
├── scripts/               builds sidecars, fetches go2rtc and models, local CI
└── docs/                  user guide, reference, release notes
```

## Desktop UI (Tauri 2)

- **Rust is only a thin shell:** windows, system integration, updates and the link to `vnvr-core`. No camera logic in Rust.
- **Video:** the webview plays WebRTC (H.264) and MSE (H.265) streams from go2rtc, run by `vnvr-core`.
- **Design:** [ui/design/README.md](../ui/design/README.md). The tokens in `ui/design/tokens.json` are the single source; `node ui/scripts/build-tokens.mjs` generates `tokens.css` (`--check` verifies it). **Dark by default** and **Light**, following the operating system until the user chooses. All colours come from tokens.
- **Languages:** the UI is written in English and the English sentence is the key: `t("Add device")`. Translations are flat JSON files in `ui/locales/`, loaded at run time, so adding or changing one **needs no rebuild**. `{name}` variables, ICU-style plural/select and context (`Record|verb`) are supported. `node ui/scripts/i18n-extract.mjs` lists untranslated strings; `--write` adds new keys to every language file.

## Important boundaries

- **The UI does not keep device passwords or private keys.** It calls RPC as a client; secrets are stored by `vnvr-core`.
- **One RPC protocol for every client.** The desktop UI, the phone app and a Desktop connected to another Hub use the same methods ([local-rpc.md](reference/local-rpc.md), [hub-protocol.md](reference/hub-protocol.md)); only the transport differs.
- **Drivers are separate and tested against fixtures.** One package per protocol, with tests that run on recorded responses, so contributors can run them without owning an NVR.
