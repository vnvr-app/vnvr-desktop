// App updates. The Rust shell checks the signed manifest,
// downloads and verifies the package, stops the core and installs
// (ui/src-tauri/src/updates.rs); this module holds the state the Settings
// section and the update dialog show.

import { invoke } from '@tauri-apps/api/core';
import { listen } from '@tauri-apps/api/event';
import { getVersion } from '@tauri-apps/api/app';
import { isTauri } from '../core/tauri.ts';
import { t } from './i18n.svelte.ts';
import { toast } from './toast.svelte.ts';

export interface UpdateInfo {
  version: string;
  currentVersion: string;
  notes: string | null;
  date: string | null;
  /** The user went back from this version: automatic checks skip it. */
  skipped: boolean;
  /** Present when this version may no longer be used: why, per language. */
  required?: { en?: string; vi?: string };
}

export interface AfterUpdate {
  state: 'none' | 'checking' | 'ok' | 'failed' | 'notInstalled' | 'rolledBack';
  from: string;
  to: string;
  coreVersion: string | null;
  reason: string | null;
  /** Version kept before the last update (macOS): going back is possible. */
  previous: string | null;
}

export const AUTO_CHECK_KEY = 'vnvr.updates.autoCheck';
/** Where to download a version by hand (Windows has no in-app rollback). */
export const RELEASES_URL = 'https://github.com/vnvr-app/vnvr-desktop/releases';

/** Between quiet checks while the app stays open (the first is at start-up). */
export const RECHECK_MS = 6 * 60 * 60 * 1000;

/** "v0.1.0" for the top bar; "" when the version is unknown. */
export function versionLabel(version: string): string {
  return version ? `v${version.replace(/^v/, '')}` : '';
}

/** Release notes as plain text: the Markdown marks (bold, headings, rules) go. */
export function plainNotes(notes: string): string {
  return notes
    .replace(/\r\n/g, '\n')
    .replace(/\*\*(.+?)\*\*/g, '$1')
    .replace(/^#{1,6}\s+/gm, '')
    .replace(/^\s*(-{3,}|\*{3,})\s*$/gm, '')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

/** On unless the user turned it off. */
export function readAutoCheck(storage: Pick<Storage, 'getItem'> | undefined = globalThis.localStorage): boolean {
  return storage?.getItem(AUTO_CHECK_KEY) !== 'false';
}

/**
 * What a finished check does on screen. A required update is shown however it
 * was found; an automatic check the user turned off shows nothing else.
 */
export function onFound(found: UpdateInfo | null, o: { auto: boolean; background: boolean; autoCheck: boolean }): { show: boolean; dialog: boolean } {
  if (!found) return { show: false, dialog: false };
  if (found.required) return { show: true, dialog: true };
  if (o.auto && !o.autoCheck) return { show: false, dialog: false };
  return { show: true, dialog: !o.background && !(o.auto && found.skipped) };
}

/** Sentences the shell sends, in the interface's wording; others are shown as they are. */
export function shellText(message: string): string {
  switch (message) {
    case 'The VNVR service did not start after the update.':
      return t('The VNVR service did not start after the update.');
    case 'The VNVR service is still running the previous version.':
      return t('The VNVR service is still running the previous version.');
    case 'The update was not installed.':
      return t('The update was not installed.');
    case 'There is no previous version to go back to.':
      return t('There is no previous version to go back to.');
    case 'Check for updates first.':
      return t('Check for updates first.');
    case 'Cannot find the VNVR data folder.':
      return t('Cannot find the VNVR data folder.');
    case 'Could not stop the VNVR service for the update.':
      return t('Could not stop the VNVR service for the update.');
    case 'Another program is using the socket of the VNVR service.':
      return t('Another program is using the socket of the VNVR service.');
    case 'Going back is only possible on macOS. Install the previous version from the release page.':
      return t('Going back is only possible on macOS. Install the previous version from the release page.');
    default:
      return message;
  }
}

/** Download progress as a whole percentage, or null when the size is unknown. */
export function percent(p: { downloaded: number; total: number | null } | null): number | null {
  if (!p || !p.total) return null;
  return Math.min(100, Math.floor((p.downloaded / p.total) * 100));
}

class Updates {
  /** False in the browser (development, demo): nothing to update. */
  supported = isTauri();
  appVersion = $state(typeof __VNVR_VERSION__ === 'string' ? __VNVR_VERSION__ : '');
  autoCheck = $state(readAutoCheck());

  checking = $state(false);
  /** Result of the last check: null before any, or when up to date. */
  available = $state<UpdateInfo | null>(null);
  upToDate = $state(false);
  checkedAt = $state<Date | null>(null);
  error = $state('');

  dialogOpen = $state(false);
  installing = $state(false);
  progress = $state<{ downloaded: number; total: number | null } | null>(null);
  installError = $state('');

  after = $state<AfterUpdate | null>(null);
  rollingBack = $state(false);

  async init(): Promise<void> {
    if (!this.supported) return;
    this.appVersion = await getVersion().catch(() => '');
    void listen<{ downloaded: number; total: number | null }>('update://progress', (e) => (this.progress = e.payload));
    void listen<AfterUpdate>('update://after', (e) => this.setAfter(e.payload));
    this.setAfter(await invoke<AfterUpdate>('update_after').catch(() => null));
    // Checked even with automatic checks off: a required update must be known.
    void this.check(true);
    // A long-running app (a monitoring wall) learns of a new version too: the
    // top bar shows it, no dialog opens.
    setInterval(() => {
      if (!this.available?.required && (!this.autoCheck || !this.available)) void this.check(true, true);
    }, RECHECK_MS);
  }

  private setAfter(a: AfterUpdate | null): void {
    const was = this.after?.state;
    this.after = a;
    if (a?.state === 'ok' && was !== 'ok') toast(t('VNVR is now version {version}.', { version: a.to }));
    if (a?.state === 'rolledBack' && was !== 'rolledBack') toast(t('VNVR went back to version {version}.', { version: a.to }));
    if (a?.state === 'notInstalled' && was !== 'notInstalled') toast(t('The update to version {version} was not installed.', { version: a.to }), { kind: 'danger', ms: 10000 });
  }

  setAutoCheck(on: boolean): void {
    this.autoCheck = on;
    globalThis.localStorage?.setItem(AUTO_CHECK_KEY, String(on));
  }

  /** Asks for a newer version. `auto`: an automatic check, which stays quiet
   *  on errors and skips a version the user went back from. `background`: no
   *  dialog either, only the top bar's update button. */
  async check(auto = false, background = false): Promise<void> {
    if (!this.supported || this.checking || this.installing) return;
    this.checking = true;
    this.error = '';
    try {
      const found = await invoke<UpdateInfo | null>('update_check');
      const next = onFound(found, { auto, background, autoCheck: this.autoCheck });
      if (auto && !this.autoCheck && !next.show) return;
      this.checkedAt = new Date();
      this.upToDate = !found;
      this.available = found;
      if (next.dialog) this.dialogOpen = true;
    } catch (e) {
      if (!auto) this.error = String(e);
    } finally {
      this.checking = false;
    }
  }

  /** A newer version the top bar should offer: found, and not one the user went back from. */
  get offered(): UpdateInfo | null {
    return this.available && (!this.available.skipped || this.available.required) ? this.available : null;
  }

  /** Downloads, verifies and installs; the app restarts when it succeeds. */
  async install(): Promise<void> {
    if (!this.available || this.installing) return;
    this.installing = true;
    this.installError = '';
    this.progress = null;
    try {
      await invoke('update_install');
    } catch (e) {
      this.installError = shellText(String(e));
      this.installing = false;
    }
  }

  async rollBack(): Promise<void> {
    if (this.rollingBack) return;
    this.rollingBack = true;
    try {
      await invoke('update_roll_back');
    } catch (e) {
      toast(shellText(String(e)), { kind: 'danger', ms: 10000 });
      this.rollingBack = false;
    }
  }

  /** Opens the release page or the folder with the service log. */
  async open(target: 'releases' | 'logs'): Promise<void> {
    await invoke('update_open', { target }).catch(() => undefined);
  }
}

export const updates = new Updates();
