// The vehicle log of gates and car parks: labels,
// durations, the fleet list paste, and the occupancy of a gate.

import { t } from './i18n.svelte.ts';
import { normalizePlate } from './plates.ts';
import type { FleetVehicle, Gate, GateInfo, GateProblemCode, LaneRole, Visit, VisitState } from '../core/index.ts';

export const VISIT_STATES: VisitState[] = ['inside', 'out', 'missed_exit', 'exit_only', 'closed'];

export function visitStateLabel(s: VisitState): string {
  switch (s) {
    case 'inside':
      return t('Inside');
    case 'out':
      return t('Gone out');
    case 'missed_exit':
      return t('Exit not seen');
    case 'exit_only':
      return t('Entry not seen');
    default:
      return t('Closed by hand');
  }
}

export const visitStateTone: Record<VisitState, '' | 'ok' | 'warn' | 'danger' | 'brand'> = {
  inside: 'brand',
  out: 'ok',
  missed_exit: 'warn',
  exit_only: 'warn',
  closed: '',
};

export function laneRoleLabel(r: LaneRole): string {
  return r === 'in' ? t('Entry') : r === 'out' ? t('Exit') : t('Both ways (counting line)');
}

export function problemText(code: GateProblemCode, camera: string): string {
  switch (code) {
    case 'ai_off':
      return t('AI is off on {camera}.', { camera });
    case 'plates_off':
      return t('{camera} does not read plates.', { camera });
    default:
      return t('{camera} has no counting line to tell entries from exits.', { camera });
  }
}

/** "2 h 05 min", "35 min", "3 d 4 h"; empty without a start. */
export function stayLength(from: string | undefined, to: string | undefined, now = Date.now()): string {
  if (!from) return '';
  const ms = (to ? Date.parse(to) : now) - Date.parse(from);
  if (!(ms >= 0)) return '';
  const min = Math.floor(ms / 60e3);
  if (min < 60) return t('{n} min', { n: min });
  const h = Math.floor(min / 60);
  if (h < 24) return t('{h} h {m} min', { h, m: String(min % 60).padStart(2, '0') });
  return t('{d} d {h} h', { d: Math.floor(h / 24), h: h % 24 });
}

/** Whether a visit inside has stayed longer than the gate allows. */
export function overstayed(v: Visit, g: Pick<Gate, 'overstayHours'>, now = Date.now()): boolean {
  return v.state === 'inside' && !!g.overstayHours && !!v.inAt && now - Date.parse(v.inAt) > g.overstayHours * 3600e3;
}

/** Places taken, as a share of the capacity (0–1, may pass 1), or null without one. */
export function occupancy(g: Pick<GateInfo, 'capacity' | 'status'>): number | null {
  return g.capacity ? g.status.inside / g.capacity : null;
}

export function occupancyTone(share: number | null): '' | 'ok' | 'warn' | 'danger' {
  if (share === null) return '';
  return share >= 1 ? 'danger' : share >= 0.9 ? 'warn' : 'ok';
}

/** An id for a new gate from its name: "Bãi xe A" → "bai-xe-a", unique among taken. */
export function gateIdFor(name: string, taken: string[]): string {
  const base =
    name
      .normalize('NFD')
      .replace(/[\u0300-\u036f]/g, '')
      .replace(/đ/gi, 'd')
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 28) || 'gate';
  let id = base;
  for (let i = 2; taken.includes(id); i++) id = `${base}-${i}`;
  return id;
}

export type FleetRow = Omit<FleetVehicle, 'id' | 'created'>;

/**
 * Reads a pasted list, one vehicle a line: plate, then name, group and note,
 * split by tabs (a spreadsheet), semicolons or commas. A first line whose
 * plate cell is not a plate (a header) is skipped; other bad lines are
 * returned by number (1-based) so the user can fix them.
 */
export function parseFleet(text: string): { rows: FleetRow[]; bad: number[] } {
  const rows: FleetRow[] = [];
  const bad: number[] = [];
  const seen = new Map<string, number>();
  const lines = text.split(/\r?\n/);
  let first = true;
  lines.forEach((line, i) => {
    if (!line.trim()) return;
    const header = first;
    first = false;
    const sep = line.includes('\t') ? '\t' : line.includes(';') ? ';' : ',';
    const cells = line.split(sep).map((c) => c.trim().replace(/^"(.*)"$/, '$1'));
    const plate = normalizePlate(cells[0] ?? '');
    if (plate.length < 4 || plate.length > 12 || !/\d/.test(plate)) {
      if (!header) bad.push(i + 1);
      return;
    }
    const row: FleetRow = { plate, name: (cells[1] ?? '').slice(0, 60), group: (cells[2] ?? '').slice(0, 40), note: (cells[3] ?? '').slice(0, 200) };
    const at = seen.get(plate);
    if (at !== undefined) rows[at] = row;
    else {
      seen.set(plate, rows.length);
      rows.push(row);
    }
  });
  return { rows, bad };
}

export interface ParsedVehicle extends FleetRow {
  /** The row in the file, 1-based. */
  line: number;
}
export interface ParsedVehicles {
  rows: ParsedVehicle[];
  bad?: number[];
  header?: boolean;
}

/** A plate of 4 to 12 letters and digits with at least one digit. */
export function plateLike(s: string): boolean {
  const p = normalizePlate(s);
  return p.length >= 4 && p.length <= 12 && /\d/.test(p);
}

const HEADER_WORDS: Record<'plate' | 'name' | 'group' | 'note', string[]> = {
  plate: ['plate', 'biển', 'bien', 'bks', 'số xe', 'license', 'licence'],
  name: ['name', 'tên', 'ten', 'vehicle', 'xe'],
  group: ['group', 'nhóm', 'nhom', 'loại', 'loai', 'đội', 'doi'],
  note: ['note', 'ghi chú', 'ghi chu', 'notes', 'mô tả'],
};

/**
 * The rows of a spreadsheet as vehicles, the same way the core reads an
 * imported file (ai.vehicles.parse): a first row that is not a plate is a
 * header whose words pick the columns; a repeated plate keeps its last row.
 */
export function parseVehicleCells(cells: string[][]): ParsedVehicles {
  const cell = (r: string[] | undefined, i: number) => (i >= 0 && r && i < r.length ? r[i].trim().replace(/^'/, '') : '');
  const blank = (r?: string[]) => !r || r.every((c) => !c.trim());
  let col = { plate: 0, name: 1, group: 2, note: 3 };
  const res: ParsedVehicles = { rows: [] };
  let start = 0;
  while (start < cells.length && blank(cells[start])) start++;
  if (start < cells.length && !plateLike(cell(cells[start], 0))) {
    res.header = true;
    const m = { plate: -1, name: -1, group: -1, note: -1 };
    for (const k of ['plate', 'group', 'note', 'name'] as const) {
      const i = cells[start].findIndex((c, i) => {
        const h = c.trim().toLowerCase();
        return h && !Object.values(m).includes(i) && HEADER_WORDS[k].some((w) => h.includes(w));
      });
      m[k] = i;
    }
    if (m.plate >= 0) col = m;
    start++;
  }
  const seen = new Map<string, number>();
  for (let i = start; i < cells.length; i++) {
    const r = cells[i];
    if (blank(r)) continue;
    const plate = normalizePlate(cell(r, col.plate));
    if (!plateLike(plate)) {
      (res.bad ??= []).push(i + 1);
      continue;
    }
    const v: ParsedVehicle = { line: i + 1, plate, name: cell(r, col.name).slice(0, 60), group: cell(r, col.group).slice(0, 60), note: cell(r, col.note).slice(0, 200) };
    const at = seen.get(plate);
    if (at !== undefined) res.rows[at] = v;
    else {
      seen.set(plate, res.rows.length);
      res.rows.push(v);
    }
  }
  return res;
}

/** Splits CSV or tab-separated text into cells (quotes understood). */
export function splitDelimited(text: string): string[][] {
  text = text.replace(/^\ufeff/, '');
  const first = text.split(/\r?\n/, 1)[0] ?? '';
  const sep = first.includes('\t') ? '\t' : (first.match(/;/g)?.length ?? 0) > (first.match(/,/g)?.length ?? 0) ? ';' : ',';
  const rows: string[][] = [];
  let row: string[] = [];
  let cur = '';
  let q = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (q) {
      if (ch === '"' && text[i + 1] === '"') {
        cur += '"';
        i++;
      } else if (ch === '"') q = false;
      else cur += ch;
    } else if (ch === '"' && cur === '') q = true;
    else if (ch === sep) {
      row.push(cur);
      cur = '';
    } else if (ch === '\n' || ch === '\r') {
      if (ch === '\r' && text[i + 1] === '\n') i++;
      row.push(cur);
      rows.push(row);
      row = [];
      cur = '';
    } else cur += ch;
  }
  if (cur || row.length) {
    row.push(cur);
    rows.push(row);
  }
  return rows;
}

/** Why the exit was linked to this entry, when the plates were not read the same. */
export function matchNote(v: Visit): string {
  if (v.state !== 'out' || !v.match) return '';
  return v.match <= 0.31 ? t('Linked by a look-alike character') : t('Linked by the closest plate inside');
}
