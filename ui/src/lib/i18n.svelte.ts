// Reactive wrapper around the i18n runtime: reading `t()` inside markup
// subscribes to the active language, so switching re-renders the text
// without remounting components (and without restarting video).

import { t as translate, onLocaleChange, setLocale, bundledSource, getLocale, type Vars } from '../i18n/index.ts';
import { userCatalog } from '../core/tauri.ts';

let version = $state(0);
onLocaleChange(() => version++);

export function t(key: string, vars?: Vars): string {
  void version;
  return translate(key, vars);
}

/** Languages offered in Settings, each named in its own language. */
export const LANGUAGES = [
  { code: 'en', name: 'English' },
  { code: 'vi', name: 'Tiếng Việt' },
] as const;

export function isLanguage(code: string | null | undefined): code is string {
  return LANGUAGES.some((l) => l.code === code);
}

// The web interface's sign-in page has no settings yet: the choice made there
// is kept in the browser.
const CHOSEN = 'vnvr.language';

export function chooseLanguage(code: string): Promise<void> {
  try {
    localStorage.setItem(CHOSEN, code);
  } catch {
    // Storage disabled: the browser's language next time.
  }
  return loadLanguage(code);
}

/** The language chosen on the sign-in page, else the OS language if we have it, else English. */
export function systemLanguage(): string {
  try {
    const chosen = localStorage.getItem(CHOSEN);
    if (isLanguage(chosen)) return chosen;
  } catch {
    // Storage disabled.
  }
  const nav = typeof navigator === 'undefined' ? 'en' : navigator.language;
  const base = nav.toLowerCase().split('-')[0];
  return isLanguage(base) ? base : 'en';
}

/** Bundled catalog first, then a translation dropped into the user's data folder. */
export function loadLanguage(code: string): Promise<void> {
  return setLocale(code, [bundledSource(), userCatalog]);
}

export function currentLanguage(): string {
  void version;
  return getLocale();
}
