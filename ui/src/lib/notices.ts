// Text and links for the notification center. The core stores a kind and its
// parameters; the words are written here so they follow the language.

import type { NoticeItem } from '../core/types.ts';
import { PAGES, type Page } from './layout.ts';
import { t } from './i18n.svelte.ts';

export const SETTINGS_TABS = ['general', 'devices', 'recording', 'notifications', 'backup', 'installer', 'audit', 'about'] as const;
export type NoticeTab = (typeof SETTINGS_TABS)[number];

/** Where a notification leads: a page, and a Settings tab for "settings/<tab>". */
export interface NoticeTarget {
  page: Page;
  /** "people": the history of recognised people, on the AI page. */
  tab?: NoticeTab | 'people';
}

/** Reads a notification link such as "settings/about" or "hub"; unknown links lead nowhere. */
export function noticeTarget(link: string | undefined): NoticeTarget | null {
  if (!link) return null;
  const [page, tab] = link.split('/');
  if (!(PAGES as readonly string[]).includes(page)) return null;
  if (page === 'ai' && tab === 'people') return { page: 'ai', tab: 'people' };
  if (page === 'settings') {
    const known = (SETTINGS_TABS as readonly string[]).includes(tab ?? '');
    return { page: 'settings', tab: known ? (tab as NoticeTab) : 'general' };
  }
  return { page: page as Page };
}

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
    case 'backup.failed':
      return { title: t('Scheduled backups keep failing'), body: detail(p.error) ?? t('Open Backup in Settings to check the folder.') };
    case 'ai.failed':
      return { title: t('The AI service stopped working'), body: detail(p.error) };
    case 'relay.disconnected':
      return { title: t('Remote access is disconnected'), body: detail(p.error) };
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
