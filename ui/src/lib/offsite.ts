// Words and choices for recordings sent to the user's own storage.
import { t } from './i18n.svelte.ts';
import { kindLabel } from './event-labels.ts';
import type { BackupDriveKind, EventKind, OffsiteConfig, OffsiteFile, OffsiteGroup } from '../core/types.ts';

export const DRIVE_NAMES: Record<BackupDriveKind, string> = { 'google-drive': 'Google Drive', onedrive: 'OneDrive', dropbox: 'Dropbox', webdav: 'WebDAV', s3: 'S3' };
/** Connected on the service's own page, not with a key. */
export const signsIn = (k: BackupDriveKind) => k === 'google-drive' || k === 'onedrive' || k === 'dropbox';

export const KEEP_DAYS = [7, 14, 30, 60, 90, 180, 365, 0];
export const LIMITS = [2, 5, 10, 20, 50, 100, 0];

export function groupLabel(g: OffsiteGroup | 'everyday'): string {
  switch (g) {
    case 'alerts':
      return t('Alerts');
    case 'incidents':
      return t('Incidents');
    case 'events':
      return t('Events');
    case 'motion':
      return t('Plain motion');
    default:
      return t('Everyday recordings');
  }
}

export function groupHelp(g: OffsiteGroup | 'everyday'): string {
  switch (g) {
    case 'alerts':
      return t('A clip of every AI rule violation, intrusion and line crossing.');
    case 'incidents':
      return t('A clip when a camera is covered, moved or loses its picture.');
    case 'events':
      return t('A clip when a person, a vehicle or another known object is seen.');
    case 'motion':
      return t('A clip of every movement, also leaves and rain. This makes many files.');
    default:
      return t('Everything this computer records, day and night. This needs a lot of space and a fast line.');
  }
}

/** What is sent, in one line: “Alerts, Incidents, Everyday recordings”. */
export const sentText = (c: OffsiteConfig) => [...(['alerts', 'incidents', 'events', 'motion'] as const).filter((g) => c.groups.includes(g)), ...(c.everyday ? (['everyday'] as const) : [])].map(groupLabel).join(', ');

export function fileLabel(f: Pick<OffsiteFile, 'label' | 'locked'>): string {
  if (f.locked) return t('Encrypted');
  if (f.label === 'recording') return groupLabel('everyday');
  return f.label.split(',').map((k) => kindLabel(k as EventKind)).join(', ');
}

/** Same setup, whatever the order things were ticked in. */
export function sameConfig(a: OffsiteConfig, b: OffsiteConfig): boolean {
  const key = (c: OffsiteConfig) => JSON.stringify({ ...c, groups: [...c.groups].sort(), cameras: c.cameras.map((x) => `${x.deviceId}:${x.channel}`).sort() });
  return key(a) === key(b);
}
