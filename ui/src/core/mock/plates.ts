// Mock of plate search (ai.plates.search): a day of made-up plates on every
// camera, the same each time, chosen so the demo query "51F-123.41" shows
// every kind of match: exact, a look-alike (1↔7), one wrong character
// (1≠3), and an unreadable plate whose guess is close ("needs checking").
// Channel 2 of every recorder is a camera that cannot read plates. The
// pictures are drawn, not photos: no real plate is in the mock.

import { RpcError } from '../client.ts';
import { ErrorCode, PLATE_COLORS, type AIPlateClassesResult, type AIPlatesRecentParams, type AIPlatesRecentResult, type AIPlatesSearchParams, type AIPlatesSearchResult, type PlateCamera, type PlateClass, type PlateClasses, type PlateColor, type PlateConfidence, type PlateHit, type PlateMode, type PlatePreset, type PlateLogHit, type PlateLogPage, type PlateLogParams } from '../types.ts';
import { displayPlate, matchHit, normalizePattern, normalizePlate } from '../../lib/plates.ts';

const HOUR = 3600e3;
const MAX_RANGE = 31 * 24 * HOUR;

interface Seed {
  plate: string;
  class: 'car' | 'motorcycle' | 'truck' | 'bus';
  confidence: PlateConfidence;
  score: number;
  alts?: string[];
  /** Hours before now. */
  ago: number;
  /** Background colour; default white, yellow for trucks and buses. */
  color?: PlateColor;
}

/** Vietnam: red military, blue state bodies, white private, yellow services (like the core's preset). */
export const PRESETS: PlatePreset[] = [
  {
    scheme: 'vn',
    name: 'Vietnam',
    classes: [
      { id: 'military', name: 'Military', colors: ['red'] },
      { id: 'state', name: 'State', colors: ['blue'] },
      { id: 'private', name: 'Private', colors: ['white'] },
      { id: 'service', name: 'Commercial service', colors: ['yellow'] },
    ],
  },
];

const glob = (p: string, s: string): boolean => new RegExp(`^${p.replace(/[.+^${}()|[\]\\]/g, '\\$&').replace(/\?/g, '.').replace(/\*/g, '.*')}$`).test(s);

/** The class of a plate under classes (like plate.Classes.Classify). */
export function classify(list: PlateClass[], color: string, text: string): PlateClass | undefined {
  return list.find((k) => (!k.colors?.length || k.colors.includes(color as PlateColor)) && (!k.pattern || glob(k.pattern, text)));
}

const SEEDS: Seed[] = [
  { plate: '51F12341', class: 'car', confidence: 'high', score: 0.96, ago: 1.2 },
  { plate: '51F12347', class: 'car', confidence: 'medium', score: 0.74, alts: ['51F12341'], ago: 3.5 },
  { plate: '51F12343', class: 'car', confidence: 'high', score: 0.91, ago: 5.1 },
  { plate: '', class: 'car', confidence: 'unreadable', score: 0.31, alts: ['51F1234'], ago: 6.4 },
  { plate: '30E23510', class: 'car', confidence: 'high', score: 0.97, ago: 0.4 },
  { plate: '29B162315', class: 'motorcycle', confidence: 'high', score: 0.93, ago: 0.9 },
  { plate: '59X123456', class: 'motorcycle', confidence: 'medium', score: 0.71, alts: ['59X123458'], ago: 2.2 },
  { plate: '29E00610', class: 'car', confidence: 'high', score: 0.9, ago: 2.8 },
  { plate: '51LD12345', class: 'truck', confidence: 'high', score: 0.88, ago: 4.0 },
  { plate: '27H2222', class: 'car', confidence: 'low', score: 0.52, alts: ['27H2Z22'], ago: 7.5 },
  { plate: '43A56789', class: 'car', confidence: 'high', score: 0.94, ago: 9.0 },
  { plate: '29H112233', class: 'motorcycle', confidence: 'high', score: 0.9, ago: 11.3 },
  { plate: '', class: 'motorcycle', confidence: 'unreadable', score: 0.2, ago: 12.0 },
  { plate: '30F98765', class: 'bus', confidence: 'medium', score: 0.66, ago: 14.6 },
  { plate: 'KA1234', class: 'car', confidence: 'high', score: 0.92, ago: 1.7, color: 'red' },
  { plate: '80B12345', class: 'car', confidence: 'high', score: 0.9, ago: 8.2, color: 'blue' },
  { plate: '80A54321', class: 'car', confidence: 'medium', score: 0.78, ago: 10.1, color: 'blue' },
];

const seedColor = (s: Seed): PlateColor => s.color ?? (s.class === 'truck' || s.class === 'bus' ? 'yellow' : 'white');

/** A 2D canvas, or nothing where there is none (tests run in jsdom). */
function canvas(w: number, h: number): [HTMLCanvasElement, CanvasRenderingContext2D] | null {
  if (typeof document === 'undefined' || /jsdom/i.test(globalThis.navigator?.userAgent ?? '')) return null;
  const c = document.createElement('canvas');
  c.width = w;
  c.height = h;
  const ctx = c.getContext('2d');
  return ctx ? [c, ctx] : null;
}

function hash(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  return h >>> 0;
}

/** A drawn plate (white, or yellow for a business vehicle; two rows for a motorbike), base64 JPEG; none without a canvas (tests). */
export function drawPlate(text: string, motorbike: boolean, color: PlateColor): string | undefined {
  const two = motorbike;
  const cv = canvas(two ? 120 : 220, two ? 88 : 52);
  if (!cv) return undefined;
  const [c, ctx] = cv;
  const bg: Record<PlateColor, string> = { white: '#f4f4f0', yellow: '#f2c230', blue: '#1f4fa8', red: '#c0281f', green: '#2e8b45', black: '#151515' };
  ctx.fillStyle = bg[color];
  ctx.fillRect(0, 0, c.width, c.height);
  ctx.strokeStyle = '#222';
  ctx.lineWidth = 3;
  ctx.strokeRect(2, 2, c.width - 4, c.height - 4);
  ctx.fillStyle = color === 'blue' || color === 'red' || color === 'black' ? '#f4f4f0' : '#151515';
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  const d = text ? displayPlate(text, motorbike) : '?';
  if (two && d.includes('-')) {
    const [a, b] = d.split('-');
    ctx.font = 'bold 30px sans-serif';
    ctx.fillText(a, c.width / 2, 26);
    ctx.fillText(b, c.width / 2, 64);
  } else {
    ctx.font = 'bold 30px sans-serif';
    ctx.fillText(d, c.width / 2, c.height / 2 + 1);
  }
  if (!text) {
    // An unreadable plate: blurred, as on a camera that is too far.
    ctx.filter = 'blur(4px)';
    ctx.drawImage(c, 0, 0);
  }
  return c.toDataURL('image/jpeg', 0.85).split(',')[1];
}

/** A drawn vehicle seen from behind, with its plate. */
export function drawVehicle(s: Seed): string | undefined {
  const cv = canvas(240, 180);
  if (!cv) return undefined;
  const [c, ctx] = cv;
  const g = ctx.createLinearGradient(0, 0, 0, 180);
  g.addColorStop(0, '#8a9099');
  g.addColorStop(1, '#4a4f55');
  ctx.fillStyle = g;
  ctx.fillRect(0, 0, 240, 180);
  const colours = ['#c0392b', '#ecf0f1', '#2c3e50', '#7f8c8d', '#2980b9'];
  ctx.fillStyle = colours[hash(s.plate + s.ago) % colours.length];
  if (s.class === 'motorcycle') {
    ctx.fillRect(95, 40, 50, 100);
    ctx.fillStyle = '#111';
    ctx.fillRect(110, 140, 20, 30);
  } else {
    ctx.beginPath();
    ctx.roundRect(40, 30, 160, 120, 18);
    ctx.fill();
    ctx.fillStyle = '#20262d';
    ctx.fillRect(58, 42, 124, 40);
  }
  ctx.fillStyle = s.class === 'truck' || s.class === 'bus' ? '#f2c230' : '#f4f4f0';
  const w = s.class === 'motorcycle' ? 34 : 60;
  const h = s.class === 'motorcycle' ? 24 : 14;
  ctx.fillRect(120 - w / 2, s.class === 'motorcycle' ? 108 : 118, w, h);
  return c.toDataURL('image/jpeg', 0.8).split(',')[1];
}

/** A yard, with somebody or something in the box. */
export function drawScene(person: boolean, box: readonly number[]): string | undefined {
  const cv = canvas(960, 540);
  if (!cv) return undefined;
  const [c, ctx] = cv;
  ctx.fillStyle = '#8b939c';
  ctx.fillRect(0, 0, 960, 540);
  ctx.fillStyle = '#62686f';
  ctx.fillRect(0, 210, 960, 330);
  ctx.fillStyle = '#d6d1c7';
  ctx.fillRect(700, 60, 260, 190);
  const [x, y, w, h] = [box[0] * 960, box[1] * 540, (box[2] - box[0]) * 960, (box[3] - box[1]) * 540];
  ctx.fillStyle = person ? '#1f2937' : '#ecf0f1';
  ctx.beginPath();
  ctx.roundRect(x + w * 0.08, y + h * 0.08, w * 0.84, h * 0.84, 24);
  ctx.fill();
  return c.toDataURL('image/jpeg', 0.85).split(',')[1];
}

/** Somebody walking, in the colours they wear. */
export function drawFigure(top: string, bottom: string): string | undefined {
  const cv = canvas(160, 160);
  if (!cv) return undefined;
  const [c, ctx] = cv;
  ctx.fillStyle = '#737b84';
  ctx.fillRect(0, 0, 160, 160);
  ctx.fillStyle = '#5a6169';
  ctx.fillRect(0, 118, 160, 42);
  const part = (fill: string, x: number, y: number, w: number, h: number, r: number) => {
    ctx.fillStyle = fill;
    ctx.beginPath();
    ctx.roundRect(x, y, w, h, r);
    ctx.fill();
  };
  part(bottom, 62, 86, 15, 60, 6);
  part(bottom, 83, 86, 15, 60, 6);
  part(top, 56, 42, 48, 52, 12);
  part('#c98f6b', 66, 12, 28, 30, 14);
  part('#2a211c', 66, 10, 28, 12, 6);
  return c.toDataURL('image/jpeg', 0.85).split(',')[1];
}

export class MockPlates {
  /** The clock; tests may replace it. */
  now = () => Date.now();
  private pics = new Map<string, { plate?: string; vehicle?: string }>();

  constructor(private o: { channelOk: (deviceId: string, channel: number) => boolean; emit?: () => void; fleet?: () => { plate: string; name?: string; group?: string }[]; cameras?: () => { deviceId: string; channel: number }[] }) {}

  /** What passed the demo's gate camera, oldest first; tick() adds one. */
  readonly live: PlateHit[] = [];

  /** Another vehicle passes. */
  tick(at = this.now()): void {
    const id = this.live.length + 1;
    const s = SEEDS[(id * 5) % SEEDS.length];
    const camera = this.o.channelOk('dwh01', 1) ? 'dwh01' : '';
    const moto = s.class === 'motorcycle';
    const cls = classify(this.effective(), seedColor(s), s.plate);
    const plateJpeg = s.plate ? drawPlate(s.plate, moto, seedColor(s)) : undefined;
    const vehicleJpeg = drawVehicle(s);
    this.live.push({
      id, deviceId: camera, channel: 1, class: s.class, first: new Date(at - 3000).toISOString(), last: new Date(at).toISOString(),
      plate: s.plate, display: displayPlate(s.plate, moto), score: s.score, confidence: s.confidence, match: { mode: 'all', distance: 0 }, color: seedColor(s),
      ...(cls ? { classId: cls.id, className: cls.name } : {}), ...(plateJpeg ? { plateJpeg } : {}), ...(vehicleJpeg ? { vehicleJpeg } : {}),
    });
    this.o.emit?.();
  }

  seedDemo(): void {
    for (let i = 40; i > 0; i--) this.tick(this.now() - i * 17e3);
  }

  recent(p: AIPlatesRecentParams): AIPlatesRecentResult {
    const limit = p?.limit || 50;
    if (limit < 1 || limit > 200) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    const all = this.live.filter((h) => (!p?.before || h.id < p.before) && (!p?.readOnly || h.plate)).reverse();
    return { plates: all.slice(0, limit), more: all.length > limit };
  }

  /** Older vehicles of the log: the same made-up plates over the last days, on every camera of the demo. */
  private older: PlateHit[] | null = null;
  private history(): PlateHit[] {
    if (this.older) return this.older;
    const cams = this.o.cameras?.() ?? [];
    const out: PlateHit[] = [];
    for (let i = 0; i < 260 && cams.length; i++) {
      const s = SEEDS[(i * 7) % SEEDS.length];
      const cam = cams[(i * 3) % cams.length];
      const at = this.now() - 20 * 60e3 - i * 37 * 60e3;
      const moto = s.class === 'motorcycle';
      const cls = classify(this.effective(), seedColor(s), s.plate);
      out.push({
        id: -1 - i, ...cam, class: s.class, first: new Date(at).toISOString(), last: new Date(at + 3000).toISOString(),
        plate: s.plate, display: displayPlate(s.plate, moto), score: s.score, confidence: s.confidence, match: { mode: 'all', distance: 0 }, color: seedColor(s),
        ...(cls ? { classId: cls.id, className: cls.name } : {}),
      });
    }
    return (this.older = out);
  }

  log(p: PlateLogParams): PlateLogPage {
    const limit = p?.limit || 50;
    const offset = p?.offset ?? 0;
    const HHMM = /^([01]\d|2[0-3]):[0-5]\d$/;
    if (limit < 1 || limit > 200 || offset < 0 || (p.channel && !p.deviceId) || [p.fromTime, p.toTime].some((x) => x && !HHMM.test(x))) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    const fleet = new Map((this.o.fleet?.() ?? []).map((v) => [v.plate, v]));
    const all: PlateLogHit[] = [...this.live].reverse().concat(this.history()).map((h) => {
      const v = h.plate ? fleet.get(h.plate) : undefined;
      return v ? { ...h, listed: true, vehicleName: v.name, group: v.group } : h;
    });
    const pattern = /[?*]/.test(p.text ?? '');
    const text = pattern ? normalizePattern(p.text!) : normalizePlate(p.text ?? '');
    const clock = (iso: string) => new Date(iso).toTimeString().slice(0, 5);
    const [a, b] = [p.fromTime || '00:00', p.toTime || '23:59'];
    const found = all.filter((h) => {
      const c = clock(h.first);
      return (
        (!p.status || (p.status === 'read') === !!h.plate) &&
        (!p.deviceId || (h.deviceId === p.deviceId && (!p.channel || h.channel === p.channel))) &&
        (!p.class || h.class === p.class) &&
        (!p.list || (p.list === 'yes' ? !!h.listed : !!h.plate && !h.listed)) &&
        (!p.group || h.group === p.group) &&
        (!p.from || Date.parse(h.first) >= Date.parse(p.from)) &&
        (!p.to || Date.parse(h.first) < Date.parse(p.to)) &&
        (a <= b ? c >= a && c <= b : c >= a || c <= b) &&
        (!text || (!!h.plate && (pattern ? glob(text, h.plate) : h.plate.includes(text) || (!!p.near && !!matchHit({ plate: h.plate }, text, 'fuzzy')))))
      );
    });
    const midnight = new Date(this.now()).setHours(0, 0, 0, 0);
    const read = all.filter((h) => h.plate).length;
    return {
      plates: found.slice(offset, offset + limit).map((h) => {
        if (h.vehicleJpeg) return h;
        const s: Seed = { plate: h.plate, class: h.class as Seed['class'], confidence: h.confidence, score: h.score, ago: h.id };
        const [plateJpeg, vehicleJpeg] = [h.plate ? drawPlate(h.plate, h.class === 'motorcycle', h.color as PlateColor) : undefined, drawVehicle(s)];
        return { ...h, ...(plateJpeg ? { plateJpeg } : {}), ...(vehicleJpeg ? { vehicleJpeg } : {}) };
      }),
      total: found.length,
      counts: { total: all.length, today: all.filter((h) => Date.parse(h.first) >= midnight).length, read, unread: all.length - read, listed: all.filter((h) => h.listed).length },
    };
  }

  /** The plate classes; the demo starts with Vietnam's preset. */
  classes: PlateClasses = { scheme: 'vn' };

  readonly handlers: Record<string, (p: any) => unknown> = {
    'ai.plates.search': (p: AIPlatesSearchParams) => this.search(p),
    'ai.plates.recent': (p: AIPlatesRecentParams) => this.recent(p),
    'ai.plates.log': (p: PlateLogParams) => this.log(p),
    'ai.plates.classes.get': () => this.classesResult(),
    'ai.plates.classes.set': (p: PlateClasses) => this.setClasses(p),
  };

  effective(): PlateClass[] {
    if (this.classes.scheme === 'custom') return this.classes.classes ?? [];
    return PRESETS.find((p) => p.scheme === this.classes.scheme)?.classes ?? [];
  }

  classesResult(): AIPlateClassesResult {
    return { ...structuredClone(this.classes), effective: structuredClone(this.effective()), presets: structuredClone(PRESETS), colors: [...PLATE_COLORS] };
  }

  setClasses(p: PlateClasses): AIPlateClassesResult {
    const bad = () => new RpcError(ErrorCode.Invalid, 'Invalid plate classes');
    if (p?.scheme === 'off' || PRESETS.some((x) => x.scheme === p?.scheme)) {
      this.classes = { scheme: p.scheme };
      return this.classesResult();
    }
    if (p?.scheme !== 'custom' || (p.classes ?? []).length > 16) throw bad();
    const ids = new Set<string>();
    const classes: PlateClass[] = [];
    for (const k of p.classes ?? []) {
      if (!/^[a-z0-9_-]{1,24}$/.test(k.id) || ids.has(k.id) || !k.name?.trim() || k.name.length > 40) throw bad();
      if ((k.colors ?? []).some((c) => !PLATE_COLORS.includes(c))) throw bad();
      const pattern = k.pattern ? normalizePattern(k.pattern) : '';
      if (k.pattern && !pattern.replace(/[?*]/g, '')) throw bad();
      if (!k.colors?.length && !pattern) throw bad();
      ids.add(k.id);
      classes.push({ id: k.id, name: k.name.trim(), ...(k.colors?.length ? { colors: [...k.colors] } : {}), ...(pattern ? { pattern } : {}) });
    }
    this.classes = { scheme: 'custom', classes };
    return this.classesResult();
  }

  search(p: AIPlatesSearchParams): AIPlatesSearchResult {
    const from = Date.parse(p?.from);
    const to = Date.parse(p?.to);
    const mode: PlateMode = (p?.plate?.mode as string) === 'near' || !p?.plate?.mode ? 'fuzzy' : p.plate.mode;
    const q = mode === 'pattern' ? normalizePattern(p?.plate?.text ?? '') : normalizePlate(p?.plate?.text ?? '');
    const enough = mode === 'all' || (mode === 'pattern' ? q.replace(/[?*]/g, '').length >= 2 : q.length >= 2);
    const limit = p?.limit ?? 50;
    if (
      !p?.channels?.length || p.channels.length > 64 || !(to > from) || to - from > MAX_RANGE || !enough ||
      !['exact', 'prefix', 'fuzzy', 'pattern', 'all'].includes(mode) ||
      (p.colors ?? []).some((c) => c !== 'unknown' && !PLATE_COLORS.includes(c)) || limit < 1 || limit > 200 ||
      (p.confidence && !['high', 'medium', 'low'].includes(p.confidence))
    ) {
      throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    }
    for (const c of p.channels) {
      if (!this.o.channelOk(c.deviceId, c.channel)) throw new RpcError(ErrorCode.NotFound, 'Camera not found');
    }
    const rank = (c: PlateConfidence) => ({ high: 3, medium: 2, low: 1, unreadable: 0 })[c];
    const min = p.confidence ? rank(p.confidence) : 1;
    const hits: PlateHit[] = [];
    const unread: PlateHit[] = [];
    const cameras: PlateCamera[] = [];
    let id = 0;
    for (const ch of p.channels) {
      const cam: PlateCamera = { deviceId: ch.deviceId, channel: ch.channel, vehicles: 0, read: 0, high: 0, readability: 'unknown' };
      const blind = ch.channel === 2;
      for (const s0 of SEEDS) {
        // A blind camera only has unreadable plates, many of them.
        const s: Seed = blind ? { ...s0, plate: '', confidence: 'unreadable', score: 0.1, alts: [] } : s0;
        const first = this.now() - s.ago * HOUR - (hash(`${ch.deviceId}:${ch.channel}`) % 600) * 1000;
        id++;
        if (first < from || first >= to) continue;
        cam.vehicles += blind ? 3 : 1;
        if (s.plate) cam.read++;
        if (s.confidence === 'high') cam.high++;
        if (!s.plate) {
          const v = drawVehicle(s);
          unread.push({ id, deviceId: ch.deviceId, channel: ch.channel, class: s.class, first: new Date(first).toISOString(), last: new Date(first + 4000).toISOString(),
            plate: '', display: '', score: s.score, confidence: 'unreadable', match: { mode, distance: 0 }, color: 'unknown', ...(v ? { vehicleJpeg: v } : {}) } as PlateHit);
          if (mode !== 'fuzzy') continue;
        }
        const alts = (s.alts ?? []).map((text) => ({ text, score: 0.25 }));
        const match = matchHit({ plate: s.plate, alts }, q, mode, Math.min(p.plate.maxDistance || 1, 2));
        if (!match) continue;
        if (rank(s.confidence) < min && !(s.confidence === 'unreadable' && !p.confidence)) continue;
        const color = blind ? 'unknown' : seedColor(s);
        if (p.colors?.length && !p.colors.includes(color)) continue;
        const cls = classify(this.effective(), color, s.plate);
        if (p.classes?.length && !p.classes.includes(cls?.id ?? 'none')) continue;
        const key = `${s.plate}|${s.class}|${blind}`;
        let pic = this.pics.get(key);
        if (!pic) {
          pic = { plate: drawPlate(s.plate, s.class === 'motorcycle', seedColor(s)), vehicle: drawVehicle(s) };
          this.pics.set(key, pic);
        }
        hits.push({
          id, deviceId: ch.deviceId, channel: ch.channel, class: s.class,
          first: new Date(first).toISOString(), last: new Date(first + 4000).toISOString(),
          plate: s.plate, display: displayPlate(s.plate, s.class === 'motorcycle'), score: s.score, confidence: s.confidence,
          ...(alts.length ? { alts } : {}), match, color,
          ...(cls ? { classId: cls.id, className: cls.name } : {}),
          ...(pic.plate ? { plateJpeg: pic.plate } : {}), ...(pic.vehicle ? { vehicleJpeg: pic.vehicle } : {}),
        });
      }
      const r = cam.vehicles;
      cam.readability = r < 10 ? 'unknown' : cam.high / r >= 0.5 ? 'good' : cam.read / r >= 0.2 ? 'partial' : 'none';
      cameras.push(cam);
    }
    hits.sort((a, b) => a.match.distance - b.match.distance || rank(b.confidence) - rank(a.confidence) || b.first.localeCompare(a.first));
    const shown = hits.slice(0, limit);
    const rest = unread.filter((u) => !shown.some((h) => h.id === u.id)).sort((a, b) => b.first.localeCompare(a.first));
    return { results: shown, cameras, unread: rest.slice(0, 100), unreadTotal: rest.length };
  }
}
