// The site book as the core holds it (site.* methods, internal/app/site.go).
// Every screen of the installer pages reads it here. Passwords never arrive:
// a device has hasPassword, and saving without one keeps the stored password.

import { app } from '../app.svelte.ts';
import type { Device, Snapshot } from '../installer-shared/records/types.ts';

export type SiteDevice = Omit<Device, 'password'> & { hasPassword: boolean };
export type SiteSnapshot = Omit<Snapshot, 'devices'> & { devices: SiteDevice[] };

const NONE: SiteSnapshot = { customers: [], projects: [], devices: [], activeProjectId: null, prices: [], models: [], checklists: [] };

class SiteStore {
  data = $state<SiteSnapshot>(NONE);
  loaded = $state(false);
  /** Why the book could not be read; an English key. */
  error = $state('');

  async load(): Promise<void> {
    if (!app.core) return;
    try {
      this.data = await app.core.site<SiteSnapshot>('store.snapshot');
      this.loaded = true;
      this.error = '';
    } catch (e) {
      this.error = e instanceof Error ? e.message : String(e);
    }
  }

  /** Runs a site.* method and reads the book again. Throws on refusal. */
  async call<T = unknown>(method: string, params: object = {}): Promise<T> {
    const r = await app.core!.site<T>(method, params);
    await this.load();
    return r;
  }
}

export const site = new SiteStore();
