// Where the interface runs: the desktop app (Tauri), the web interface of a
// server (vnvr-core --web), or a browser preview with the mock core.

import { isTauri } from './tauri.ts';

export const useMock = import.meta.env.VITE_CORE === 'mock' || (import.meta.env.DEV && !isTauri() && import.meta.env.VITE_CORE !== 'web');

/** Served by vnvr-core to a browser. */
export const isWeb = !isTauri() && !useMock;
