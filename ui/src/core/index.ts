// Picks the core transport: the Tauri shell, or the mock core when
// VITE_CORE=mock or when running in a plain browser (`pnpm dev`).

import { CoreClient } from './client.ts';
import { tauriTransport } from './tauri.ts';
import { isWeb, useMock } from './platform.ts';
import { webTransport } from './web.ts';

export { isWeb, useMock };

export async function createCore(): Promise<CoreClient> {
  if (!useMock) return new CoreClient(isWeb ? webTransport() : tauriTransport());
  // Loaded on demand so the mock and its test video stay out of production code paths.
  const [{ MockCore }, { MockMseSocket }, { setMseSocketFactory }, video] = await Promise.all([
    import('./mock/index.ts'),
    import('./mock/mse-socket.ts'),
    import('../lib/video/mse.ts'),
    import('./mock/assets/test-pattern.mp4?url'),
  ]);
  setMseSocketFactory((url) => new MockMseSocket(url));
  // `?empty` starts with no devices, to try first-run setup and the empty pages.
  const empty = typeof location !== 'undefined' && new URLSearchParams(location.search).has('empty');
  const mock = new MockCore({ latencyMs: 120, videoUrl: video.default, persist: true, flakyEveryMs: 45_000, eventEveryMs: 25_000, aiDemo: true, devices: empty ? [] : undefined,
    // A real AI lab run, when one sits in core/third_party/samples/lab (dev server only; see vite.config.ts).
    labSample: import.meta.env.DEV ? '/__lab-sample' : undefined });
  // Dev tools handle for trying stream states by hand: __vnvrMock.setTrackState(id, 'offline').
  if (import.meta.env.DEV) (globalThis as { __vnvrMock?: unknown }).__vnvrMock = mock;
  return new CoreClient(mock);
}

export * from './client.ts';
export * from './types.ts';
export { revealPath, openExternal, platformName } from './tauri.ts';
