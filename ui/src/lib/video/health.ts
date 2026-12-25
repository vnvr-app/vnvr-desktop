// Why a picture stands still, and what brings it back. A webview pauses video
// it thinks nobody sees, may drop buffered data, and does not always carry on
// by itself.

export interface Health {
  live: boolean;
  paused: boolean;
  /** The video's currentTime. */
  time: number;
  /** The buffered media around it; null while nothing was received. */
  buffered: { start: number; end: number } | null;
  /** How long currentTime has not moved, in ms. */
  stillMs: number;
  /** How long ago the last data arrived, in ms. */
  idleMs: number;
}

export type Cure = 'play' | 'seek' | 'reopen' | null;

/** Still this long with video waiting ahead: put the picture back on it. */
const UNSTICK_MS = 3000;
/** A live view still this long although data arrives is opened again. */
const REOPEN_MS = 10_000;
/** No data for this long: the camera is silent, not the player. */
const SILENT_MS = 4000;
/**
 * A silent camera is waited for longer: opening the same stream again brings
 * nothing, and the core replaces a source that stays silent by itself.
 */
const SILENT_REOPEN_MS = 30_000;
/** The first video of a live view may take this long (a P2P link). */
const FIRST_MS = 20_000;

export function cure(h: Health): Cure {
  if (!h.buffered) return h.live && h.stillMs >= FIRST_MS ? 'reopen' : null;
  // A recording that stands still may simply be over: never reopened.
  if (h.live && h.stillMs >= (h.idleMs >= SILENT_MS ? SILENT_REOPEN_MS : REOPEN_MS)) return 'reopen';
  const { start, end } = h.buffered;
  if (h.time > end + 0.5 || h.time < start - 0.5) return 'seek';
  if (h.paused) return 'play';
  if (h.stillMs >= UNSTICK_MS && end - h.time > 0.5) return 'seek';
  return null;
}
