// Remote access helpers shared by the Settings screens: labels, channel
// choices and the core's remote-access error messages.

import { ErrorCode, type Device, type HubChan, type HubRole, type HubStatus, type RemotePath } from '../core/types.ts';
import { RpcError } from '../core/client.ts';
import { t } from './i18n.svelte.ts';
import { deviceErrorText, isCloudMessage, unavailableText } from './errors.ts';

export const HUB_ROLES: HubRole[] = ['viewer', 'operator', 'owner'];

export function roleLabel(r: HubRole): string {
  return r === 'owner' ? t('Owner') : r === 'operator' ? t('Operator') : t('Viewer');
}

export function roleHelp(r: HubRole): string {
  return r === 'owner'
    ? t('Like an operator, and can remove paired devices and manage the Hub’s cameras from afar.')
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

/** The Hub this computer views, whose devices it may be able to manage. */
export const viewedHub = (hub: HubStatus | null) => (hub?.role === 'client' && hub.remote && hub.remote.state !== 'revoked' ? hub.remote : undefined);

/** Why the devices of the Hub this computer views cannot be managed now, in plain words; '' when they can. */
export function hubManageBlock(hub: HubStatus | null): string {
  const r = viewedHub(hub);
  if (!r || r.state !== 'online') return t('The Hub is not connected. Its devices can be changed once it is online.');
  switch (r.manage) {
    case 'ok':
      return '';
    case 'role':
      return t('Only an Owner of the Hub can change its devices. Your access is {role}. It is set on the Hub, under Paired devices.', { role: roleLabel(r.role) });
    case 'cameras':
      return t('Your access covers only some cameras of the Hub. To change its devices you need all of them. It is set on the Hub, under Paired devices.');
    default:
      return t('The Hub runs an older VNVR that cannot do this from another computer. Update VNVR on the Hub first.');
  }
}

// Answers about the Hub itself (core/internal/hub/client/manage.go), and what
// the Hub says about a change.
const MANAGE_MESSAGES = new Set([
  'The Hub is not connected',
  'Only an owner of the Hub can manage its devices',
  "This computer sees only some of the Hub's cameras, so it cannot manage its devices",
  'The Hub runs an older VNVR that cannot do this. Update VNVR on the Hub',
  'The Hub did not answer in time. Check its devices before trying again',
  'The connection to the Hub was lost. Check its devices before trying again',
  'Enter the password again to change the address',
]);

/** deviceErrorText for a device of the Hub: "this network" and "your list" are the Hub's. */
export function hubDeviceErrorText(e: unknown, rtsp: boolean): string {
  const err = RpcError.from(e);
  if (MANAGE_MESSAGES.has(err.message)) return t(err.message);
  if (err.code === ErrorCode.Unreachable && !isCloudMessage(err.message))
    return t('The Hub cannot connect to the device. Check the address and that the device is on the network of the Hub.');
  if (err.code === ErrorCode.Invalid && err.message === 'Device already added') return t('This device is already on the Hub.');
  if (err.code === ErrorCode.Forbidden) return t('The Hub did not allow this. Your access may have changed.');
  return deviceErrorText(e, rtsp);
}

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
  t('This is not a Cloudflare TURN key ID (32 letters and digits)'), t('This is not a Cloudflare TURN API token'),
  t('Cloudflare did not accept this key. Check the key ID and the API token'),
  t('Cannot reach Cloudflare. Check the internet connection and try again'),
  // RemoteHub.error and relayError from the core.
  t('This computer was removed from the Hub; pair again'), t('Connection to the Hub lost'), t('Remote access is off on the Hub'),
  t('The clocks of the two computers differ by more than 60 seconds'), t('The Hub is offline'),
  t('An answer was not signed by the Hub; the relay may be compromised'), t('Cannot reach the relay'),
  t('Cannot connect to the Hub'), t('The Hub is LAN only and was not found on this network'), t('The Hub is not connected'),
  t('The relay refused this Hub'), t("Another computer is using this Hub's identity"),
  // MANAGE_MESSAGES.
  t('Only an owner of the Hub can manage its devices'),
  t("This computer sees only some of the Hub's cameras, so it cannot manage its devices"),
  t('The Hub runs an older VNVR that cannot do this. Update VNVR on the Hub'),
  t('The Hub did not answer in time. Check its devices before trying again'),
  t('The connection to the Hub was lost. Check its devices before trying again'),
  t('Enter the password again to change the address'),
];
