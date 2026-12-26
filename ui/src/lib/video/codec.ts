// A webview without an H.265 decoder (many Windows computers: it needs one in
// the graphics hardware) never shows an H.265 stream as it is.

import type { StreamKind } from '../../core/types.ts';

/** The codec string offered to the gateway (mse.ts). */
const HEVC = 'video/mp4; codecs="hvc1.1.6.L153.B0"';

export function canPlayHevc(): boolean {
  const w = globalThis as unknown as { ManagedMediaSource?: typeof MediaSource; MediaSource?: typeof MediaSource };
  const ms = w.ManagedMediaSource ?? w.MediaSource;
  // Without MediaSource nothing plays; that fails on its own, with its own words.
  return !ms || ms.isTypeSupported(HEVC);
}

export interface Plan {
  stream: StreamKind;
  /** Ask the core to convert it to H.264. */
  transcode: boolean;
}

/**
 * What to open for the stream wanted. H.265 that cannot play here is
 * converted; where that failed for the HD stream the SD one is taken. null:
 * nothing can be shown.
 */
export function plan(wanted: StreamKind, isH265: (s: StreamKind) => boolean, hevc: boolean, convertFailed: (s: StreamKind) => boolean): Plan | null {
  for (const stream of wanted === 'main' ? (['main', 'sub'] as const) : (['sub'] as const)) {
    if (hevc || !isH265(stream)) return { stream, transcode: false };
    if (!convertFailed(stream)) return { stream, transcode: true };
  }
  return null;
}
