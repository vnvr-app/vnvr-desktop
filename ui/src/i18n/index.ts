// VNVR translation runtime. No dependencies.
//
// The interface is written in English and the English sentence is the key:
//   t("Add device")
//   t("Viewing {count} cameras", { count })
//   t("{count, plural, one {# camera} other {# cameras}}", { count })
//   t("Record", { context: "verb" })            // stored as "Record|verb"
//
// Catalogs are flat JSON files ({ "English key": "Translation" }) loaded at
// runtime, so adding or fixing a language never needs a rebuild. A missing
// translation falls back to the English key.

export type Vars = Record<string, string | number | undefined> & { context?: string };
export type Catalog = Record<string, string>;
/** Returns a catalog, or null when this source has nothing for the language. */
export type CatalogSource = (locale: string) => Promise<Catalog | null>;

const CONTEXT_SEP = '|';

let locale = 'en';
let catalog: Catalog = {};
const listeners = new Set<() => void>();

/** Keys looked up while the active language had no translation. Dev tooling reads this. */
export const missingKeys = new Set<string>();

export function getLocale(): string {
  return locale;
}

/**
 * Switch language. Sources are merged in order, later ones winning: pass the
 * bundled catalog first and the user's data folder last, so a dropped-in
 * community translation overrides the shipped one.
 */
export async function setLocale(code: string, sources: CatalogSource[] = [bundledSource()]): Promise<void> {
  const merged: Catalog = {};
  if (code !== 'en') {
    for (const load of sources) {
      try {
        const c = await load(code);
        if (c) Object.assign(merged, c);
      } catch {
        // A broken or missing file must never break the interface: fall back to English.
      }
    }
  }
  locale = code;
  catalog = merged;
  missingKeys.clear();
  (globalThis as { document?: Document }).document?.documentElement?.setAttribute('lang', code);
  listeners.forEach((fn) => fn());
}

/** Re-render hook for whichever UI framework is chosen. Returns an unsubscribe function. */
export function onLocaleChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

/** Loads `locales/<code>.json` shipped with the app. */
export function bundledSource(base = '/locales'): CatalogSource {
  return async (code) => {
    const res = await fetch(`${base}/${encodeURIComponent(code)}.json`);
    return res.ok ? ((await res.json()) as Catalog) : null;
  };
}

/** Translate an English key. */
export function t(key: string, vars?: Vars): string {
  const lookup = vars?.context ? `${key}${CONTEXT_SEP}${vars.context}` : key;
  let msg = catalog[lookup];
  if (!msg) {
    // Missing, or an empty placeholder added by i18n-extract --write.
    if (locale !== 'en') missingKeys.add(lookup);
    msg = key;
  }
  return format(msg, vars, locale);
}

/** Exposed for tests and for tooling that previews translations. */
export function setCatalogForTest(code: string, c: Catalog): void {
  locale = code;
  catalog = c;
  missingKeys.clear();
}

// ---- ICU MessageFormat subset: {name}, {n, plural, ...}, {x, select, ...} ----

export function format(msg: string, vars: Vars | undefined, loc: string): string {
  let out = '';
  let i = 0;
  while (i < msg.length) {
    const ch = msg[i];
    if (ch === '{') {
      const end = matchBrace(msg, i);
      if (end < 0) return out + msg.slice(i); // unbalanced: show the rest as written
      out += formatArg(msg.slice(i + 1, end), vars, loc);
      i = end + 1;
    } else {
      out += ch;
      i++;
    }
  }
  return out;
}

function matchBrace(s: string, start: number): number {
  let depth = 0;
  for (let j = start; j < s.length; j++) {
    if (s[j] === '{') depth++;
    else if (s[j] === '}' && --depth === 0) return j;
  }
  return -1;
}

function formatArg(inner: string, vars: Vars | undefined, loc: string): string {
  const m = /^\s*([\w.]+)\s*(?:,\s*(plural|select)\s*,([\s\S]*))?$/.exec(inner);
  if (!m) return `{${inner}}`;
  const [, name, kind, body] = m;
  const value = vars?.[name];
  if (!kind) return value === undefined ? `{${name}}` : String(value);

  const options = parseOptions(body);
  let chosen: string | undefined;
  if (kind === 'plural') {
    const n = Number(value);
    chosen = options[`=${n}`] ?? options[new Intl.PluralRules(loc).select(n)] ?? options.other;
    if (chosen !== undefined) chosen = chosen.replace(/#/g, new Intl.NumberFormat(loc).format(n));
  } else {
    chosen = options[String(value)] ?? options.other;
  }
  return chosen === undefined ? '' : format(chosen, vars, loc);
}

function parseOptions(body: string): Record<string, string> {
  const opts: Record<string, string> = {};
  let i = 0;
  while (i < body.length) {
    while (i < body.length && /\s/.test(body[i])) i++;
    let sel = '';
    while (i < body.length && !/[\s{]/.test(body[i])) sel += body[i++];
    while (i < body.length && /\s/.test(body[i])) i++;
    if (!sel || body[i] !== '{') break;
    const end = matchBrace(body, i);
    if (end < 0) break;
    opts[sel] = body.slice(i + 1, end);
    i = end + 1;
  }
  return opts;
}
