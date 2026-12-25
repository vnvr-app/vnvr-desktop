// AI video lab: pure helpers for the player overlay,
// the totals, the ground truth the user marks, and the exports.

import type { AILabCount, AILabFrame, AILabObject, AILabResult, AILabSettings, AILabTrack, ObjectDir, Zone } from '../core/index.ts';
import { linesOf } from './zones.ts';

/** Longest recording asked of a stream, and longest stretch of a file analysed (seconds). */
export const LAB_MAX_SECONDS = 600;
export const LAB_DEFAULT_URL_SECONDS = 60;
export const LAB_MIN_URL_SECONDS = 5;
/** What the core accepts (the ffmpeg shipped with VNVR reads these containers). */
export const LAB_VIDEO_EXT = ['mp4', 'm4v', 'mov', 'mkv', 'ts', 'mts', 'm2ts', '3gp', 'h264', '264', 'h265', '265', 'hevc'];

/** Smart defaults: every kind, medium, 10 fps with a counting line, else 5. */
export function labDefaults(zones: Zone[] = []): AILabSettings {
  return { kinds: [], sensitivity: 'medium', zones, fps: linesOf(zones).length ? 10 : 5 };
}

/** The fps to use after the zones changed: a line asks for at least 10 unless the user chose. */
export function fpsFor(zones: Zone[], fps: number, chosen: boolean): number {
  if (chosen) return fps;
  return linesOf(zones).length ? 10 : 5;
}

export function isVideoPath(p: string): boolean {
  const m = /\.([a-z0-9]+)$/i.exec(p.trim());
  return !!m && LAB_VIDEO_EXT.includes(m[1].toLowerCase());
}

/** rtsp, rtsps, http or https with a host; anything else (exec:, file:, …) is refused by the core too. */
export function isStreamUrl(u: string): boolean {
  try {
    const x = new URL(u.trim());
    return ['rtsp:', 'rtsps:', 'http:', 'https:'].includes(x.protocol) && !!x.hostname && !/\s/.test(u.trim());
  } catch {
    return false;
  }
}

/** The URL without credentials or query, as the core shows it. */
export function safeUrl(u: string): string {
  try {
    const x = new URL(u.trim());
    x.username = '';
    x.password = '';
    x.search = '';
    x.hash = '';
    return x.toString();
  } catch {
    return u;
  }
}

/**
 * The analysed frame shown at time t: the last one at or before t, if it is
 * at most `hold` seconds old (so boxes do not linger after a gap).
 */
export function frameAt(frames: readonly AILabFrame[], t: number, hold = 0.25): AILabFrame | null {
  let lo = 0;
  let hi = frames.length - 1;
  let best = -1;
  while (lo <= hi) {
    const mid = (lo + hi) >> 1;
    if (frames[mid].t <= t + 1e-6) {
      best = mid;
      lo = mid + 1;
    } else hi = mid - 1;
  }
  if (best < 0) return null;
  return t - frames[best].t <= hold ? frames[best] : null;
}

/** Crossings of one line up to time t (the running count drawn on the line). */
export function lineCountsAt(objects: readonly AILabObject[], lineId: string, t: number): { in: number; out: number } {
  const c = { in: 0, out: 0 };
  for (const o of objects) for (const x of o.crossings) if (x.line === lineId && x.at <= t) c[x.dir]++;
  return c;
}

/** Objects whose crossing is within `win` seconds before t (to flash the line). */
export function recentCrossing(objects: readonly AILabObject[], lineId: string, t: number, win = 0.6): 'in' | 'out' | null {
  let last: { at: number; dir: 'in' | 'out' } | null = null;
  for (const o of objects) for (const x of o.crossings) if (x.line === lineId && x.at <= t && t - x.at <= win && (!last || x.at > last.at)) last = x;
  return last?.dir ?? null;
}

/** The final class of each track id, from the finished objects (riders merged, etc.). */
export function objectIndex(objects: readonly AILabObject[]): Map<number, AILabObject> {
  return new Map(objects.map((o) => [o.id, o]));
}

/** "motorcycle" and "motorbike" are one class. */
export function sameKind(a: string, b: string): boolean {
  const n = (c: string) => (c === 'motorcycle' ? 'motorbike' : c);
  return n(a) === n(b);
}

export interface TotalsRow extends AILabCount {
  cls: string;
  total: number;
}

/** Rows of the totals table, the busiest class first, and the sum. */
export function totalsRows(totals: Record<string, AILabCount>): { rows: TotalsRow[]; sum: TotalsRow } {
  const rows = Object.entries(totals)
    .map(([cls, c]) => ({ cls, in: c.in, out: c.out, pass: c.pass, total: c.in + c.out + c.pass }))
    .sort((a, b) => b.total - a.total || a.cls.localeCompare(b.cls));
  const sum = rows.reduce((s, r) => ({ ...s, in: s.in + r.in, out: s.out + r.out, pass: s.pass + r.pass, total: s.total + r.total }), { cls: '', in: 0, out: 0, pass: 0, total: 0 });
  return { rows, sum };
}

/** A box in pixels of a w×h surface. */
export function boxPx(t: AILabTrack, w: number, h: number): { x: number; y: number; w: number; h: number } {
  return { x: t.b[0] * w, y: t.b[1] * h, w: (t.b[2] - t.b[0]) * w, h: (t.b[3] - t.b[1]) * h };
}

/**
 * Where a video of vw×vh is drawn inside a box of cw×ch with
 * object-fit: contain (the canvas covers the whole box).
 */
export function contain(vw: number, vh: number, cw: number, ch: number): { x: number; y: number; w: number; h: number } {
  if (!vw || !vh || !cw || !ch) return { x: 0, y: 0, w: cw, h: ch };
  const s = Math.min(cw / vw, ch / vh);
  const w = vw * s;
  const h = vh * s;
  return { x: (cw - w) / 2, y: (ch - h) / 2, w, h };
}

export function fmtTime(sec: number): string {
  const s = Math.max(0, sec);
  const m = Math.floor(s / 60);
  const r = s - m * 60;
  return `${m}:${r.toFixed(1).padStart(4, '0')}`;
}

// ---- Ground truth ----

/** The user's verdict on one object: class and direction, each right or wrong (with the truth). */
export interface LabMark {
  classOk?: boolean;
  /** The real class, when classOk is false ("none": not an object at all). */
  trueClass?: string;
  dirOk?: boolean;
  trueDir?: ObjectDir;
}
export type LabMarks = Record<number, LabMark>;

export interface MarkSummary {
  marked: number;
  classRight: number;
  classWrong: number;
  dirRight: number;
  dirWrong: number;
}

export function markSummary(marks: LabMarks): MarkSummary {
  const s: MarkSummary = { marked: 0, classRight: 0, classWrong: 0, dirRight: 0, dirWrong: 0 };
  for (const m of Object.values(marks)) {
    if (m.classOk === undefined && m.dirOk === undefined) continue;
    s.marked++;
    if (m.classOk === true) s.classRight++;
    if (m.classOk === false) s.classWrong++;
    if (m.dirOk === true) s.dirRight++;
    if (m.dirOk === false) s.dirWrong++;
  }
  return s;
}

/** Where marks are kept between reloads: one set per analysis. */
export function marksKey(id: string, run: number): string {
  return `vnvr.lab.marks.${id}.${run}`;
}

/** The ground-truth file (JSON): what VNVR said, what the user says, per object. */
export function groundTruth(r: AILabResult, marks: LabMarks, at = new Date()) {
  return {
    kind: 'vnvr-ai-lab-ground-truth',
    version: 1,
    created: at.toISOString(),
    source: r.source,
    video: { duration: r.info.duration, width: r.info.width, height: r.info.height, startSec: r.startSec },
    settings: r.settings,
    detector: { provider: r.timing.provider, model: r.timing.model },
    summary: markSummary(marks),
    objects: r.objects.map((o) => {
      const m = marks[o.id];
      return {
        id: o.id,
        class: o.class,
        dir: o.dir,
        start: o.start,
        end: o.end,
        crossings: o.crossings,
        ...(m ? { mark: m, truth: { class: m.classOk === false ? m.trueClass ?? null : o.class, dir: m.dirOk === false ? m.trueDir ?? null : o.dir } } : {}),
      };
    }),
  };
}

// ---- Exports ----

function csvCell(v: unknown): string {
  const s = v === undefined || v === null ? '' : String(v);
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

/** One row per object, with the user's marks. */
export function objectsCsv(r: AILabResult, marks: LabMarks = {}): string {
  const lineName = new Map(r.lines.map((l) => [l.id, l.name || l.id]));
  const head = ['id', 'class', 'kind', 'start_s', 'end_s', 'score', 'dir', 'crossings', 'class_ok', 'true_class', 'dir_ok', 'true_dir'];
  const rows = r.objects.map((o) => {
    const m = marks[o.id] ?? {};
    const xs = o.crossings.map((x) => `${lineName.get(x.line) ?? x.line}:${x.dir}@${x.at}`).join(' ');
    return [o.id, o.class, o.kind, o.start, o.end, o.score.toFixed(3), o.dir, xs, m.classOk ?? '', m.trueClass ?? '', m.dirOk ?? '', m.trueDir ?? ''];
  });
  return [head, ...rows].map((row) => row.map(csvCell).join(',')).join('\n') + '\n';
}

/** Totals per class (and per line) as CSV. */
export function totalsCsv(r: AILabResult): string {
  const out: unknown[][] = [['line', 'class', 'in', 'out', 'pass']];
  for (const row of totalsRows(r.totals).rows) out.push(['all', row.cls, row.in, row.out, row.pass]);
  for (const l of r.lines) for (const [cls, c] of Object.entries(l.totals)) out.push([l.name || l.id, cls, c.in, c.out, '']);
  return out.map((row) => row.map(csvCell).join(',')).join('\n') + '\n';
}

/** The whole result as JSON (frames included when given). */
export function resultJson(r: AILabResult, frames?: readonly AILabFrame[]): string {
  const { videoUrl: _drop, ...rest } = r;
  return JSON.stringify(frames ? { ...rest, frames } : rest, null, 2);
}

/** A file name from the source: "street.mp4" → "street-ai-lab". */
export function exportBase(source: string): string {
  const base = source.replace(/^[a-z]+:\/\//i, '').split(/[/?#]/).filter(Boolean).pop() ?? 'video';
  return (base.replace(/\.[a-z0-9]+$/i, '').replace(/[^\p{L}\p{N}_-]+/gu, '-').replace(/^-+|-+$/g, '') || 'video') + '-ai-lab';
}
