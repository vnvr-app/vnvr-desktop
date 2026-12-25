// Help menu: where the user guide lives, the keyboard shortcuts the app really
// handles, and the diagnostics a user can copy or attach to a problem report.
// Diagnostics never carry addresses, serial numbers, names or passwords.

import { zoomKey } from './zoom.svelte.ts';
import type { Device, HelloResult, HubClient, HubStatus, RecordingConfig } from '../core/types.ts';

/** The repository; the shell (src-tauri/src/help.rs) opens only pages under it or vnvr.app. */
export const REPO_URL = 'https://github.com/vnvr-app/vnvr-desktop';
/** The user guide, per language. Point this at vnvr.app once the site hosts it. */
export const GUIDE_URL = `${REPO_URL}/tree/main/docs/guide`;
export const ISSUE_URL = `${REPO_URL}/issues/new`;

export function guideUrl(language: string): string {
  return `${GUIDE_URL}/${language === 'vi' ? 'vi' : 'en'}`;
}

/** A new-issue page with the diagnostics filled in; nothing is sent until the user submits it. */
export function issueUrl(title: string, body: string): string {
  return `${ISSUE_URL}?title=${encodeURIComponent(title)}&body=${encodeURIComponent(body)}`;
}

export type Translate = (key: string, vars?: Record<string, string | number>) => string;

export interface Shortcut {
  /** Alternatives; each one is the keys pressed together (["Alt", "1"]). */
  keys: string[][];
  label: string;
}

export interface ShortcutGroup {
  title: string;
  note?: string;
  items: Shortcut[];
}

/**
 * Read from LiveWall.svelte (onKey, startKeyPtz), lib/ptz.ts (vectorForKey),
 * CameraTile.svelte and PlaybackPage.svelte (onBarKey). Change them together.
 */
export function shortcuts(t: Translate): ShortcutGroup[] {
  const k = (...keys: string[][]) => keys;
  const alt = t('Alt', { context: 'key' });
  const shift = t('Shift', { context: 'key' });
  return [
    {
      title: t('Live wall'),
      items: [
        { keys: k([alt, '1 … 4']), label: t('Grid of 1, 4, 9 or 16 cameras') },
        { keys: k(['1 … 9']), label: t('Select a tile on this page') },
        { keys: k([t('Enter', { context: 'key' })]), label: t('Show the selected camera alone, or go back to the grid') },
        { keys: k(['F']), label: t('Full screen for the selected camera') },
        { keys: k([t('Esc', { context: 'key' })]), label: t('Leave full screen, then single view, then clear the selection') },
        { keys: k([t('Page Down', { context: 'key' })], ['→']), label: t('Next page') },
        { keys: k([t('Page Up', { context: 'key' })], ['←']), label: t('Previous page') },
      ],
    },
    {
      title: t('Zoom into the picture'),
      note: t('With one camera alone, in playback and in event videos. In the grid, hold {key} as well. Zooming enlarges the picture on this computer; the camera does not move.', { key: zoomKey }),
      items: [
        { keys: k([t('Scroll')]), label: t('Zoom in and out at the pointer') },
        { keys: k([t('Drag')]), label: t('Move the zoomed picture') },
      ],
    },
    {
      title: t('Pan, tilt and zoom'),
      note: t('When the selected camera can move: the arrow keys move it instead of turning the page. Hold the key; the camera stops when you let go.'),
      items: [
        { keys: k(['↑'], ['↓'], ['←'], ['→']), label: t('Pan and tilt') },
        { keys: k(['+'], ['−']), label: t('Zoom in and out') },
      ],
    },
    {
      title: t('Mouse on the live wall'),
      items: [
        { keys: k([t('Double-click', { context: 'key' })]), label: t('Show a camera alone, or go back to the grid') },
        { keys: k([t('Right-click', { context: 'key' })]), label: t('Switch between stretched and the original aspect ratio') },
        { keys: k([t('Drag', { context: 'key' })]), label: t('Put a camera from the device list on a tile') },
      ],
    },
    {
      title: t('Playback timeline'),
      note: t('Click the timeline first.'),
      items: [
        { keys: k([t('Space', { context: 'key' })]), label: t('Pause or play') },
        { keys: k(['←'], ['→']), label: t('Back or forward 1 minute') },
        { keys: k([shift, '←'], [shift, '→']), label: t('Back or forward 1 hour') },
        { keys: k(['+'], ['−']), label: t('Zoom the timeline in and out') },
      ],
    },
  ];
}

export interface DiagnosticsInput {
  appVersion: string;
  hello: HelloResult | null;
  platform: string;
  language: string;
  devices: Device[];
  hub: HubStatus | null;
  hubClients: HubClient[] | null;
  recording: RecordingConfig | null;
  coreError: string | null;
  mock: boolean;
}

function count<T>(list: T[], key: (x: T) => string): string {
  const m = new Map<string, number>();
  for (const x of list) m.set(key(x), (m.get(key(x)) ?? 0) + 1);
  return [...m].sort(([a], [b]) => a.localeCompare(b)).map(([k, n]) => `${k} ${n}`).join(', ') || '0';
}

/**
 * Plain-text diagnostics, in English so anyone can read the report. Only
 * versions, counts and modes: no host, serial, name, URL, path or password.
 */
export function diagnostics(d: DiagnosticsInput): string {
  const own = d.devices.filter((x) => !x.remote);
  const channels = d.devices.reduce((n, x) => n + x.channels.length, 0);
  const online = d.devices.reduce((n, x) => n + x.channels.filter((c) => c.online).length, 0);
  const lines = [
    `VNVR ${d.appVersion}${d.mock ? ' (demo data)' : ''}`,
    `Service: ${d.hello ? `${d.hello.coreVersion} (protocol ${d.hello.proto})` : 'not answering'}`,
    `OS: ${d.platform}`,
    `Language: ${d.language}`,
    `Devices: ${own.length} (${count(own, (x) => x.info.vendor)})`,
    `Connected through: ${count(own, (x) => (x.link ? 'vendor cloud' : 'network'))}`,
    `Channels: ${channels}, online ${online}`,
    `This computer: ${d.hub?.role ?? d.hello?.role ?? 'unknown'}`,
  ];
  if (d.hub) {
    lines.push(`Relay: ${d.hub.relay.mode}, ${d.hub.relayState}`);
    if (d.hub.role === 'hub' && d.hubClients) lines.push(`Paired devices: ${d.hubClients.length} (${count(d.hubClients, (c) => c.role)})`);
    if (d.hub.remote) lines.push(`Connected Hub: ${d.hub.remote.state}, role ${d.hub.remote.role}${d.hub.remote.path ? `, path ${d.hub.remote.path}` : ''}`);
    const remoteDevices = d.devices.length - own.length;
    if (remoteDevices) lines.push(`Devices through the Hub: ${remoteDevices}`);
  }
  if (d.recording) lines.push(`Recording here: ${d.recording.enabled ? 'on' : 'off'}${d.recording.paused ? ', paused (disk)' : ''}`);
  if (d.coreError) lines.push('Service error: yes');
  return lines.join('\n');
}
