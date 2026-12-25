// Window layout state: main destinations, the device column and the right panel.

export const PAGES = ['home', 'live', 'playback', 'events', 'ai', 'hub', 'tools', 'site', 'settings', 'account'] as const;
export type Page = (typeof PAGES)[number];

/** Destinations that only show an "available in a later version" state. */
export const LATER_PAGES: readonly Page[] = [];

/** Settings keys for the layout, stored through settings.* like the other UI settings. */
export const LayoutKey = {
  devicesCollapsed: 'ui.layout.devicesCollapsed',
  inspectorOpen: 'ui.layout.inspectorOpen',
  tileInfo: 'ui.layout.tileInfo',
} as const;

/** Reads a stored "true"/"false"; anything else gives the fallback. */
export function parseFlag(v: string | null | undefined, fallback: boolean): boolean {
  if (v === 'true' || v === '1') return true;
  if (v === 'false' || v === '0') return false;
  return fallback;
}
