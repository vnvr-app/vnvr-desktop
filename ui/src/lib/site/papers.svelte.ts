// The installer's own details and signature (UI settings on this computer), the
// papers being written, and getting one onto paper.

import { invoke } from '@tauri-apps/api/core';
import { app } from '../app.svelte.ts';
import { currentLanguage, t } from '../i18n.svelte.ts';
import { toast } from '../toast.svelte.ts';
import { errorText } from '../errors.ts';
import { isTauri } from '../../core/tauri.ts';
import type { PaperText } from '../installer-shared/papers/html.ts';
import type { Signature } from '../installer-shared/papers/model.ts';
import { fillProfile, prefsOf, profileOf, type Profile } from '../installer-shared/papers/profile.ts';
import type { Item } from '../installer-shared/papers/checklist.ts';
import type { Prefs } from '../installer-shared/vault-types.ts';
import { cleanSignature, fitSignature, sealPaper } from './papers.ts';

const KEYS = { name: 'ui.installer.name', phone: 'ui.installer.phone', address: 'ui.installer.address', sign: 'ui.installer.sign' } as const;

class Mine {
  profile = $state<Profile>({ name: '', phone: '', address: '' });
  sign = $state<Signature>([]);

  async load(): Promise<void> {
    const core = app.core;
    if (!core) return;
    const [name, phone, address, sign] = await Promise.all([core.getSetting(KEYS.name), core.getSetting(KEYS.phone), core.getSetting(KEYS.address), core.getSetting(KEYS.sign)]);
    this.profile = { name: name ?? '', phone: phone ?? '', address: address ?? '' };
    try {
      this.sign = cleanSignature(JSON.parse(sign || '[]'));
    } catch {
      this.sign = [];
    }
  }

  private async write(p: Partial<Prefs>): Promise<void> {
    const next = profileOf({ ...p } as Prefs);
    for (const k of ['name', 'phone', 'address'] as const) await app.core!.setSetting(KEYS[k], next[k]);
    this.profile = next;
  }

  saveProfile(p: Profile): Promise<void> {
    return this.write(prefsOf(p));
  }

  /** Keeps the details a paper used that are not set yet; never replaces one. */
  fill(used: Partial<Profile>): Promise<void> {
    return this.write(fillProfile(prefsOf(this.profile) as Prefs, used));
  }

  async saveSign(v: Signature): Promise<void> {
    const fit = fitSignature(v);
    await app.core!.setSetting(KEYS.sign, JSON.stringify(fit));
    this.sign = fit;
  }
}

export const mine = new Mine();

/** A paper open on a project's Documents tab. It lives here so that a look at another tab does not lose it. */
export type Draft = {
  kind: 'quote' | 'acceptance';
  /** Set once saved. */
  docId?: string;
  at: number;
  lines: { name: string; unit?: string; price: number; qty: number }[];
  name: string;
  phone: string;
  address: string;
  note: string;
  /** The acceptance items, and the saved list they came from ('' the built-in one). */
  items: Item[];
  listId: string;
  withPlan: boolean;
  customerSign: Signature;
  /** null: the saved signature stands. */
  installerSign: Signature | null;
  remember: boolean;
  /** The draft as opened or last saved, to tell whether leaving loses anything. */
  clean: string;
};

export const drafts = $state<Record<string, Draft | undefined>>({});

export const builtInItems = () => [
  t('Night vision (infrared)'), t('Views point where agreed'), t('Power is stable'),
  t('Recording to disk'), t('Viewable on the customer’s device'), t('Cabling is tidy'),
];
export const stateOf = ({ clean: _, ...d }: Draft) => JSON.stringify(d);

/** Words the desktop already uses elsewhere with another meaning ("Passed" counts vehicles). */
export const passed = () => t('Passed', { context: 'paper' });
export const totalWord = () => t('Total', { context: 'paper' });
const words: PaperText['t'] = (key, vars) => (key === 'Passed' ? passed() : key === 'Total' ? totalWord() : t(key, vars));

export const paperText = (): PaperText => {
  const locale = currentLanguage();
  return { t: words, locale, date: (ms) => new Date(ms).toLocaleDateString(locale, { day: '2-digit', month: '2-digit', year: 'numeric' }) };
};

/**
 * The app's webview cannot print a page of its own on macOS, so the app saves
 * the paper in the app cache and opens it in the browser, which prints it or saves
 * a PDF. In a plain browser the print dialog opens at once.
 */
export async function printPaper(html: string, name: string): Promise<void> {
  if (isTauri()) {
    const mac = navigator.userAgent.includes('Mac');
    const hint = t('To print or save as PDF, press {keys}.', { keys: mac ? '⌘P' : 'Ctrl+P' });
    try {
      await invoke<string>('paper_open', { name, html: sealPaper(html, hint) });
      toast(t('Opened in your browser. Print it or save it as PDF there. This copy is deleted after a day.'), { ms: 12000 });
    } catch (e) {
      toast(`${t('The paper could not be saved.')} ${errorText(e)}`, { kind: 'danger' });
    }
    return;
  }
  const frame = document.createElement('iframe');
  // No allow-scripts: same origin is only so that this page can call print().
  frame.setAttribute('sandbox', 'allow-same-origin allow-modals');
  frame.style.cssText = 'position:fixed;width:0;height:0;border:0';
  frame.onload = () => {
    frame.contentWindow?.print();
    setTimeout(() => frame.remove(), 60_000);
  };
  frame.srcdoc = sealPaper(html);
  document.body.append(frame);
}
