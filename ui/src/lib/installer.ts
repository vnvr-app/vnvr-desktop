// Installer mode helpers: the naming pattern of bulk add (the same rule as
// core/internal/app/installer.go), result words and the clock check text.

import { t } from './i18n.svelte.ts';
import type { BulkState, DeviceTime } from '../core/types.ts';

/** Days of maintenance access an installer can ask for at handover; 0: none. */
export const MAINTENANCE_CHOICES = [0, 7, 30, 90];

export function maintenanceLabel(days: number): string {
  return days ? t('{count, plural, one {# day} other {# days}}', { count: days }) : t('None');
}

/**
 * The name a bulk-added device gets: {n} is the number, {nn} the number with
 * two digits, {host} the address. An empty pattern keeps the device's own name.
 */
export function patternName(pattern: string, n: number, host: string): string {
  if (!pattern.trim()) return '';
  return pattern
    .replaceAll('{nn}', String(n).padStart(2, '0'))
    .replaceAll('{n}', String(n))
    .replaceAll('{host}', host)
    .trim()
    .slice(0, 100);
}

export function bulkStateLabel(s: BulkState): string {
  switch (s) {
    case 'pending':
      return t('Waiting');
    case 'adding':
      return t('Adding…');
    case 'added':
      return t('Added');
    case 'exists':
      return t('Already added');
    case 'canceled':
      return t('Canceled');
    default:
      return t('Failed');
  }
}

export function bulkStateTone(s: BulkState): 'ok' | 'warn' | 'danger' | '' {
  return s === 'added' ? 'ok' : s === 'exists' ? 'warn' : s === 'failed' ? 'danger' : '';
}

/** "2 min slow", "in sync"… for the checklist's time row. */
export function driftText(d: DeviceTime): string {
  if (!d.supported) return t('Cannot read the clock of this device');
  const s = Math.round(d.driftSeconds);
  if (d.ok) return t('In sync with this computer');
  const abs = Math.abs(s);
  const amount = abs >= 3600 ? t('{count, plural, one {# hour} other {# hours}}', { count: Math.round(abs / 3600) }) : abs >= 60 ? t('{count, plural, one {# minute} other {# minutes}}', { count: Math.round(abs / 60) }) : t('{count, plural, one {# second} other {# seconds}}', { count: abs });
  return s < 0 ? t('{amount} slow', { amount }) : t('{amount} fast', { amount });
}
