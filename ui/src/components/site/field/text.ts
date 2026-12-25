// Words shared by the field screens: why a device did not answer, and the
// core's own messages of the site.field.* methods.

import { RpcError } from '../../../core/client.ts';
import { ErrorCode } from '../../../core/types.ts';
import { errorText } from '../../../lib/errors.ts';
import { t } from '../../../lib/i18n.svelte.ts';
import type { Level } from '../../../lib/installer-shared/diag/check.ts';
import type { SiteDevice } from '../../../lib/site/store.svelte.ts';

/** Why a device did not answer, from the core's code. */
export function reason(code?: string): string {
  switch (code) {
    case 'device_auth': return t('Wrong user name or password');
    case 'device_locked': return t('The device locked the account after failed logins');
    case 'unreachable': return t('The device does not answer');
    case 'unsupported': return t('The device does not support this');
    case 'no_password': return t('No password is saved for this device');
    default: return t('The check could not be done');
  }
}

export function failText(e: unknown): string {
  const r = RpcError.from(e);
  switch (r.message) {
    case 'This device is not in the site book': return t('This device is not in the site book');
    case 'Only a device added by address can be changed': return t('Only a device added by address can be changed');
    case 'The address could not be read. Check the internet connection.': return t('The address could not be read. Check the internet connection.');
    case 'The device already has a user with this name.': return t('The device already has a user with this name.');
    case 'Use 1 to 32 letters, digits, dots, dashes or underscores for the user name.': return t('Use 1 to 32 letters, digits, dots, dashes or underscores for the user name.');
  }
  // A check message of the core is a sentence to show as it is.
  if (r.code === ErrorCode.Invalid && r.message.endsWith('.')) return t(r.message, r.data);
  if (r.message === 'Enter the password of this device first (Edit device)') return t(r.message);
  return errorText(r);
}

export const levelBadge = (l: Level) => (l === 'ok' ? 'vn-badge--ok' : l === 'warn' ? 'vn-badge--warn' : 'vn-badge--danger');
export const levelLabel = (l: Level) => (l === 'ok' ? t('Passed') : l === 'warn' ? t('Check this') : t('Failed'));

export const addressOf = (d: SiteDevice) => (d.link === 'p2p' ? `P2P · ${d.serial}` : `${d.host}:${d.port || 80}`);
