// The app draws its own title bar: the top bar is also the window's title bar.
// macOS keeps its traffic lights, drawn over the top bar's left end (Overlay
// title bar). Windows and Linux have no system frame (decorations: false), so
// the app draws minimize / maximize / close at the right end.

import { isTauri } from '../core/tauri.ts';

export type Chrome = 'none' | 'mac' | 'windows' | 'linux';

/** In the browser (dev only), `?chrome=windows|linux|mac` previews another frame; its buttons do nothing. */
function preview(): Chrome | null {
  if (!import.meta.env.DEV || typeof location === 'undefined') return null;
  const v = new URLSearchParams(location.search).get('chrome');
  return v === 'mac' || v === 'windows' || v === 'linux' ? v : null;
}

function detect(): Chrome {
  if (!isTauri()) return preview() ?? 'none';
  const ua = navigator.userAgent;
  if (/Mac/.test(ua)) return 'mac';
  if (/Windows/.test(ua)) return 'windows';
  return 'linux';
}

class WindowChrome {
  readonly kind: Chrome = detect();
  maximized = $state(false);
  fullscreen = $state(false);
  #started = false;

  /** Space the top bar leaves for the system's own buttons, or draws its own. */
  get drawsControls(): boolean {
    return (this.kind === 'windows' || this.kind === 'linux') && !this.fullscreen;
  }

  async init(): Promise<void> {
    if (this.kind === 'none' || this.#started) return;
    this.#started = true;
    const root = document.documentElement;
    root.dataset.chrome = this.kind;
    if (!isTauri()) return; // dev preview
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    const w = getCurrentWindow();
    const sync = async () => {
      this.maximized = await w.isMaximized();
      this.fullscreen = await w.isFullscreen();
      root.toggleAttribute('data-window-fullscreen', this.fullscreen);
    };
    await sync();
    await w.onResized(() => void sync());
  }

  async minimize(): Promise<void> {
    if (!isTauri()) return;
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    await getCurrentWindow().minimize();
  }

  async toggleMaximize(): Promise<void> {
    if (!isTauri()) return;
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    await getCurrentWindow().toggleMaximize();
  }

  /** Same as the system close button: the shell decides (tray or quit). */
  async close(): Promise<void> {
    if (!isTauri()) return;
    const { getCurrentWindow } = await import('@tauri-apps/api/window');
    await getCurrentWindow().close();
  }
}

export const chrome = new WindowChrome();
