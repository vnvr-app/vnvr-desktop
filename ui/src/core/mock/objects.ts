// Mock of ai.objects.list: people and vehicles that went past each camera,
// with the colours a street in Vietnam would give (many white, black and
// grey cars; black and blue trousers), "unknown" at night on cameras in
// infrared, and a tiny thumb painted in the object's colours. The same
// objects every time (seeded by camera and hour), newest first.

import { RpcError } from '../client.ts';
import { ErrorCode, type AIConfidence, type AIObject, type AIObjectsListParams, type AIObjectsPage, type ColorName, type ObjectDir } from '../types.ts';

const HOUR = 3600e3;
const MAX_RANGE = 31 * 24 * HOUR;
/** The cameras are in Vietnam: local time is UTC+7. */
const LOCAL = 7 * HOUR;

type Pick<T> = [T, number][];

/** Objects per hour of each class on one camera, at the busiest hour. */
const BASE: Record<string, number> = { motorbike: 7, car: 3, person: 4, truck: 0.5, bus: 0.2, bicycle: 0.6 };

const VEHICLE: Pick<ColorName> = [['white', 30], ['black', 20], ['grey', 18], ['red', 8], ['blue', 8], ['brown', 5], ['yellow', 3], ['green', 3], ['orange', 2], ['purple', 3]];
const BIKE: Pick<ColorName> = [['black', 30], ['red', 17], ['white', 15], ['grey', 12], ['blue', 12], ['brown', 5], ['yellow', 3], ['green', 3], ['orange', 2], ['purple', 1]];
const BIG: Pick<ColorName> = [['white', 30], ['blue', 20], ['yellow', 15], ['green', 10], ['red', 10], ['grey', 10], ['orange', 5]];
const UPPER: Pick<ColorName> = [['white', 25], ['black', 20], ['blue', 14], ['grey', 12], ['red', 8], ['yellow', 5], ['green', 5], ['purple', 5], ['orange', 3], ['brown', 3]];
const LOWER: Pick<ColorName> = [['black', 40], ['blue', 30], ['grey', 12], ['brown', 8], ['white', 5], ['green', 3], ['red', 2]];
const DIRS: Pick<ObjectDir> = [['in', 40], ['out', 40], ['pass', 20]];
const CONF: Pick<AIConfidence> = [['high', 55], ['medium', 30], ['low', 15]];

const SWATCH: Record<ColorName | 'unknown', [number, number, number]> = {
  white: [236, 236, 236], black: [30, 30, 32], grey: [150, 152, 156], red: [190, 30, 35], orange: [235, 130, 30],
  yellow: [240, 205, 40], green: [40, 140, 60], blue: [35, 80, 180], brown: [120, 80, 45], purple: [140, 60, 150], unknown: [110, 110, 110],
};

function hash(s: string): number {
  let h = 2166136261;
  for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 16777619);
  return (h >>> 0) / 4294967296;
}

function pick<T>(p: Pick<T>, r: number): T {
  const total = p.reduce((n, [, w]) => n + w, 0);
  let x = r * total;
  for (const [v, w] of p) {
    if ((x -= w) < 0) return v;
  }
  return p[p.length - 1][0];
}

/** A 1×2 GIF: top and bottom colour (base64). Browsers stretch it into a swatch. */
export function swatch(top: ColorName | 'unknown', bottom: ColorName | 'unknown'): string {
  const [a, b] = [SWATCH[top], SWATCH[bottom]];
  const bytes = [
    0x47, 0x49, 0x46, 0x38, 0x39, 0x61, 1, 0, 2, 0, 0x80, 0, 0, ...a, ...b,
    0x2c, 0, 0, 0, 0, 1, 0, 2, 0, 0, 2, 2, 0x44, 0x0a, 0, 0x3b,
  ];
  return btoa(String.fromCharCode(...bytes));
}

/** 0.05 at night, peaks around 07:30 and 17:00. */
function rush(localHour: number): number {
  const peak = (c: number, w: number) => Math.exp(-((localHour - c) ** 2) / (2 * w * w));
  return 0.05 + 0.9 * peak(7.5, 1.2) + 1.1 * peak(17, 1.5) + 0.35 * peak(12, 2.5);
}

const RANK: Record<string, number> = { high: 3, medium: 2, low: 1 };
const VALID_COLORS = new Set<string>([...Object.keys(SWATCH)]);

export class MockObjects {
  now = () => Date.now();

  constructor(private o: { channelOk: (deviceId: string, channel: number) => boolean }) {}

  /** The objects of one camera in one hour (ids are unique per camera index and hour). */
  private hour(h: number, deviceId: string, channel: number, ci: number): AIObject[] {
    const localHour = new Date(h + LOCAL).getUTCHours();
    const night = localHour >= 19 || localHour < 6;
    const infrared = night && hash(`${deviceId}:${channel}:ir`) < 0.6;
    const out: AIObject[] = [];
    let i = 0;
    for (const cls of Object.keys(BASE)) {
      const n = Math.round(BASE[cls] * rush(localHour) * (0.6 + 0.8 * hash(`${deviceId}:${channel}:${cls}:${h}`)));
      for (let k = 0; k < n; k++, i++) {
        const r = (what: string) => hash(`${deviceId}:${channel}:${h}:${cls}:${k}:${what}`);
        const first = h + Math.floor(r('t') * HOUR);
        const person = cls === 'person';
        let color: ColorName | 'unknown' = pick(person ? UPPER : cls === 'motorbike' || cls === 'bicycle' ? BIKE : cls === 'car' ? VEHICLE : BIG, r('c'));
        let color2: ColorName | 'unknown' | undefined = person ? pick(LOWER, r('c2')) : undefined;
        let confidence = pick(CONF, r('q'));
        if (cls === 'motorbike' && confidence === 'high') confidence = 'medium';
        if (infrared) {
          color = 'unknown';
          if (person) color2 = 'unknown';
          confidence = 'low';
        }
        out.push({
          id: (Math.floor(h / HOUR) % 1e6) * 1e5 + ci * 1000 + i,
          deviceId, channel, kind: person ? 'person' : 'vehicle', class: cls,
          first: new Date(first).toISOString(), last: new Date(first + (3 + Math.floor(r('d') * 12)) * 1000).toISOString(),
          dir: pick(DIRS, r('dir')), score: Math.round((0.55 + 0.4 * r('s')) * 100) / 100,
          color, color2, confidence, thumb: swatch(color, color2 ?? color),
        });
      }
    }
    return out;
  }

  list(p: AIObjectsListParams): AIObjectsPage {
    const from = Date.parse(p?.from);
    const toAsked = Date.parse(p?.to);
    const limit = p?.limit ?? 50;
    const bad =
      !p?.channels?.length || p.channels.length > 64 || !(toAsked > from) || toAsked - from > MAX_RANGE || !(limit >= 1 && limit <= 100) ||
      [...(p.colors ?? []), ...(p.colors2 ?? [])].some((c) => !VALID_COLORS.has(c)) ||
      (p.dirs ?? []).some((d) => d !== 'in' && d !== 'out' && d !== 'pass') ||
      (p.confidence !== undefined && !RANK[p.confidence]) ||
      (p.cursor !== undefined && !/^\d+\.\d+$/.test(p.cursor));
    if (bad) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    for (const c of p.channels) {
      if (!this.o.channelOk(c.deviceId, c.channel)) throw new RpcError(ErrorCode.NotFound, 'Camera not found');
    }
    const classes = p.classes?.map((c) => (c === 'motorcycle' ? 'motorbike' : c));
    const [ct, cid] = p.cursor ? p.cursor.split('.').map(Number) : [Infinity, Infinity];
    // White also finds silver vehicles and the other way round (marked near), unless exactColor.
    const near = p.exactColor ? [] : (p.colors ?? []).flatMap((c) => (c === 'white' ? ['grey'] : c === 'grey' ? ['white'] : [])).filter((c) => !p.colors!.includes(c as never));
    const colourOk = (o: AIObject) =>
      !p.colors?.length || (o.color !== undefined && (p.colors.includes(o.color) || (o.kind === 'vehicle' && near.includes(o.color))));
    const keep = (o: AIObject) =>
      (!p.kinds?.length || p.kinds.includes(o.kind)) &&
      (!classes?.length || classes.includes(o.class)) &&
      colourOk(o) &&
      (!p.colors2?.length || (o.color2 !== undefined && p.colors2.includes(o.color2))) &&
      (!p.dirs?.length || p.dirs.includes(o.dir)) &&
      (!p.confidence || (RANK[o.confidence ?? ''] ?? 0) >= RANK[p.confidence]) &&
      Date.parse(o.first) >= from && Date.parse(o.first) < toAsked;
    const to = Math.min(toAsked, this.now());
    const found: AIObject[] = [];
    for (let h = Math.floor((to - 1) / HOUR) * HOUR; h >= Math.floor(from / HOUR) * HOUR && found.length <= limit; h -= HOUR) {
      const all = p.channels.flatMap((c, ci) => this.hour(h, c.deviceId, c.channel, ci));
      all.sort((a, b) => Date.parse(b.first) - Date.parse(a.first) || b.id - a.id);
      for (const o of all) {
        const t = Date.parse(o.first);
        if (t > ct || (t === ct && o.id >= cid) || t > to || !keep(o)) continue;
        found.push(near.length && o.color && !p.colors!.includes(o.color) ? { ...o, near: true } : o);
      }
    }
    if (found.length <= limit) return { objects: found };
    const objects = found.slice(0, limit);
    const last = objects[objects.length - 1];
    return { objects, next: `${Date.parse(last.first)}.${last.id}` };
  }
}
