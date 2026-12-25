// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// "Check before leaving": what the core answers per device, and how bad each part is.
// Pure: runs under `node --test`.

export type CheckResult = {
  reachable: boolean;
  code?: string;
  channels: number;
  online: number;
  offline: string[];
  footage: number;
  searched: number;
  clock?: { driftSeconds: number; zoneDiffers: boolean };
  password: '' | 'weak' | 'default';
};

export type Level = 'ok' | 'warn' | 'fail';
export type Checked = { deviceId: string; name: string; result: CheckResult };
/** The data of a saved check run. */
export type CheckRun = { devices: Checked[] };

/** A device clock further off than this is flagged. */
export const CLOCK_TOLERANCE = 60;

export const channelLevel = (r: CheckResult): Level => (r.online === 0 ? 'fail' : r.online < r.channels ? 'warn' : 'ok');
/** A device that cannot be searched is something to look at, not a pass. */
export const footageLevel = (r: CheckResult): Level => (r.searched > 0 && r.footage === r.searched ? 'ok' : 'warn');
export const clockLevel = (r: CheckResult): Level => (!r.clock || r.clock.zoneDiffers || Math.abs(r.clock.driftSeconds) > CLOCK_TOLERANCE ? 'warn' : 'ok');
export const passwordLevel = (r: CheckResult): Level => (r.password ? 'warn' : 'ok');

export function deviceLevel(r: CheckResult): Level {
  if (!r.reachable) return 'fail';
  const all = [channelLevel(r), footageLevel(r), clockLevel(r), passwordLevel(r)];
  return all.includes('fail') ? 'fail' : all.includes('warn') ? 'warn' : 'ok';
}

/** How many devices need a look. */
export const toLookAt = (run: CheckRun) => run.devices.filter((d) => deviceLevel(d.result) !== 'ok').length;
