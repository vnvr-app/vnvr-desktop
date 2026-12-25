# VNVR desktop UI

Tauri 2 shell (`src-tauri/`, Rust) around a Svelte 5 + TypeScript app (`src/`). The shell only owns the window, the tray and the connection to `vnvr-core`; everything else talks to the core through the typed client in `src/core`.

```bash
pnpm install
pnpm dev          # browser at http://localhost:1420 with the mock core
pnpm tauri dev    # desktop window, real vnvr-core over the pipe/socket
pnpm tauri:mock   # desktop window with the mock core
pnpm build        # svelte-check + production bundle in dist/
pnpm test         # Vitest: RPC client, mock core, wall layout/paging, forms
cd src-tauri && cargo check && cargo test
```

## Layout

| Path | What |
|---|---|
| `src/core/types.ts` | Contract types from `docs/reference/local-rpc.md` (keep in sync with `core/internal/rpc`, `core/internal/model`). |
| `src/core/client.ts` | `CoreClient`: one typed method per RPC method, `RpcError {code, message}`, notification helpers. |
| `src/core/tauri.ts` | Transport over the shell: `invoke('rpc')` and the `core://notify` event. |
| `src/core/mock/` | Mock core with the same `Transport` interface: demo devices, discovery results, scripted errors, `stream.state` drops and a looping fragmented test video played through the real MSE player. |
| `src/lib/wall.ts` | Pure layout, paging, drag-to-tile and shortcut logic for the Live Wall. |
| `src/lib/video/` | Players behind `VideoSurface`. Every codec plays over MSE/WebSocket (`mseUrl?token=`). The WebRTC player (Bearer token, SDP over POST) is kept behind `PLAYER_WEBRTC_ENABLED` in `player.ts`, off by default, because WebRTC in the gateway opens mDNS and wildcard UDP sockets. The mock core serves MSE from an in-page socket (`mock/mse-socket.ts`). |
| `src/components/` | TopBar, LiveWall, DeviceTree, CameraTile, VideoSurface, AddDeviceDialog, SettingsPage, Dialog. |
| `src/styles/app.css` | App shell layout, tokens only. Components come from `components.css`. |

## Mock core

The mock core is used when `VITE_CORE=mock` (`pnpm dev:mock`, `pnpm tauri:mock`) or when the dev server runs in a plain browser. It is never part of a production build. In the add-device dialog the passwords `wrong` and `locked` and any host in `10.255.0.0/16` give the matching device errors. In dev tools, `__vnvrMock.setTrackState('t1', 'reconnecting')` drives tile states by hand.

## Shell

- Connects to `\\.\pipe\vnvr-core` (Windows) or `<dataDir>/core.sock`, reads `<dataDir>/core.token`, sends `hello`, and answers `rpc('hello')` from that handshake, so the webview never sees the token. `VNVR_DATA_DIR` overrides `<dataDir>` for development.
- Errors from the shell itself have `code: -1` and an English `message`.
- `user_catalog(code)` reads a translation dropped into the user's data folder; `set_tray_labels` lets the webview translate the tray menu.
- The CSP allows only the app itself plus `http://127.0.0.1:*` / `ws://127.0.0.1:*` for the media gateway. Fonts are bundled (`@fontsource`), so the app makes no internet requests.

## Translations

All strings go through `t()`. After adding text run `node scripts/i18n-extract.mjs --write` and fill `locales/vi.json`; CI runs it with `--strict`.
