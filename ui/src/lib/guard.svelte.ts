// Monitoring drawn over the single-camera view, and which parts of it; kept
// until VNVR closes. Off until asked for.
export const guard = $state({
  on: false,
  person: true,
  vehicle: true,
  other: true,
  count: true,
  zones: false,
  events: false,
});
const TRIM = 'vnvr.guard.trim';
const stored = (): Record<string, number> => {
  try {
    return JSON.parse(localStorage.getItem(TRIM) ?? '{}') as Record<string, number>;
  } catch {
    return {};
  }
};
/** A camera's own correction of the box delay, in seconds. */
export const boxTrim = $state<Record<string, number>>(stored());
export function setBoxTrim(camera: string, seconds: number): void {
  boxTrim[camera] = seconds;
  try {
    localStorage.setItem(TRIM, JSON.stringify(boxTrim));
  } catch { /* kept until VNVR closes */ }
}
/** Where the maximized camera puts its switch: in the wall's top bar, off the picture. */
export const guardBar = $state<{ el: HTMLElement | null }>({ el: null });
export type GuardLayer = Exclude<keyof typeof guard, 'on'>;
