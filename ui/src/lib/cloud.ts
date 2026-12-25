// VNVR Cloud card helpers (docs/reference/relay-licence.md): plan names, the
// usage bar and the core's licence messages.

import type { CloudUsage, HubCloud, LicenceStatus } from '../core/types.ts';
import { t } from './i18n.svelte.ts';

/** "3.4 GB", "850 MB", "120 GB": decimal units, as the caps are sold. */
export function bytesText(n: number): string {
  if (n >= 100e9) return `${Math.round(n / 1e9)} GB`;
  if (n >= 1e9) return `${(Math.floor(n / 1e8) / 10).toFixed(1)} GB`;
  if (n >= 1e6) return `${Math.round(n / 1e6)} MB`;
  return `${Math.max(0, Math.round(n / 1e3))} kB`;
}

/** Share of the monthly cap used, 0..1, or null when there is no cap. */
export function usedShare(u: CloudUsage | undefined): number | null {
  if (!u || !u.metered || u.turnBytesCap <= 0) return null;
  return Math.min(1, Math.max(0, u.turnBytesUsed / u.turnBytesCap));
}

/** Whether HD remote viewing through the relay is used up until the reset:
 *  devices that need the relay then cannot watch (Starter) or watch at
 *  standard quality (paid). */
export function quotaReached(c: HubCloud | null | undefined): boolean {
  const share = usedShare(c?.usage);
  return share !== null && share >= 1;
}

/** What the card calls the plan. */
export function planLabel(c: HubCloud): string {
  if (c.relayMode === 'lan') return t('LAN only');
  if (c.relayMode === 'self') return t('Self-hosted relay: unlimited');
  switch (c.plan) {
    case 'cloud':
      return t('VNVR Cloud');
    case 'free':
      return t('Starter');
    case 'unlimited':
      return t('Unlimited');
    default:
      return '';
  }
}

export function licenceStatusText(s: LicenceStatus): string {
  switch (s) {
    case 'ok':
      return t('Active');
    case 'pending':
      return t('Checking with the relay…');
    case 'expired':
      return t('Expired');
    case 'wrong_hub':
      return t('For another Hub');
    case 'revoked':
      return t('Revoked');
    case 'unsupported':
      return t('This relay does not use licences');
    default:
      return t('Not accepted by the relay');
  }
}

// Core messages of hub.cloud.licence, listed so the catalogs carry them.
export const cloudMessages = () => [
  t('This is not a VNVR Cloud licence key'), t('Make this computer a Hub first'),
  t('This licence key is for another Hub'), t('This licence key has expired'),
];
