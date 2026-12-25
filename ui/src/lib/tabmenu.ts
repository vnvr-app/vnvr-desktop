// Geometry of the two-level tab menu (components/TabMenu.svelte).

/** Where the sub-items start so that they sit centred under the open tab,
 * without leaving the band. All in px, from the band's left edge. */
export function subLeft(tabLeft: number, tabWidth: number, subWidth: number, bandWidth: number, pad = 8): number {
  const max = bandWidth - pad - subWidth;
  if (max <= pad) return Math.max(0, (bandWidth - subWidth) / 2); // fills the band: just centre
  return Math.round(Math.min(max, Math.max(pad, tabLeft + tabWidth / 2 - subWidth / 2)));
}
