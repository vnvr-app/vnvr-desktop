// The words the customer and project pages use for statuses and dates.

import { t } from '../i18n.svelte.ts';
import { errorText } from '../errors.ts';
import { RpcError } from '../../core/client.ts';
import { daysUntil } from '../installer-shared/records/schedule.ts';
import type { ProjectStatus } from '../installer-shared/records/types.ts';

export const statusName = (s: ProjectStatus) =>
  s === 'quote' ? t('Quoting') : s === 'booked' ? t('Booked') : s === 'doing' ? t('In progress') : t('Done', { context: 'project' });

/** "2 days left", "Today", "2 days overdue". */
export function dueText(days: number): string {
  if (days === 0) return t('Today');
  return days > 0
    ? t('{count, plural, one {# day left} other {# days left}}', { count: days })
    : t('{count, plural, one {# day overdue} other {# days overdue}}', { count: -days });
}

/** The badge of a project; a booked one past its day says so instead. */
export function statusBadge(status: ProjectStatus, scheduledAt?: number): { tone: string; text: string } {
  const days = status === 'booked' && scheduledAt ? daysUntil(scheduledAt) : 0;
  if (days < 0) return { tone: 'vn-badge--danger', text: dueText(days) };
  return { tone: status === 'quote' ? '' : status === 'booked' ? 'vn-badge--brand' : status === 'doing' ? 'vn-badge--warn' : 'vn-badge--ok', text: statusName(status) };
}

/** errorText, keeping the core's own reason where the records give one. */
export function siteErrorText(e: unknown): string {
  const said: Record<string, () => string> = {
    'A customer needs a name': () => t('A customer needs a name'),
    'A project needs a name': () => t('A project needs a name'),
    'The customer still has projects': () => t('The customer still has projects'),
    'Type the password again: the address or user name changed': () => t('Type the password again: the address or user name changed'),
    'This device is not in the site book': () => t('This device is not in the site book'),
    'Save the password of this device first': () => t('Save the password of this device first'),
    'This kind of device cannot be added to this computer': () => t('This kind of device cannot be added to this computer'),
  };
  return said[RpcError.from(e).message]?.() ?? errorText(e);
}
