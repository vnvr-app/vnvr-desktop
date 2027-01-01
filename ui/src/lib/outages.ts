// Words for lost connections: the Connections tab and its notices.

import type { NotifyConfig, Outage, OutageConfig, OutageDevice, OutageTarget } from '../core/types.ts';
import { t } from './i18n.svelte.ts';

/** How long something was away, in its two largest units. */
export function awayText(sec: number): string {
  const s = Math.max(0, Math.round(sec) || 0);
  const d = Math.floor(s / 86400);
  const h = Math.floor(s / 3600) % 24;
  const m = Math.floor(s / 60) % 60;
  if (d) return h ? t('{d} d {h} h', { d, h }) : t('{d} d', { d });
  if (h) return m ? t('{h} h {m} min', { h, m }) : t('{h} h', { h });
  if (m) return t('{m} min', { m });
  return t('{s} s', { s: s % 60 });
}

/** What a line of the history is about. */
export function outageTitle(o: Outage): string {
  switch (o.kind) {
    case 'camera':
      return t('Camera lost: {name}', { name: o.camera ?? '' });
    case 'recording':
      return t('Not being recorded: {name}', { name: o.camera || o.device || '' });
    case 'diskFull':
      return t('Recording stopped: the disk is full');
    case 'diskAway':
      return t('The recording folder is not connected');
    case 'vnvr':
      return o.reason === 'sleep' ? t('This computer was asleep') : o.reason === 'stopped' ? t('VNVR was closed') : t('VNVR was cut off');
    default:
      return t('Device lost: {name}', { name: o.device ?? '' });
  }
}

/** The second line: where it is, or what it means. */
export function outageDetail(o: Outage): string {
  switch (o.kind) {
    case 'camera':
      return o.device ?? '';
    case 'recording':
      return o.camera && o.camera !== o.device ? (o.device ?? '') : '';
    case 'diskFull':
    case 'diskAway':
      return o.device ?? '';
    case 'vnvr':
      return t('Nothing was watched or recorded on this computer.');
    default:
      return (o.cameras ?? 0) > 1 ? t('{count, plural, one {# camera} other {# cameras}}', { count: o.cameras ?? 0 }) : '';
  }
}

/** How pressing a device is; the list shows the worst first. */
export function outageRank(d: OutageDevice): number {
  const rank = { lost: 0, failing: 1, unknown: 4, ok: 4, skipped: 5, off: 6 } as const;
  const own = rank[d.state];
  if (own < 4) return own;
  if (d.state === 'off') return own;
  if (d.cameras.some((c) => c.state === 'lost')) return 2;
  if (d.refused || d.unstable || d.cameras.some((c) => c.state === 'failing' || c.unstable)) return 3;
  return own;
}

export const sameTarget = (a: OutageTarget, b: OutageTarget) => a.account === b.account && (a.chat ?? '') === (b.chat ?? '');
/** The chosen people and groups that are still linked, and their names. */
export function targetsOf(to: readonly OutageTarget[], c: Pick<NotifyConfig, 'identities' | 'ready'>): { target: OutageTarget; name: string }[] {
  return to.flatMap((x) => {
    if (x.account === 'webhook') return c.ready.includes('webhook') ? [{ target: x, name: t('Webhook') }] : [];
    const chat = c.identities.find((i) => i.id === x.account)?.chats.find((y) => y.id === x.chat);
    return chat ? [{ target: x, name: chat.name || chat.id }] : [];
  });
}

/** What a change gives up, one sentence each; empty: nothing to warn about. */
export function outageLosses(was: OutageConfig, now: OutageConfig, name: (deviceId: string, channel?: number) => string): string[] {
  const out: string[] = [];
  if (was.enabled && !now.enabled) return [t('VNVR stops watching: you will not hear of a lost camera, recorder or recording, here or by message.')];
  if (!now.enabled) return out;
  if (was.send && !now.send) out.push(t('No more messages: lost connections show only in VNVR.'));
  const devices = now.offDevices.filter((d) => !was.offDevices.includes(d));
  const cameras = now.offCameras.filter((c) => !now.offDevices.includes(c.deviceId) && !was.offCameras.some((x) => x.deviceId === c.deviceId && x.channel === c.channel));
  const names = [...devices.map((d) => name(d)), ...cameras.map((c) => name(c.deviceId, c.channel))];
  if (names.length) out.push(t('No longer watched: {names}. You will not hear when they are lost.', { names: names.join(', ') }));
  if (now.send && now.quietStart && (now.quietStart !== was.quietStart || now.quietEnd !== was.quietEnd))
    out.push(t('No messages from {from} to {to}: what is lost in that time is told only at the end of it.', { from: now.quietStart, to: now.quietEnd ?? '' }));
  if (now.waitSec > was.waitSec && now.waitSec >= 600) out.push(t('You hear of a loss only after {time}; shorter ones are not recorded.', { time: awayText(now.waitSec) }));
  return out;
}
