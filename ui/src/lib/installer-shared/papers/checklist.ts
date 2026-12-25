// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// The items of an acceptance record: the built-in ones, or a list the installer saved.
// Pure: runs under `node --test`.

import type { Checklist } from '../records/types.ts';

export type Item = { label: string; ok: boolean };
/** What a record shows: the saved list it came from ('' the built-in one) and its items. */
export type Sheet = { listId: string; items: Item[] };

export const MAX_ITEMS = 50;

export const unticked = (labels: string[]): Item[] => labels.map((label) => ({ label, ok: false }));

/** A new record starts from the list saved last, or from the built-in one. */
export function startSheet(lists: Checklist[], builtIn: string[]): Sheet {
  const last = lists[lists.length - 1];
  return { listId: last?.id ?? '', items: unticked(last?.items ?? builtIn) };
}

/** The items with `label` added, or written at `at`; null when blank, there already, or too many. */
export function withItem(items: Item[], label: string, at?: number): Item[] | null {
  const l = label.trim();
  if (!l || items.some((x, i) => i !== at && x.label === l)) return null;
  if (at === undefined) return items.length < MAX_ITEMS ? [...items, { label: l, ok: false }] : null;
  return items.map((x, i) => (i === at ? { ...x, label: l } : x));
}

/** Whether the record's items differ from the list they came from. */
export const changedFrom = (items: Item[], labels: string[]) => items.length !== labels.length || items.some((x, i) => x.label !== labels[i]);
