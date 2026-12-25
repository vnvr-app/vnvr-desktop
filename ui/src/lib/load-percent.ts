/**
 * The number in the loading ring. A stream reports no progress, so this only
 * counts time: fast at first, then ever slower, never claiming 100 before the
 * picture is there.
 */
export function loadPercent(ms: number): number {
  return Math.min(99, 1 + Math.floor(99 * (1 - Math.exp(-ms / 1800))));
}
