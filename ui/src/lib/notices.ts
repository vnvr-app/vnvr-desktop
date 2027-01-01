// Text and links for the notification center. The core stores a kind and its
// parameters; the words are written here so they follow the language.

import type { FlowNodeType, NoticeItem } from '../core/types.ts';
import { typeLabel } from './flows/blocks.ts';
import { PAGES, type Page } from './layout.ts';
import { awayText } from './outages.ts';
import { t } from './i18n.svelte.ts';

export const SETTINGS_TABS = ['general', 'devices', 'recording', 'storage', 'notifications', 'backup', 'mcp', 'installer', 'audit', 'about'] as const;
export type NoticeTab = (typeof SETTINGS_TABS)[number];

/** Where a notification leads: a page, and a Settings tab for "settings/<tab>". */
export interface NoticeTarget {
  page: Page;
  /** "people": the history of recognised people, on the AI page. */
  tab?: NoticeTab | 'people' | 'vehicles' | 'outages';
}

/** Reads a notification link such as "settings/about" or "hub"; unknown links lead nowhere. */
export function noticeTarget(link: string | undefined): NoticeTarget | null {
  if (!link) return null;
  const [page, tab] = link.split('/');
  if (!(PAGES as readonly string[]).includes(page)) return null;
  if (page === 'ai' && tab === 'people') return { page: 'ai', tab: 'people' };
  if (page === 'ai' && tab === 'vehicles') return { page: 'ai', tab: 'vehicles' };
  if (page === 'events' && tab === 'outages') return { page: 'events', tab: 'outages' };
  if (page === 'settings') {
    const known = (SETTINGS_TABS as readonly string[]).includes(tab ?? '');
    return { page: 'settings', tab: known ? (tab as NoticeTab) : 'general' };
  }
  return { page: page as Page };
}

/** "Gate (Shop)" for a camera of a recorder, else the device. */
const outageName = (p: Record<string, string>) => (p.camera && p.camera !== p.name ? `${p.camera} (${p.name})` : (p.name ?? ''));

export interface NoticeText {
  title: string;
  body?: string;
}

/** The title and the detail line of a notification. */
export function noticeText(n: Pick<NoticeItem, 'kind' | 'params'>): NoticeText {
  const p = n.params ?? {};
  const detail = (s: string | undefined) => (s ? t(s) : undefined);
  switch (n.kind) {
    case 'update.available':
      return { title: t('VNVR {version} is available', { version: p.version ?? '' }), body: t('Open About to read what is new and install it.') };
    case 'update.installed':
      return { title: t('VNVR was updated to {version}', { version: p.version ?? '' }) };
    case 'update.failed':
      return { title: t('The update to {version} did not finish', { version: p.to ?? '' }), body: detail(p.reason) };
    case 'update.rolledBack':
      return { title: t('VNVR went back to {version}', { version: p.from ?? '' }), body: t('The update to {version} will be skipped.', { version: p.version ?? '' }) };
    case 'recording.paused':
      return { title: t('Recording paused: the disk is almost full'), body: t('Free some space or choose another folder for recordings.') };
    case 'recording.offline':
      return {
        title: t('The recording folder is not connected'),
        body: p.fallback ? t('Recordings go to {fallback} until {folder} is back.', { fallback: p.fallback, folder: p.folder ?? '' }) : p.folder,
      };
    case 'recording.online':
      return { title: t('The recording folder is connected again'), body: t('Recordings go to {folder} again.', { folder: p.folder ?? '' }) };
    case 'backup.failed':
      return { title: t('Scheduled backups keep failing'), body: detail(p.error) ?? t('Open Backup in Settings to check the folder.') };
    case 'offsite.failed':
      return {
        title: t('Recordings are not reaching your storage'),
        body:
          p.state === 'full' ? t('The storage is full. Free some space there or keep fewer days.')
          : p.state === 'reconnect' ? t('Sign in to the drive again')
          : p.state === 'password' ? t('The encryption password is missing. Set it in Settings, Backup.')
          : t('VNVR keeps trying. Recording on this computer is not affected.'),
      };
    case 'ai.failed':
      return { title: t('The AI service stopped working'), body: detail(p.error) };
    case 'relay.disconnected':
      return { title: t('Remote access is disconnected'), body: detail(p.error) };
    case 'outage.lost': {
      const name = outageName(p);
      if (Number(p.count) > 1)
        return {
          title: t('{count} connections lost at the same time', { count: p.count }),
          body: p.all ? t('No device answers. Check this computer’s network, the router and the switch.') : t('{name} and others', { name }),
        };
      return { title: p.what === 'recording' ? t('Not being recorded: {name}', { name }) : t('Connection lost: {name}', { name }) };
    }
    case 'outage.back':
      if (Number(p.count) > 1) return { title: t('{count} connections are back', { count: p.count }), body: t('{name} and others', { name: outageName(p) }) };
      if (p.what === 'vnvr') return { title: t('VNVR is running again'), body: t('It did not run for {time}.', { time: awayText(Number(p.for)) }) };
      return { title: p.what === 'recording' ? t('Recorded again: {name}', { name: outageName(p) }) : t('Connected again: {name}', { name: outageName(p) }), body: t('Away for {time}', { time: awayText(Number(p.for)) }) };
    case 'outage.unstable':
      return { title: t('Keeps dropping: {name}', { name: outageName(p) }), body: t('Lost 3 times within an hour. No more notices until it is steady for 30 minutes.') };
    case 'outage.steady':
      return { title: t('Steady again: {name}', { name: outageName(p) }) };
    case 'scenario':
      return { title: p.text || p.scenario || t('Scenario'), body: [p.scenario, p.camera].filter(Boolean).join(' · ') };
    case 'scenario.failed':
      return {
        title: t('Scenario “{name}” failed at: {block}', { name: p.scenario ?? '', block: typeLabel(p.block as FlowNodeType) }),
        body: [detail(p.error), p.camera, p.more ? t('{count} more since the last notice', { count: p.more }) : ''].filter(Boolean).join(' · '),
      };
    case 'scenario.well':
      return { title: t('Scenario “{name}” works again: {block}', { name: p.scenario ?? '', block: typeLabel(p.block as FlowNodeType) }), body: p.camera };
    case 'identity.lost':
      return { title: t('{name} can no longer send messages', { name: p.name ?? '' }), body: p.provider === 'zalochat' ? t('Zalo has signed this account out. Sign in again in Settings, Notifications.') : t('The bot token is no longer accepted. Enter a new one in Settings, Notifications.') };
    case 'agent':
      return { title: p.text ?? '', body: t('From {name}', { name: p.name ?? '' }) };
    case 'person.seen':
      return { title: t('{name} was seen', { name: p.name ?? '' }), body: p.camera };
    case 'vehicle.pass': {
      const plate = p.plate || t('Unreadable');
      const title = p.event === 'out' ? t('Vehicle {plate} went out', { plate }) : p.event === 'overstay' ? t('Vehicle {plate} has stayed too long', { plate }) : t('Vehicle {plate} came in', { plate });
      return { title, body: [p.vehicle || (p.unknown === 'true' ? t('Not on the list') : ''), p.gate].filter(Boolean).join(' · ') };
    }
    case 'hub.pairRequest':
      return {
        title: t('{name} asks to connect to this Hub', { name: p.name || t('A device') }),
        body: t('Open Remote access to allow or refuse it.'),
      };
    default:
      return { title: t('Notification') };
  }
}

const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['day', 86_400_000],
  ['hour', 3_600_000],
  ['minute', 60_000],
];

/** "5 minutes ago", "yesterday", or "just now" under a minute. */
export function noticeAge(at: string, lang: string, now = Date.now()): string {
  const ms = now - Date.parse(at);
  if (!Number.isFinite(ms) || ms < 60_000) return t('Just now');
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' });
  for (const [unit, size] of UNITS) {
    if (ms >= size || unit === 'minute') return rtf.format(-Math.floor(ms / size), unit);
  }
  return '';
}
