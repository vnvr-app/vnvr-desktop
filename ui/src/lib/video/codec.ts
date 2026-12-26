// A webview without an H.265 decoder (many Windows computers: it needs one in
// the graphics hardware) never shows an H.265 stream, so none is asked for.

import type { Channel, StreamKind } from '../../core/types.ts';

/** The codec string offered to the gateway (mse.ts). */
const HEVC = 'video/mp4; codecs="hvc1.1.6.L153.B0"';

export function canPlayHevc(): boolean {
  const w = globalThis as unknown as { ManagedMediaSource?: typeof MediaSource; MediaSource?: typeof MediaSource };
  const ms = w.ManagedMediaSource ?? w.MediaSource;
  // Without MediaSource nothing plays; that fails on its own, with its own words.
  return !ms || ms.isTypeSupported(HEVC);
}

/** The stream to open for the one wanted: the SD one instead of H.265 that cannot play; null when neither can. */
export function playableStream(channel: Pick<Channel, 'main' | 'sub'> | undefined, wanted: StreamKind, hevc: boolean): StreamKind | null {
  if (hevc || channel?.[wanted]?.codec !== 'h265') return wanted;
  return wanted === 'main' && channel.sub?.codec !== 'h265' ? 'sub' : null;
}
