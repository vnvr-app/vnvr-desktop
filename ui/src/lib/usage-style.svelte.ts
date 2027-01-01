// How the CPU, RAM and GPU readout looks, or that it is off: picked in Settings and
// remembered on this computer.
export const USAGE_STYLES = ['tracks', 'lines', 'bars', 'mini', 'top', 'off'] as const;
export type UsageStyle = (typeof USAGE_STYLES)[number];
const KEY = 'vnvr.usage.style';

export const asUsageStyle = (v: unknown): UsageStyle => (USAGE_STYLES.includes(v as UsageStyle) ? (v as UsageStyle) : 'tracks');

function stored(): UsageStyle {
  try {
    return asUsageStyle(localStorage.getItem(KEY));
  } catch {
    return 'tracks';
  }
}

export const usageLook = $state({ style: stored() });

/** The top bar has room for it only in a window wider than this; else it is text in the left rail. */
const TOP_FROM = 1100;

/** Where it is now, and its look there. */
export function usagePlace(style: UsageStyle, width: number): { rail?: 'bars' | 'lines' | 'tracks' | 'mini'; top?: true } {
  if (style === 'off') return {};
  if (style !== 'top') return { rail: style };
  return width > TOP_FROM ? { top: true } : { rail: 'lines' };
}

export function setUsageStyle(style: UsageStyle): void {
  usageLook.style = style;
  try {
    localStorage.setItem(KEY, style);
  } catch { /* kept until VNVR closes */ }
}
