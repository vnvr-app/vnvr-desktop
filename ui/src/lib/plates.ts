// Licence plates in the UI:
// normalising what the user types, and putting a match into words: "Sai 1
// ký tự (1≠3)", "Nhầm nhẹ 1↔7". The matching itself is the core's
// (core/internal/ai/plate); a copy lives here for the mock core.

import { t } from './i18n.svelte.ts';
import type { PlateConfidence, PlateEdit, PlateHit, PlateMatch, PlateMode } from '../core/index.ts';

/** Upper case, A–Z and 0–9 only, Đ → D: "27h-2222" → "27H2222". */
export function normalizePlate(s: string): string {
  return s
    .toUpperCase()
    .replace(/Đ/g, 'D')
    .replace(/[^A-Z0-9]/g, '');
}

/** Like normalizePlate, keeping the pattern's ? and *. */
export function normalizePattern(s: string): string {
  return s
    .toUpperCase()
    .replace(/Đ/g, 'D')
    .replace(/[^A-Z0-9?*]/g, '');
}

const VALID = /^[0-9]{2}[A-Z][A-Z0-9]?[0-9]{4,5}$/;

/** As printed: "30E-235.10", "27H-2222", "51LD-123.45", "59X1-234.56". */
export function displayPlate(s: string, motorbike = false): string {
  if (s.length < 7 || s.length > 9 || !VALID.test(s)) return s;
  if (s.length === 9) return `${s.slice(0, 4)}-${s.slice(4, 7)}.${s.slice(7)}`;
  if (s.length === 8) return motorbike ? `${s.slice(0, 4)}-${s.slice(4)}` : `${s.slice(0, 3)}-${s.slice(3, 6)}.${s.slice(6)}`;
  return `${s.slice(0, 3)}-${s.slice(3)}`;
}

/** Whether the query is long enough to search. */
export function canSearch(text: string, mode: PlateMode): boolean {
  if (mode === 'all') return true;
  return mode === 'pattern' ? normalizePattern(text).replace(/[?*]/g, '').length >= 2 : normalizePlate(text).length >= 2;
}

/** "Sai 1 ký tự (1≠3)", "Nhầm nhẹ 1↔7", "Thiếu 5", "Thừa 5"; several joined. Empty for an exact match. */
export function explainMatch(m: PlateMatch, motorbike = false): string {
  const alt = m.alt ? displayPlate(m.alt, motorbike) : '';
  if (m.mode === 'prefix') return t('Starts with what you typed');
  if (m.mode === 'pattern') return t('Fits the pattern');
  if (m.mode === 'all') return '';
  const edits = m.edits ?? [];
  if (!edits.length) return alt ? t('Exact match of another read: {plate}', { plate: alt }) : t('Exact match');
  const other = edits.filter((e) => e.kind === 'other');
  const parts: string[] = [];
  if (other.length) parts.push(t('{count, plural, one {Off by # character} other {Off by # characters}} ({list})', { count: other.length, list: other.map((e) => `${e.want}≠${e.got}`).join(', ') }));
  for (const e of edits) {
    if (e.kind === 'confusable') parts.push(t('Look-alike {want}↔{got}', { want: e.want ?? '', got: e.got ?? '' }));
    else if (e.kind === 'delete') parts.push(t('Missing {c}', { c: e.want ?? '' }));
    else if (e.kind === 'insert') parts.push(t('Extra {c}', { c: e.got ?? '' }));
  }
  const s = parts.join(' · ');
  return alt ? t('{what}, in another read: {plate}', { what: s, plate: alt }) : s;
}

/** Positions of the plate (in its normalised text) the edits touch, to underline them. */
export function editedPositions(m: PlateMatch): Set<number> {
  const out = new Set<number>();
  for (const e of m.edits ?? []) if (e.kind !== 'delete') out.add(e.pos);
  return out;
}

export function confidenceLabel(c: PlateConfidence): string {
  switch (c) {
    case 'high':
      return t('High confidence');
    case 'medium':
      return t('Medium confidence');
    case 'low':
      return t('Low confidence');
    default:
      return t('Needs checking');
  }
}

// ---- Matching (a copy of core/internal/ai/plate/fuzzy.go for the mock) ----

const GROUPS = ['0DQOU', '17IT', '2Z', '5S', '6G', '8B3', '4A'];
export function confusable(a: string, b: string): boolean {
  return a !== b && GROUPS.some((g) => g.includes(a) && g.includes(b));
}
const CONF = 0.3;
const OTHER = 1;
const INDEL = 0.8;

/** Weighted edit distance from want (query) to got (plate), with the edits. */
export function plateDistance(want: string, got: string): { distance: number; edits: PlateEdit[] } {
  const n = want.length;
  const m = got.length;
  const sub = (a: string, b: string) => (a === b ? 0 : confusable(a, b) ? CONF : OTHER);
  const d: number[][] = Array.from({ length: n + 1 }, (_, i) => Array.from({ length: m + 1 }, (_, j) => (i === 0 ? j * INDEL : j === 0 ? i * INDEL : 0)));
  for (let i = 1; i <= n; i++) for (let j = 1; j <= m; j++) d[i][j] = Math.min(d[i - 1][j - 1] + sub(want[i - 1], got[j - 1]), d[i - 1][j] + INDEL, d[i][j - 1] + INDEL);
  const edits: PlateEdit[] = [];
  let i = n;
  let j = m;
  const eq = (a: number, b: number) => Math.abs(a - b) < 1e-9;
  while (i > 0 || j > 0) {
    if (i > 0 && j > 0 && eq(d[i][j], d[i - 1][j - 1] + sub(want[i - 1], got[j - 1]))) {
      if (want[i - 1] !== got[j - 1]) edits.push({ pos: i - 1, want: want[i - 1], got: got[j - 1], kind: confusable(want[i - 1], got[j - 1]) ? 'confusable' : 'other' });
      i--;
      j--;
    } else if (i > 0 && eq(d[i][j], d[i - 1][j] + INDEL)) {
      edits.push({ pos: i - 1, want: want[i - 1], kind: 'delete' });
      i--;
    } else {
      edits.push({ pos: i, got: got[j - 1], kind: 'insert' });
      j--;
    }
  }
  return { distance: Math.round(d[n][m] * 100) / 100, edits: edits.reverse() };
}

function glob(p: string, s: string): boolean {
  const re = new RegExp('^' + p.replace(/\?/g, '.').replace(/\*/g, '.*') + '$');
  return re.test(s);
}

/** Matches one plate text against a query (already normalised). */
export function matchPlate(text: string, q: string, mode: PlateMode, maxDistance = 1): PlateMatch | null {
  if (!text) return null;
  if (mode === 'exact') return text === q ? { mode, distance: 0 } : null;
  if (mode === 'prefix') return text.startsWith(q) ? { mode, distance: 0 } : null;
  if (mode === 'pattern') return glob(q, text) ? { mode, distance: 0 } : null;
  if (mode === 'all') return { mode, distance: 0 };
  if (text === q) return { mode: 'exact', distance: 0 };
  if (Math.abs(text.length - q.length) * INDEL > maxDistance) return null;
  const { distance, edits } = plateDistance(q, text);
  return distance <= maxDistance + 1e-9 ? { mode: 'fuzzy', distance, edits } : null;
}

/** The best match of a hit: its plate, then its other reads. */
export function matchHit(h: Pick<PlateHit, 'plate' | 'alts'>, q: string, mode: PlateMode, maxDistance = 1): PlateMatch | null {
  let best = matchPlate(h.plate, q, mode, maxDistance);
  for (const a of h.alts ?? []) {
    const m = matchPlate(a.text, q, mode, maxDistance);
    if (m && (!best || m.distance < best.distance)) best = { ...m, alt: a.text };
  }
  return best;
}

/** A plate class's name: presets are English the UI translates, custom names are shown as typed. */
export function plateClassName(name: string): string {
  switch (name) {
    case 'Military':
      return t('Military', { context: 'plate class' });
    case 'State':
      return t('State', { context: 'plate class' });
    case 'Private':
      return t('Private', { context: 'plate class' });
    case 'Commercial service':
      return t('Commercial service', { context: 'plate class' });
  }
  return name;
}

/** A plate background colour's name. */
export function plateColorLabel(c: string | undefined): string {
  switch (c) {
    case 'white':
      return t('White plate');
    case 'yellow':
      return t('Yellow plate');
    case 'blue':
      return t('Blue plate');
    case 'red':
      return t('Red plate');
    case 'green':
      return t('Green plate');
    case 'black':
      return t('Black plate');
  }
  return t('Plate colour unknown');
}

/** A country preset's name. */
export function presetName(name: string): string {
  return name === 'Vietnam' ? t('Vietnam') : name;
}
