// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// PoE budget: total camera draw plus headroom, matched to a typical switch.

/** Headroom over the rated draw (IR at night, cable loss, ageing supply). */
export const POE_RESERVE = 0.3;
/** Typical PoE ports and total budget of small switches; uplink ports are not counted. */
export const POE_SWITCHES = [
  { ports: 4, watts: 60 },
  { ports: 8, watts: 120 },
  { ports: 16, watts: 250 },
  { ports: 24, watts: 370 },
  { ports: 48, watts: 740 },
];
/** Most a port gives the device: 802.3af, 802.3at (PoE+). */
export const AF_DEVICE_WATTS = 12.95;
export const AT_DEVICE_WATTS = 25.5;

export type PoeStandard = 'af' | 'at' | 'bt';

export function poeNeed({ cameras, watts }: { cameras: number; watts: number }) {
  const n = Math.max(0, cameras);
  const total = n * Math.max(0, watts);
  const need = total * (1 + POE_RESERVE);
  const largest = POE_SWITCHES[POE_SWITCHES.length - 1];
  const single = POE_SWITCHES.find((s) => s.ports >= n && s.watts >= need - 1e-9);
  const pick = single ?? largest;
  const count = single ? 1 : Math.max(Math.ceil(n / largest.ports), Math.ceil(need / largest.watts - 1e-9));
  const standard: PoeStandard = watts > AT_DEVICE_WATTS ? 'bt' : watts > AF_DEVICE_WATTS ? 'at' : 'af';
  return { total, need, count, ports: pick.ports, budget: pick.watts, usage: need / (pick.watts * count), standard };
}
