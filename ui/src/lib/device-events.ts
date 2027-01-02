// A device's own events (motion, line crossing…), which the user can turn off.

import type { Device, DeviceEventsInfo } from '../core/index.ts';
import { t } from './i18n.svelte.ts';

/** The switch is offered for devices of this computer that send events. */
export const hasEventSwitch = (d: Device) => !d.remote && !!d.capabilities?.includes('events');

function cameras(list: readonly number[], d: Device): string {
  if (list.length === 1 && list[0] === 0) return d.name;
  if (list.length > 3 && list.length === d.channels.length) return t('all {count} cameras', { count: list.length });
  return list.map((n) => d.channels.find((c) => c.index === n)?.name || t('Channel {n}', { n })).join(', ');
}

/** What stops or changes when the events are turned off, a sentence each. */
export function eventUses(x: DeviceEventsInfo, d: Device): string[] {
  const out: string[] = [];
  const none = x.recording.filter((r) => !r.ai).map((r) => r.channel);
  const some = x.recording.filter((r) => r.ai).map((r) => r.channel);
  if (none.length) out.push(t('Event recording: nothing is recorded in hours set to events only ({cameras}).', { cameras: cameras(none, d) }));
  if (some.length) out.push(t('Event recording: only what VNVR’s AI sees is still recorded ({cameras}).', { cameras: cameras(some, d) }));
  if (x.alerts.length) out.push(t('Camera alerts: no longer sent ({cameras}). AI alerts are still sent.', { cameras: cameras(x.alerts, d) }));
  if (x.flows.length) out.push(t('Scenarios: no longer start when a camera of this device reports something ({names}).', { names: x.flows.map((f) => f.name).join(', ') }));
  if (x.clips.length) out.push(t('Clips sent to your storage: only those of VNVR’s AI events ({cameras}).', { cameras: cameras(x.clips, d) }));
  return out;
}
