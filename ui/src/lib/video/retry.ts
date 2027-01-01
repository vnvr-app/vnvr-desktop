// How often a failed video is asked for again. A recorder has few resources:
// asking without end can keep it too busy to answer anybody.

export type RetryKind = 'reconnecting' | 'offline' | 'login' | 'locked' | 'sealed';

const LIVE_MS = [1000, 2000, 5000, 10_000, 30_000, 60_000];
const OFFLINE_MS = [15_000, 30_000, 60_000];
const PLAYBACK_MS = [2000, 5000, 10_000];
/** Another try with a refused login counts towards locking the account. */
const LOGIN_MS = 5 * 60_000;

/** Longest wait for the core to open a video. */
export const OPEN_TIMEOUT_MS = 30_000;
/** A video that played this long was fine: its next failure counts afresh. */
export const STEADY_MS = 30_000;

/**
 * Whether a video that broke off is opened again at once and without a login
 * check: a live view that played well until now has a good login, and each
 * second of waiting is a second of standing picture.
 */
export function quickReopen(playback: boolean, kind: RetryKind, playedMs: number): boolean {
  return !playback && kind === 'reconnecting' && playedMs >= STEADY_MS;
}

/**
 * The wait before try number `failures` + 1, or null to stop: a recording is
 * asked for a few times and then the person decides; a live view must come
 * back by itself, so it only slows down.
 */
export function retryDelay(playback: boolean, kind: RetryKind, failures: number): number | null {
  if (kind === 'login' || kind === 'locked' || kind === 'sealed') return playback ? null : LOGIN_MS;
  if (playback) return PLAYBACK_MS[failures] ?? null;
  const list = kind === 'offline' ? OFFLINE_MS : LIVE_MS;
  return list[Math.min(failures, list.length - 1)];
}
