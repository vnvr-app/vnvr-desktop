// Transport over the Tauri shell: the Rust side owns the pipe/socket and the
// local token, and exposes `rpc(method, params)` plus the `core://notify` event.

import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import type { Transport } from './client.ts';
import { webDownload } from './web.ts';
import type { Notification } from './types.ts';

export function isTauri(): boolean {
  return typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window;
}

export function tauriTransport(): Transport {
  const listeners = new Set<(n: Notification) => void>();
  let unlisten: Promise<() => void> | null = null;

  return {
    call: (method, params) => invoke('rpc', { method, params }),
    subscribe(fn) {
      listeners.add(fn);
      unlisten ??= listen<Notification>('core://notify', (e) => listeners.forEach((l) => l(e.payload)));
      return () => {
        listeners.delete(fn);
      };
    },
  };
}

/** Reads a translation the user dropped into their data folder (`<data>/locales/<code>.json`). */
export async function userCatalog(code: string): Promise<Record<string, string> | null> {
  if (!isTauri()) return null;
  const text = await invoke<string | null>('user_catalog', { code });
  return text ? (JSON.parse(text) as Record<string, string>) : null;
}

/** Puts the translated labels on the tray menu. */
export async function setTrayLabels(show: string, quit: string): Promise<void> {
  if (isTauri()) await invoke('set_tray_labels', { show, quit });
}

/** Selects a saved file in Finder / Explorer; a browser on a server downloads
 *  it. Returns false in the browser preview. */
export async function revealPath(path: string): Promise<boolean> {
  if (!isTauri()) return import.meta.env.DEV ? false : webDownload(path);
  await invoke('reveal_path', { path });
  return true;
}

/** Opens a security advisory link in the browser (only known advisory sites). */
export async function openAdvisory(url: string): Promise<void> {
  if (isTauri()) await invoke('open_advisory', { url });
  else window.open(url, '_blank', 'noopener,noreferrer');
}

/** Puts the app window in or out of full screen (the browser page in dev). */
export async function setFullscreen(on: boolean): Promise<void> {
  if (isTauri()) {
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    await getCurrentWindow().setFullscreen(on);
    return;
  }
  if (on && !document.fullscreenElement) await document.documentElement.requestFullscreen?.().catch(() => undefined);
  if (!on && document.fullscreenElement) await document.exitFullscreen().catch(() => undefined);
}

/** Opens a VNVR page (user guide, new issue) in the browser. The shell refuses other sites. */
export async function openExternal(url: string): Promise<void> {
  if (isTauri()) await invoke('help_open', { url });
  else window.open(url, '_blank', 'noopener');
}

/** OS family and CPU ("macos aarch64"), or null outside the app. */
export async function platformName(): Promise<string | null> {
  return isTauri() ? invoke<string>('help_platform') : null;
}
