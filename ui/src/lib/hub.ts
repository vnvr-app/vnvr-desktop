// Remote access helpers shared by the Settings screens: labels, channel
// choices and the core's remote-access error messages.

import { ErrorCode, type Device, type HubChan, type HubRole, type RemotePath } from '../core/types.ts';
import { RpcError } from '../core/client.ts';
import { t } from './i18n.svelte.ts';
import { unavailableText } from './errors.ts';

export const HUB_ROLES: HubRole[] = ['viewer', 'operator', 'owner'];

export function roleLabel(r: HubRole): string {
  return r === 'owner' ? t('Owner') : r === 'operator' ? t('Operator') : t('Viewer');
}

export function roleHelp(r: HubRole): string {
  return r === 'owner'
    ? t('Like an operator, and can remove other paired devices from afar.')
    : r === 'operator'
      ? t('Live view, playback, events, PTZ and talking through cameras.')
      : t('Live view and events only.');
}

export function pathLabel(p: RemotePath | undefined): string {
  switch (p) {
    case 'lan':
      return t('Same network');
    case 'p2p':
      return t('Direct');
    case 'relay':
      return t('Through the relay');
    default:
      return '';
  }
}

/** Channels as "deviceId:channel" keys, for checkbox state. */
export const chanKey = (c: HubChan) => `${c.deviceId}:${c.channel}`;

export function parseChanKey(k: string): HubChan {
  const i = k.lastIndexOf(':');
  return { deviceId: k.slice(0, i), channel: Number(k.slice(i + 1)) };
}

/** "All cameras" or how many; channels of removed devices are not counted. */
export function channelsText(chans: HubChan[] | undefined, devices: Device[]): string {
  if (!chans?.length) return t('All cameras');
  const known = chans.filter((c) => devices.some((d) => d.id === c.deviceId && d.channels.some((x) => x.index === c.channel)));
  return t('{count, plural, one {# camera} other {# cameras}}', { count: known.length });
}

/** Only this computer's own devices can be shared. */
export const shareable = (devices: Device[]) => devices.filter((d) => !d.remote);

/** Seconds left until an ISO time, never negative. */
export function secondsLeft(iso: string, now = Date.now()): number {
  return Math.max(0, Math.round((Date.parse(iso) - now) / 1000));
}

export function mmss(s: number): string {
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

/** Relay address check, the same rule as the core: wss://, or ws:// to this computer. */
export function validRelayUrl(u: string): boolean {
  const v = u.trim();
  return /^wss:\/\/[^\s/]+/.test(v) || /^ws:\/\/(localhost|127\.0\.0\.1|\[::1\])(:\d+)?(\/\S*)?$/.test(v);
}

/**
 * Remote access answers carry specific English messages (core/internal/hub);
 * they are clearer than the generic text per code, so show them translated.
 */
export function hubErrorText(e: unknown): string {
  const err = RpcError.from(e);
  if (err.code === ErrorCode.CoreUnavailable) return unavailableText(err);
  return t(err.message);
}

// The messages above, listed so the catalogs carry them (never pass a variable to t() elsewhere).
export const hubMessages = () => [
  t('Relay address must start with wss://'), t('Invalid parameters'), t('Invalid name'), t('Session not found'),
  t('That is VNVR Cloud\'s relay. Choose VNVR Cloud and sign in'), t('Pair with a Hub first'), t('Not supported by this device'), t('This computer is not a Hub'),
  t('Cannot reach VNVR Cloud. Check the internet connection and try again'),
  t('This computer is not connected to a local network'), t('No device is waiting'), t('Device not found'),
  t('This is not a valid pairing link'), t('This pairing link needs a newer VNVR'), t('This is the link of this computer'),
  t('The pairing link is wrong, used or expired'), t('Pairing was rejected on the Hub'),
  t('Pairing was not confirmed on the Hub in time'), t('Another device is pairing with the Hub'),
  t("The Hub's key does not match the link"), t('Cannot reach the Hub on the local network'),
  // RemoteHub.error and relayError from the core.
  t('This computer was removed from the Hub; pair again'), t('Connection to the Hub lost'), t('Remote access is off on the Hub'),
  t('The clocks of the two computers differ by more than 60 seconds'), t('The Hub is offline'),
  t('An answer was not signed by the Hub; the relay may be compromised'), t('Cannot reach the relay'),
  t('Cannot connect to the Hub'), t('The Hub is LAN only and was not found on this network'), t('The Hub is not connected'),
  t('The relay refused this Hub'), t("Another computer is using this Hub's identity"),
];
