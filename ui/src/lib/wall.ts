// Live Wall layout, paging and ordering. Pure functions, no framework.

import type { Device, StreamKind } from '../core/types.ts';

// ---- Grid templates ----
//
// A template is a grid of `cols` × `rows` 16:9 cells and the tiles laid on it:
// each tile covers a rectangle of cells, so a big tile (2×2, 3×3) keeps the
// 16:9 shape. Tile 0 is the big one where there is one. Slot i of a page goes
// to tile i.

export interface TemplateTile {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface Template {
  id: Layout;
  cols: number;
  rows: number;
  tiles: TemplateTile[];
}

/** Square grids: the quick choices (Alt+1–4) and the one-recorder view. */
export const LAYOUTS = ['1', '4', '9', '16'] as const;
/** Templates with a big picture: top-left, centre, two on top. */
export const FEATURE_LAYOUTS = ['1+5', '1+7', 'c1+4', 'c1+12', '2+8'] as const;
export type Layout = (typeof LAYOUTS)[number] | (typeof FEATURE_LAYOUTS)[number];

function square(n: number): TemplateTile[] {
  return Array.from({ length: n * n }, (_, i) => ({ x: i % n, y: Math.floor(i / n), w: 1, h: 1 }));
}

/** Small tiles on every cell of a cols × rows grid the big ones leave free, in reading order. */
function around(cols: number, rows: number, big: TemplateTile[]): TemplateTile[] {
  const taken = (x: number, y: number) => big.some((b) => x >= b.x && x < b.x + b.w && y >= b.y && y < b.y + b.h);
  const small: TemplateTile[] = [];
  for (let y = 0; y < rows; y++) for (let x = 0; x < cols; x++) if (!taken(x, y)) small.push({ x, y, w: 1, h: 1 });
  return [...big, ...small];
}

export const TEMPLATES: Record<Layout, Template> = {
  '1': { id: '1', cols: 1, rows: 1, tiles: square(1) },
  '4': { id: '4', cols: 2, rows: 2, tiles: square(2) },
  '9': { id: '9', cols: 3, rows: 3, tiles: square(3) },
  '16': { id: '16', cols: 4, rows: 4, tiles: square(4) },
  // One big top-left, small ones on the right and below.
  '1+5': { id: '1+5', cols: 3, rows: 3, tiles: around(3, 3, [{ x: 0, y: 0, w: 2, h: 2 }]) },
  '1+7': { id: '1+7', cols: 4, rows: 4, tiles: around(4, 4, [{ x: 0, y: 0, w: 3, h: 3 }]) },
  // One big in the centre, small ones on both sides.
  'c1+4': { id: 'c1+4', cols: 4, rows: 2, tiles: around(4, 2, [{ x: 1, y: 0, w: 2, h: 2 }]) },
  // One big in the centre, small ones all around.
  'c1+12': { id: 'c1+12', cols: 4, rows: 4, tiles: around(4, 4, [{ x: 1, y: 1, w: 2, h: 2 }]) },
  // Two big on top, a row of small ones below.
  '2+8': { id: '2+8', cols: 4, rows: 4, tiles: around(4, 4, [{ x: 0, y: 0, w: 2, h: 2 }, { x: 2, y: 0, w: 2, h: 2 }]) },
};

export const ALL_LAYOUTS: Layout[] = [...LAYOUTS, ...FEATURE_LAYOUTS];

/** Cameras one page of the template shows. */
export const tileCount = (layout: Layout): number => TEMPLATES[layout].tiles.length;

/** A tile bigger than one cell gets the main stream: the sub stream would look soft there. */
export const isBigTile = (layout: Layout, tile: number): boolean => {
  const t = TEMPLATES[layout].tiles[tile];
  return !!t && t.w > 1;
};

/** A channel on the wall: `<deviceId>:<channel index>`. */
export type ChannelKey = string;

export const keyOf = (deviceId: string, channel: number): ChannelKey => `${deviceId}:${channel}`;

export function parseKey(key: ChannelKey): { deviceId: string; channel: number } {
  const i = key.lastIndexOf(':');
  return { deviceId: key.slice(0, i), channel: Number(key.slice(i + 1)) };
}

export function isLayout(v: unknown): v is Layout {
  return typeof v === 'string' && Object.hasOwn(TEMPLATES, v);
}

export function parseLayout(v: string | null | undefined, fallback: Layout = '4'): Layout {
  return isLayout(v) ? v : fallback;
}

/** Main stream for a single camera, sub stream when several share the screen. */
export const streamFor = (layout: Layout): StreamKind => (layout === '1' ? 'main' : 'sub');

export function pageCount(total: number, perPage: number): number {
  return Math.max(1, Math.ceil(total / perPage));
}

export function clampPage(page: number, total: number, perPage: number): number {
  return Math.min(Math.max(0, Math.floor(page)), pageCount(total, perPage) - 1);
}

/** The slots shown on a page: always `perPage` entries, null where the page runs out. */
export function pageSlots(order: readonly ChannelKey[], perPage: number, page: number): (ChannelKey | null)[] {
  const start = clampPage(page, order.length, perPage) * perPage;
  return Array.from({ length: perPage }, (_, i) => order[start + i] ?? null);
}

/** Number key 1–9 → tile index on the current page, or null when the page has no such tile. */
export function tileForDigit(digit: number, perPage: number): number | null {
  return digit >= 1 && digit <= 9 && digit <= perPage ? digit - 1 : null;
}

export const TOUR_CHOICES = [0, 10, 20, 30, 60] as const;

export function parseTourSeconds(v: string | null | undefined): number {
  const n = Number(v);
  return Number.isFinite(n) && n >= 0 && n <= 3600 ? Math.round(n) : 0;
}

/** Smallest grid that shows `count` cameras on one page (16 at most). */
export function layoutFor(count: number): Layout {
  return LAYOUTS.find((l) => tileCount(l) >= count) ?? '16';
}


// ---- The user's own wall: numbered slots, each a channel or empty ----
//
// The Live wall is a monitoring view the user builds: slot i of the list is
// tile i across pages (page = i / layout). Empty slots stay empty; new devices
// do not fill them. Trailing empty slots are dropped before saving.

export type Slots = (ChannelKey | null)[];

/** Drops trailing empty slots. */
export function trimSlots(slots: readonly (ChannelKey | null)[]): Slots {
  let end = slots.length;
  while (end > 0 && !slots[end - 1]) end--;
  return slots.slice(0, end);
}

/** Pages of the wall: every filled slot, plus room for one more camera. */
export function slotPages(slots: readonly (ChannelKey | null)[], perPage: number): number {
  return Math.max(1, Math.ceil((trimSlots(slots).length + 1) / perPage));
}

/** Channels on the wall, in slot order. */
export function filledSlots(slots: readonly (ChannelKey | null)[]): ChannelKey[] {
  return slots.filter((k): k is ChannelKey => !!k);
}

/** Removed channels leave their slot empty; nothing new is added. */
export function reconcileSlots(slots: readonly (ChannelKey | null)[], devices: readonly Device[]): Slots {
  const present = new Set(devices.flatMap((d) => d.channels.map((c) => keyOf(d.id, c.index))));
  const seen = new Set<ChannelKey>();
  return trimSlots(
    slots.map((k) => {
      if (!k || !present.has(k) || seen.has(k)) return null;
      seen.add(k);
      return k;
    }),
  );
}

/**
 * Puts `key` in slot `index`. A channel already there takes `key`'s old slot
 * (or the slot empties when `key` was not on the wall).
 */
export function placeInSlot(slots: readonly (ChannelKey | null)[], key: ChannelKey, index: number): Slots {
  const next: Slots = [...slots];
  while (next.length <= index) next.push(null);
  const from = next.indexOf(key);
  const there = next[index];
  next[index] = key;
  if (from >= 0 && from !== index) next[from] = there ?? null;
  return trimSlots(next);
}

/**
 * Puts `key` in slot `index` and pushes the cameras from there on along, up to
 * the first empty slot. A camera moved down its own wall ends up in that slot,
 * and those it passed move up.
 */
export function insertInSlot(slots: readonly (ChannelKey | null)[], key: ChannelKey, index: number): Slots {
  const next: Slots = [...slots];
  while (next.length <= index) next.push(null);
  const from = next.indexOf(key);
  if (from >= 0 && from < index) {
    for (let i = from; i < index; i++) next[i] = next[i + 1];
    next[index] = key;
    return trimSlots(next);
  }
  if (from >= 0) next[from] = null;
  let hole = next.indexOf(null, index);
  if (hole < 0) hole = next.length;
  for (let i = hole; i > index; i--) next[i] = next[i - 1];
  next[index] = key;
  return trimSlots(next);
}

/** `keys` in the order the user arranged; cameras it does not name follow, as given. */
export function inOrder(keys: readonly ChannelKey[], order: readonly ChannelKey[] | undefined): ChannelKey[] {
  if (!order?.length) return [...keys];
  const first = order.filter((k, i) => keys.includes(k) && order.indexOf(k) === i);
  return [...first, ...keys.filter((k) => !first.includes(k))];
}

/** A list without gaps (one recorder's cameras): moves `key` to `index`, the
 *  others making room; `swap` exchanges the two instead. */
export function moveInList(list: readonly ChannelKey[], key: ChannelKey, index: number, swap: boolean): ChannelKey[] {
  const next = [...list];
  const from = next.indexOf(key);
  if (from < 0 || index < 0 || index >= next.length) return next;
  if (swap) [next[from], next[index]] = [next[index], next[from]];
  else next.splice(index, 0, ...next.splice(from, 1));
  return next;
}

/**
 * Adds `key` to the wall: the first empty slot of `page`, else the first empty
 * slot anywhere, else a new slot at the end. A channel already on the wall
 * stays where it is. Returns the slot it is in.
 */
export function addToSlots(slots: readonly (ChannelKey | null)[], key: ChannelKey, perPage: number, page: number): { slots: Slots; index: number } {
  const at = slots.indexOf(key);
  if (at >= 0) return { slots: [...slots], index: at };
  const start = Math.max(0, page) * perPage;
  let index = -1;
  for (let i = start; i < start + perPage; i++) {
    if (!slots[i]) {
      index = i;
      break;
    }
  }
  if (index < 0) index = slots.findIndex((k) => !k);
  if (index < 0) index = slots.length;
  return { slots: placeInSlot(slots, key, index), index };
}

/** Takes a channel off the wall; its slot stays empty. */
export function removeFromSlots(slots: readonly (ChannelKey | null)[], key: ChannelKey): Slots {
  return trimSlots(slots.map((k) => (k === key ? null : k)));
}

/** Adds several channels in turn (a whole recorder), each to the next free tile. */
export function addAllToSlots(slots: readonly (ChannelKey | null)[], keys: readonly ChannelKey[], perPage: number, page: number): { slots: Slots; first: number } {
  let next: Slots = [...slots];
  let first = -1;
  for (const k of keys) {
    const r = addToSlots(next, k, perPage, page);
    next = r.slots;
    if (first < 0 || r.index < first) first = r.index;
  }
  return { slots: next, first };
}

// ---- Saved views ----
//
// A view is a monitoring screen the user built: a name, a template and the
// cameras in its tiles. The wall always shows one of them and every change is
// saved into it.

export interface WallView {
  id: string;
  name: string;
  layout: Layout;
  slots: Slots;
  /** Rows of small tiles added below the template ("Add row"). */
  extraRows: number;
}

/** Reads saved views, dropping anything malformed. */
export function parseViews(raw: unknown): WallView[] {
  if (!Array.isArray(raw)) return [];
  return raw.flatMap((v): WallView[] => {
    if (!v || typeof v !== 'object') return [];
    const o = v as Record<string, unknown>;
    if (typeof o.id !== 'string' || !o.id || typeof o.name !== 'string') return [];
    const slots = Array.isArray(o.slots) ? o.slots.map((k) => (typeof k === 'string' && k ? k : null)) : [];
    const extraRows = typeof o.extraRows === 'number' && Number.isInteger(o.extraRows) ? Math.min(Math.max(0, o.extraRows), MAX_EXTRA_ROWS) : 0;
    return [{ id: o.id, name: o.name, layout: parseLayout(typeof o.layout === 'string' ? o.layout : null), slots: trimSlots(slots), extraRows }];
  });
}


/**
 * The biggest 16:9 cells for a cols × rows grid that fit a box of w × h with
 * `gap` between cells: the Live wall and Playback size their grids with it,
 * so a camera keeps the same shape on both pages whatever the window.
 */
export function fitCells(w: number, h: number, cols: number, rows: number, gap: number): { cellW: number; cellH: number; width: number; height: number } {
  if (w <= 0 || h <= 0 || cols < 1 || rows < 1) return { cellW: 0, cellH: 0, width: 0, height: 0 };
  const byW = (w - gap * (cols - 1)) / cols;
  const byH = ((h - gap * (rows - 1)) / rows) * (16 / 9);
  const cellW = Math.max(0, Math.floor(Math.min(byW, byH)));
  const cellH = Math.floor((cellW * 9) / 16);
  return { cellW, cellH, width: cellW * cols + gap * (cols - 1), height: cellH * rows + gap * (rows - 1) };
}

// ---- Rows added below a template ----
//
// Any template can grow downwards one row of small tiles at a time, as many
// columns wide as the template, so a big screen can hold every camera on one
// page. The cells keep the template's size; the wall scrolls past the window.

export const MAX_EXTRA_ROWS = 40;

/** Tiles on one page: the template's, plus the rows added below it. */
export const pageSize = (layout: Layout, extraRows: number): number => tileCount(layout) + extraRows * TEMPLATES[layout].cols;

/** Where tile `i` of a page sits: in the template, or in a row added below it. */
export function tileAt(layout: Layout, extraRows: number, i: number): TemplateTile | undefined {
  const tpl = TEMPLATES[layout];
  if (i < tpl.tiles.length) return tpl.tiles[i];
  const j = i - tpl.tiles.length;
  if (j >= extraRows * tpl.cols) return undefined;
  return { x: j % tpl.cols, y: tpl.rows + Math.floor(j / tpl.cols), w: 1, h: 1 };
}

/** Grows every page by one row of `cols` empty tiles at its end, so no camera moves. */
export function addRow(slots: Slots, perPage: number, cols: number): Slots {
  const out = [...slots];
  for (let p = slotPages(slots, perPage) - 1; p >= 0; p--) {
    const end = (p + 1) * perPage;
    if (end < out.length) out.splice(end, 0, ...Array<ChannelKey | null>(cols).fill(null));
  }
  return trimSlots(out);
}

/**
 * Drops the row of `cols` tiles that starts at tile `start` of each page.
 * Only an empty row goes: null when a camera sits in it on any page.
 */
export function removeRow(slots: Slots, perPage: number, cols: number, start: number): Slots | null {
  const pages = slotPages(slots, perPage);
  for (let p = 0; p < pages; p++) {
    for (let c = 0; c < cols; c++) if (slots[p * perPage + start + c]) return null;
  }
  const out = [...slots];
  for (let p = pages - 1; p >= 0; p--) {
    const at = p * perPage + start;
    if (at < out.length) out.splice(at, cols);
  }
  return trimSlots(out);
}

/**
 * The camera `delta` channels away on the same recorder, wrapping around
 * (the camera detail's ‹ › buttons); null when the recorder has one channel.
 */
export function siblingKey(channels: readonly { index: number }[], key: ChannelKey, delta: number): ChannelKey | null {
  if (channels.length < 2) return null;
  const { deviceId, channel } = parseKey(key);
  const i = channels.findIndex((c) => c.index === channel);
  if (i < 0) return null;
  const n = channels.length;
  return keyOf(deviceId, channels[(((i + delta) % n) + n) % n].index);
}
