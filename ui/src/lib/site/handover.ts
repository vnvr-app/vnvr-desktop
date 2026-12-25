// Handover and backup of the installer's site book (core
// internal/app/site_handover.go): the answers, what the core's refusals mean,
// and the installer's own name and phone on this computer.

import { t } from '../i18n.svelte.ts';
import type { SiteDevice } from './store.svelte.ts';

export interface ReceiveCodeRead {
  name: string;
  fingerprint: string;
  /** Unix seconds. */
  exp: number;
}

export interface BuiltPackage {
  /** The content of the .vnvrh file. */
  packet: string;
  /** Set when the package is small enough for a QR code. */
  qrLink?: string;
  /** The installer's code. */
  fingerprint: string;
}

export interface BackupInfo {
  /** Unix milliseconds. */
  at: number;
  customers: number;
  projects: number;
  devices: number;
  /** The handover codes of the backup's key and of this computer's, "" for none. */
  fingerprint?: string;
  currentFingerprint?: string;
}

/** The largest backup the core takes from the UI (maxSiteUpload). */
export const MAX_BACKUP_BYTES = 11 * 1024 * 1024;
export const MIN_PASSWORD = 8;

/** An address reached only on the same network. */
export function lanOnly(host: string | undefined): boolean {
  const h = (host ?? '').trim().toLowerCase().replace(/^\w+:\/\//, '').replace(/[:/].*$/, '');
  return /^(10\.|192\.168\.|169\.254\.|127\.|172\.(1[6-9]|2\d|3[01])\.)/.test(h) || h.endsWith('.local');
}

export function whereText(d: SiteDevice): string {
  if (d.link === 'p2p') return d.serial ?? '';
  return d.port && d.port !== 80 ? `${d.host}:${d.port}` : (d.host ?? '');
}

/** The core's English message as a sentence in the person's language. */
export function handoverError(e: unknown): string {
  const msg = (e instanceof Error ? e.message : String(e)).replace(/^Invalid: /, '');
  const known: Record<string, string> = {
    'This is not a VNVR receive code': t('This is not a VNVR receive code'),
    'This code or package is from a newer VNVR. Update the app.': t('This code or package is from a newer VNVR. Update the app.'),
    'The receive code has expired': t('The receive code has expired'),
    'The handover package is damaged or not a handover package': t('The handover package is damaged or not a handover package'),
    'Too much to hand over at once. Choose fewer projects or devices.': t('Too much to hand over at once. Choose fewer projects or devices.'),
    "Confirm the receiving device's code first": t("Confirm the receiving device's code first"),
    'The package was not made': t('The package was not made'),
    'Choose a project': t('Choose a project'),
    'Nothing to hand over in this project': t('Nothing to hand over in this project'),
    'A device has an address, serial number or login that cannot be handed over': t('A device has an address, serial number or login that cannot be handed over'),
    'A chosen device is not in the chosen projects': t('A chosen device is not in the chosen projects'),
    'No package was made for this project': t('No package was made for this project'),
    'Could not reach the receiving computer on this network': t('Could not reach the receiving computer on this network'),
    'The receiving computer already has a package waiting to be confirmed': t('The receiving computer already has a package waiting to be confirmed'),
    'Use a password of at least 8 characters': t('Use a password of at least 8 characters'),
    'Choose a password that is harder to guess': t('Choose a password that is harder to guess'),
    'Wrong password for this backup': t('Wrong password for this backup'),
    'This file is not a VNVR installer backup, or it is damaged': t('This file is not a VNVR installer backup, or it is damaged'),
    'This backup is from a newer VNVR. Update the app.': t('This backup is from a newer VNVR. Update the app.'),
    'This backup is too large to open here': t('This backup is too large to open here'),
    'Could not save the file': t('Could not save the file'),
    'Could not read the installer data. Nothing was changed.': t('Could not read the installer data. Nothing was changed.'),
    'Could not save the installer data. Nothing was changed.': t('Could not save the installer data. Nothing was changed.'),
  };
  return known[msg] ?? t('Some of this information cannot be used. Check it and try again.');
}
