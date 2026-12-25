// Mock of the vehicle log of gates and car parks:
// one depot whose entry camera is dwh01 CH1 and exit camera dwh01 CH8, a
// small fleet list, and a day of visits that shows every state: linked by
// the same plate, linked by a look-alike (1↔7), still inside, unknown,
// unreadable, an exit never seen coming in. Every 40 s in the demo a
// vehicle comes in or goes out, so the page moves.

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type FleetVehicle, type Gate, type GateInfo, type GateWebhook, type GateWebhookStatus, type GateProblemCode, type GateStatus, type RollCallRow, type Visit, type VisitQuery, type VisitState,
} from '../types.ts';
import { displayPlate, normalizePlate, plateDistance } from '../../lib/plates.ts';
import { drawPlate, drawVehicle } from './plates.ts';
import { readXlsx, writeXlsx } from './xlsx.ts';
import { parseVehicleCells, splitDelimited } from '../../lib/gates.ts';

const MIN = 60e3;
const HOUR = 60 * MIN;
const ID_RE = /^[a-z0-9_-]{1,32}$/;
const STATES: VisitState[] = ['inside', 'out', 'exit_only', 'missed_exit', 'closed'];

interface Deps {
  /** Whether a camera exists on this computer. */
  channelOk: (deviceId: string, channel: number) => boolean;
  /** AI and plate reading on a channel, and whether it has a counting line. */
  channel: (deviceId: string, channel: number) => { ai: boolean; plates: boolean; line: boolean };
  turnOnPlates: (deviceId: string, channel: number) => void;
  emit: (n: { method: 'ai.gates.changed'; params: Record<string, never> }) => void;
  paused?: () => boolean;
}

/** Minutes before now: in, out (absent: still inside). */
interface Seed {
  plate: string;
  cls: 'car' | 'truck' | 'motorcycle' | 'bus';
  inAgo?: number;
  outAgo?: number;
  /** What the exit camera read, when not the same. */
  outRead?: string;
  state?: VisitState;
  note?: string;
}

const SEEDS: Seed[] = [
  { plate: '51F12345', cls: 'truck', inAgo: 410, outAgo: 380 },
  { plate: '51F12345', cls: 'truck', inAgo: 95, outAgo: 22, outRead: '51F72345' },
  { plate: '51C67890', cls: 'truck', inAgo: 300 },
  { plate: '51D24680', cls: 'car', inAgo: 250, outAgo: 40 },
  { plate: '30A99999', cls: 'car', inAgo: 35 },
  { plate: '', cls: 'car', inAgo: 18 },
  { plate: '29B16231', cls: 'car', outAgo: 140, state: 'exit_only' },
  { plate: '51H13579', cls: 'bus', inAgo: 60 * 30, state: 'inside' },
  { plate: '43A56789', cls: 'car', inAgo: 520, state: 'closed', note: 'Ra cổng sau, bảo vệ xác nhận' },
];

const FLEET: Omit<FleetVehicle, 'id'>[] = [
  { plate: '51F12345', name: 'Xe 05', group: 'Tải nặng' },
  { plate: '51C67890', name: 'Xe 07', group: 'Tải nặng' },
  { plate: '51D24680', name: 'Xe giám đốc', group: 'Văn phòng' },
  { plate: '51H13579', name: 'Xe đưa đón 01', group: 'Đưa đón' },
  { plate: '51G11223', name: 'Xe 09', group: 'Tải nhẹ' },
  { plate: '43A56789', name: 'Xe khách', group: 'Văn phòng' },
];

export class MockGates {
  now = () => Date.now();
  private gates: Gate[] = [];
  private fleet: FleetVehicle[] = [];
  private visits: Visit[] = [];
  private seq = 0;
  private fleetSeq = 0;
  private pics = new Map<string, string | undefined>();

  constructor(private d: Deps) {}

  private isPaused(): boolean {
    return this.d.paused?.() ?? false;
  }

  readonly handlers: Record<string, (p: any) => unknown> = {
    'ai.gates.list': () => ({ gates: this.gates.map((g) => this.info(g)), paused: this.isPaused() }),
    'ai.gates.set': (p: { gate: Gate; turnOnPlates?: boolean }) => this.setGate(p.gate, !!p.turnOnPlates),
    'ai.gates.delete': (p: { id: string }) => {
      if (!this.gates.some((g) => g.id === p?.id)) throw new RpcError(ErrorCode.NotFound, 'Not found');
      this.gates = this.gates.filter((g) => g.id !== p.id);
      this.visits = this.visits.filter((v) => v.gateId !== p.id);
      this.changed();
      return {};
    },
    'ai.gates.webhook.test': (p: { gateId?: string; webhook: GateWebhook }) => {
      const u = p?.webhook?.url ?? '';
      if (!/^https?:\/\/[^/@\s]+/.test(u)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      // The demo: an address with "fail" in it does not answer.
      return /fail/.test(u) ? { ms: 8000, error: 'Could not reach the webhook address' } : { code: 200, ms: 42 };
    },
    'ai.gates.rollcall': (p: { gateId: string; from: string; to: string }) => this.rollCall(p),
    'ai.visits.list': (p: VisitQuery & { pictures?: boolean }) => ({ visits: this.list(p).map((v) => (p.pictures ? this.withPictures(v) : { ...v })) }),
    'ai.visits.update': (p: { id: number; plate?: string; close?: boolean; note?: string }) => this.update(p),
    'ai.visits.export': (p: VisitQuery & { format?: string; labels?: string[] }) => this.export(p),
    'ai.vehicles.export': (p: { format?: string; labels?: string[]; template?: boolean }) => {
      const cols = ['plate', 'name', 'group', 'note'];
      const head = p?.labels?.length === 4 ? p.labels : cols;
      const vs = p?.template
        ? [{ plate: '51F12345', name: 'Xe 05', group: 'Tải nặng', note: '' }, { plate: '59X312345', name: 'Xe máy 01', group: 'Giao hàng', note: 'Ca sáng' }]
        : this.fleet;
      const rows = [head, ...vs.map((v) => [displayPlate(v.plate), v.name ?? '', v.group ?? '', v.note ?? ''])];
      const base = p?.template ? 'vnvr-vehicles-template' : `vnvr-vehicles-${new Date(this.now()).toISOString().slice(0, 10).replace(/-/g, '')}`;
      if (p?.format === 'xlsx') return { filename: base + '.xlsx', xlsx: writeXlsx('Vehicles', rows), rows: vs.length };
      const cell = (s: string) => (/[",\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s);
      return { filename: base + '.csv', csv: '\ufeff' + rows.map((r) => r.map(cell).join(',')).join('\n') + '\n', rows: vs.length };
    },
    'ai.vehicles.parse': async (p: { name: string; data: string }) => {
      const ext = (p?.name ?? '').toLowerCase().split('.').pop();
      if (ext === 'xls') throw new RpcError(ErrorCode.Invalid, 'Save the file as .xlsx or .csv in your spreadsheet, then pick it again');
      try {
        const cells = ext === 'xlsx' ? await readXlsx(p.data) : splitDelimited(new TextDecoder().decode(Uint8Array.from(atob(p.data), (c) => c.charCodeAt(0))));
        return parseVehicleCells(cells);
      } catch {
        throw new RpcError(ErrorCode.Invalid, 'The file could not be read as a spreadsheet');
      }
    },
    'ai.vehicles.list': (p: { query?: string }) => {
      const q = (p?.query ?? '').toLowerCase();
      const n = normalizePlate(q);
      return {
        vehicles: this.fleet
          .filter((v) => !q || (n && v.plate.includes(n)) || (v.name ?? '').toLowerCase().includes(q) || (v.group ?? '').toLowerCase().includes(q))
          .map((v) => ({ ...v })),
      };
    },
    'ai.vehicles.set': (p: { vehicles: Omit<FleetVehicle, 'id' | 'created'>[] }) => {
      if (!p?.vehicles?.length || this.fleet.length + p.vehicles.length > 5000) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      let added = 0;
      let updated = 0;
      for (const x of p.vehicles) {
        const plate = normalizePlate(x.plate ?? '');
        if (plate.length < 4 || plate.length > 12) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
        const cur = this.fleet.find((v) => v.plate === plate);
        if (cur) {
          Object.assign(cur, { name: x.name ?? '', group: x.group ?? '', note: x.note ?? '' });
          updated++;
        } else {
          this.fleet.push({ id: ++this.fleetSeq, plate, name: x.name ?? '', group: x.group ?? '', note: x.note ?? '', created: new Date(this.now()).toISOString() });
          added++;
        }
      }
      this.relink();
      this.changed();
      return { added, updated };
    },
    'ai.vehicles.delete': (p: { id: number }) => {
      if (!this.fleet.some((v) => v.id === p?.id)) throw new RpcError(ErrorCode.NotFound, 'Not found');
      this.fleet = this.fleet.filter((v) => v.id !== p.id);
      this.relink();
      this.changed();
      return {};
    },
  };

  /** The demo: one depot with an entry and an exit camera. */
  seedDemo(): void {
    const now = this.now();
    this.gates.push({
      id: 'depot', name: 'Bãi xe công ty', kind: 'depot', capacity: 40, enabled: true, alertUnknown: true, overstayHours: 24,
      lanes: [{ deviceId: 'dwh01', channel: 1, role: 'in' }, { deviceId: 'dwh01', channel: 8, role: 'out' }],
      created: new Date(now - 30 * 24 * HOUR).toISOString(),
    });
    for (const f of FLEET) this.fleet.push({ id: ++this.fleetSeq, ...f, created: new Date(now - 20 * 24 * HOUR).toISOString() });
    for (const s of SEEDS) {
      const v: Visit = {
        id: ++this.seq, gateId: 'depot', plate: s.plate, class: s.cls, confidence: s.plate ? 'high' : 'unreadable',
        state: s.state ?? (s.outAgo !== undefined ? 'out' : 'inside'),
        ...(s.inAgo !== undefined ? { inAt: new Date(now - s.inAgo * MIN).toISOString(), inDevice: 'dwh01', inChannel: 1 } : {}),
        ...(s.outAgo !== undefined ? { outAt: new Date(now - s.outAgo * MIN).toISOString(), outDevice: 'dwh01', outChannel: 8 } : {}),
        ...(s.note ? { note: s.note, closedBy: 'local' } : {}),
      };
      if (v.state === 'closed') v.outAt = new Date(now - 400 * MIN).toISOString();
      if (s.inAgo !== undefined && s.outAgo !== undefined) v.match = s.outRead ? plateDistance(s.plate, s.outRead).distance : 0;
      this.visits.push(v);
    }
    this.relink();
  }

  /** Demo traffic: a vehicle comes in or one inside goes out. */
  tick(): void {
    const g = this.gates.find((x) => x.id === 'depot' && x.enabled);
    if (!g) return;
    const now = new Date(this.now()).toISOString();
    const inside = this.visits.filter((v) => v.gateId === g.id && v.state === 'inside' && v.plate);
    if (inside.length > 3 && this.seq % 2 === 0) {
      const v = inside[this.seq % inside.length];
      Object.assign(v, { state: 'out', outAt: now, outDevice: 'dwh01', outChannel: 8, match: 0 });
      this.hook(g, 'out');
      this.seq++;
    } else {
      const known = this.fleet.filter((f) => !inside.some((v) => v.plate === f.plate));
      const plate = known.length && this.seq % 3 !== 0 ? known[this.seq % known.length].plate : `51K${String(10000 + ((this.seq * 7919) % 89999))}`;
      this.visits.push({ id: ++this.seq, gateId: g.id, plate, class: 'car', confidence: 'high', state: 'inside', inAt: now, inDevice: 'dwh01', inChannel: 1 });
      this.hook(g, 'in');
      this.relink();
    }
    this.changed();
  }

  /** The gates line of ai.status's features. */
  feature(paused: boolean): { cameras: number; running: number; problems: number } {
    const on = this.gates.filter((g) => g.enabled);
    const bad = on.filter((g) => paused || this.problems(g).length > 0).length;
    return { cameras: on.length, running: on.length - bad, problems: bad };
  }

  private changed(): void {
    this.d.emit({ method: 'ai.gates.changed', params: {} });
  }

  private relink(): void {
    for (const v of this.visits) {
      const f = v.plate ? this.fleet.find((x) => plateDistance(x.plate, v.plate).distance <= 0.31) : undefined;
      if (f) Object.assign(v, { vehicleId: f.id, vehicleName: f.name, group: f.group });
      else {
        delete v.vehicleId;
        delete v.vehicleName;
        delete v.group;
      }
    }
  }

  private problems(g: Gate): GateInfo['problems'] {
    const out: GateInfo['problems'] = [];
    for (const l of g.lanes) {
      const c = this.d.channel(l.deviceId, l.channel);
      const code: GateProblemCode | '' = !c.ai ? 'ai_off' : !c.plates ? 'plates_off' : l.role === 'both' && !c.line ? 'no_line' : '';
      if (code) out.push({ code, deviceId: l.deviceId, channel: l.channel });
    }
    return out;
  }

  private status(g: Gate): GateStatus {
    const day = new Date(this.now());
    day.setHours(0, 0, 0, 0);
    const d0 = day.toISOString();
    const vs = this.visits.filter((v) => v.gateId === g.id);
    const inside = vs.filter((v) => v.state === 'inside');
    const over = (g.overstayHours ?? 0) * HOUR;
    const last = vs.reduce((m, v) => [v.inAt ?? '', v.outAt ?? '', m].sort().at(-1)!, '');
    return {
      inside: inside.length,
      inToday: vs.filter((v) => (v.inAt ?? '') >= d0).length,
      outToday: vs.filter((v) => (v.outAt ?? '') >= d0 && v.state !== 'closed').length,
      unknownInside: inside.filter((v) => v.plate && !v.vehicleId).length,
      unread: inside.filter((v) => !v.plate).length,
      overstay: over ? inside.filter((v) => v.inAt && this.now() - Date.parse(v.inAt) > over).length : 0,
      exitOnlyToday: vs.filter((v) => v.state === 'exit_only' && (v.outAt ?? '') >= d0).length,
      ...(last ? { lastPass: last } : {}),
    };
  }

  private hooks = new Map<string, { secret: string; status: GateWebhookStatus }>();

  private info(g: Gate): GateInfo {
    const c = structuredClone(g);
    const h = this.hooks.get(g.id);
    if (c.webhook) {
      delete c.webhook.secret;
      c.webhook.hasSecret = !!h?.secret;
    }
    return { ...c, status: this.status(g), problems: this.problems(g), ...(c.webhook ? { webhookStatus: { ...(h?.status ?? { lastOk: false, sent: 0, failed: 0, pending: 0 }) } } : {}) };
  }

  /** A pass sent to the gate's webhook (the demo counts it as delivered). */
  private hook(g: Gate, ev: 'in' | 'out' | 'closed'): void {
    const w = g.webhook;
    if (!w?.enabled || (w.events?.length && !w.events.includes(ev))) return;
    const h = this.hooks.get(g.id) ?? { secret: '', status: { lastOk: false, sent: 0, failed: 0, pending: 0 } };
    const fail = /fail/.test(w.url);
    h.status = { ...h.status, lastAt: new Date(this.now()).toISOString(), lastOk: !fail, ...(fail ? { lastError: 'Could not reach the webhook address', failed: h.status.failed + 1 } : { lastCode: 200, sent: h.status.sent + 1 }) };
    if (!fail) delete h.status.lastError;
    this.hooks.set(g.id, h);
  }

  private check(g: Gate): void {
    const bad = () => new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    if (!g || !ID_RE.test(g.id ?? '') || !g.name?.trim() || g.name.length > 60 || !['depot', 'parking'].includes(g.kind)) throw bad();
    if (!g.lanes?.length || g.lanes.length > 8 || (g.capacity ?? 0) < 0 || (g.capacity ?? 0) > 100000) throw bad();
    if ((g.overstayHours ?? 0) < 0 || (g.overstayHours ?? 0) > 24 * 30) throw bad();
    const seen = new Set<string>();
    for (const l of g.lanes) {
      if (!['in', 'out', 'both'].includes(l.role)) throw bad();
      const k = `${l.deviceId}:${l.channel}`;
      if (seen.has(k)) throw bad();
      seen.add(k);
      if (!this.d.channelOk(l.deviceId, l.channel)) throw new RpcError(ErrorCode.NotFound, 'Camera not found');
    }
    for (const o of this.gates) {
      if (o.id === g.id) continue;
      if (o.lanes.some((l) => seen.has(`${l.deviceId}:${l.channel}`))) throw bad();
    }
  }

  private setGate(g: Gate, turnOn: boolean): GateInfo {
    this.check(g);
    if (!this.gates.some((x) => x.id === g.id) && this.gates.length >= 32) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    if (g.webhook) {
      const u = g.webhook.url.trim();
      if ((g.webhook.enabled || u) && (!/^https?:\/\/[^/@\s]+/.test(u) || u.length > 500)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      if (g.webhook.secret && (g.webhook.secret.length < 16 || g.webhook.secret.length > 128)) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      const h = this.hooks.get(g.id) ?? { secret: '', status: { lastOk: false, sent: 0, failed: 0, pending: 0 } };
      if (g.webhook.secret) h.secret = g.webhook.secret;
      this.hooks.set(g.id, h);
    }
    if (turnOn) for (const l of g.lanes) this.d.turnOnPlates(l.deviceId, l.channel);
    const now = new Date(this.now()).toISOString();
    const cur = this.gates.find((x) => x.id === g.id);
    const next: Gate = { ...structuredClone(g), name: g.name.trim(), created: cur?.created ?? now, updated: now };
    this.gates = cur ? this.gates.map((x) => (x.id === g.id ? next : x)) : [...this.gates, next];
    this.changed();
    return this.info(next);
  }

  private list(q: VisitQuery): Visit[] {
    if (!q?.gateId || !this.gates.some((g) => g.id === q.gateId)) throw new RpcError(ErrorCode.NotFound, 'Not found');
    if ((q.limit ?? 100) < 1 || (q.limit ?? 100) > 50000 || (q.states ?? []).some((s) => !STATES.includes(s))) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    const want = normalizePlate(q.plate ?? '');
    return this.visits
      .filter((v) => v.gateId === q.gateId)
      .filter((v) => {
        if (q.inside) return v.state === 'inside';
        const t = v.inAt ?? v.outAt ?? '';
        const end = v.outAt ?? v.inAt ?? '';
        return (!q.from || end >= q.from) && (!q.to || t < q.to);
      })
      .filter((v) => !q.states?.length || q.states.includes(v.state))
      .filter((v) => !q.unknown || (v.plate && !v.vehicleId))
      .filter((v) => !want || (v.plate && plateDistance(want, v.plate).distance <= 1))
      .sort((a, b) => (b.inAt ?? b.outAt ?? '').localeCompare(a.inAt ?? a.outAt ?? ''))
      .slice(0, q.limit ?? 100)
      .map((v) => ({ ...v }));
  }

  private pic(kind: 'plate' | 'vehicle', text: string, cls: string): string | undefined {
    const k = `${kind}|${text}|${cls}`;
    if (!this.pics.has(k)) {
      this.pics.set(k, kind === 'plate' ? drawPlate(text, cls === 'motorcycle', cls === 'truck' || cls === 'bus' ? 'yellow' : 'white')
        : drawVehicle({ plate: text, class: cls as 'car', confidence: 'high', score: 1, ago: text.length }));
    }
    return this.pics.get(k);
  }

  private withPictures(v: Visit): Visit {
    const cls = v.class ?? 'car';
    const out = { ...v };
    const seed = SEEDS.find((s) => s.plate === v.plate && s.outRead);
    if (v.inAt && v.state !== 'exit_only') {
      out.inPlateJpeg = this.pic('plate', v.plate, cls);
      out.inVehicleJpeg = this.pic('vehicle', v.plate, cls);
    }
    if (v.outAt && v.state !== 'closed') {
      const read = v.match ? (seed?.outRead ?? v.plate) : v.plate;
      out.outPlateJpeg = this.pic('plate', read, cls);
      out.outVehicleJpeg = this.pic('vehicle', v.plate, cls);
    }
    return out;
  }

  private update(p: { id: number; plate?: string; close?: boolean; note?: string }): Visit {
    const v = this.visits.find((x) => x.id === p?.id);
    if (!v) throw new RpcError(ErrorCode.NotFound, 'Not found');
    if (!!p.close === !!p.plate) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    if (p.close) {
      if (v.state !== 'inside' || (p.note ?? '').length > 200) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      Object.assign(v, { state: 'closed', outAt: new Date(this.now()).toISOString(), note: p.note ?? '', closedBy: 'local' });
      const g = this.gates.find((x) => x.id === v.gateId);
      if (g) this.hook(g, 'closed');
    } else {
      const plate = normalizePlate(p.plate!);
      if (plate.length < 4 || plate.length > 12) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
      v.plate = plate;
      if (v.confidence === 'unreadable') v.confidence = 'high';
      this.relink();
    }
    this.changed();
    return { ...v };
  }

  private export(p: VisitQuery & { format?: string; labels?: string[]; words?: Record<string, string> }): { filename: string; csv?: string; xlsx?: string; rows: number } {
    const vs = this.list({ ...p, limit: p.limit ?? 50000 });
    const cell = (s: string) => {
      const x = /^[=+\-@\t\r]/.test(s) ? `'${s}` : s;
      return /[",\n]/.test(x) ? `"${x.replace(/"/g, '""')}"` : x;
    };
    const at = (s?: string) => (s ? new Date(s).toLocaleString('sv-SE').slice(0, 19) : '');
    const rows = [['id', 'plate', 'vehicle', 'group', 'class', 'in', 'in_camera', 'out', 'out_camera', 'minutes', 'state', 'match', 'note']];
    for (const v of vs) {
      const mins = v.inAt && v.outAt ? String(Math.floor((Date.parse(v.outAt) - Date.parse(v.inAt)) / MIN)) : '';
      rows.push([String(v.id), v.plate ? displayPlate(v.plate, v.class === 'motorcycle') : '', v.vehicleName ?? '', v.group ?? '', v.class ?? '',
        at(v.inAt), v.inChannel ? `CH${v.inChannel}` : '', at(v.outAt), v.outChannel ? `CH${v.outChannel}` : '', mins, v.state, String(v.match ?? 0), v.note ?? '']);
    }
    const stamp = new Date(this.now()).toISOString().slice(0, 16).replace(/[-:]/g, '').replace('T', '-');
    if (p.format === 'xlsx') {
      if (p.labels?.length === rows[0].length) rows[0] = p.labels;
      const typed = rows.map((r, i) => (i === 0 ? r : r.map((c, j) => ((j === 0 || j === 9 || j === 11) && c !== '' ? Number(c) : (j === 4 || j === 10) ? (p.words?.[c] ?? c) : c))));
      return { filename: `vnvr-${p.gateId}-${stamp}.xlsx`, xlsx: writeXlsx(this.gates.find((g) => g.id === p.gateId)?.name ?? 'Log', typed), rows: vs.length };
    }
    return { filename: `vnvr-${p.gateId}-${stamp}.csv`, csv: '\ufeff' + rows.map((r) => r.map(cell).join(',')).join('\n') + '\n', rows: vs.length };
  }

  private rollCall(p: { gateId: string; from: string; to: string }): { vehicles: RollCallRow[] } {
    if (!this.gates.some((g) => g.id === p?.gateId)) throw new RpcError(ErrorCode.NotFound, 'Not found');
    if (!(Date.parse(p.to) > Date.parse(p.from))) throw new RpcError(ErrorCode.Invalid, 'Invalid parameters');
    const vs = this.visits.filter((v) => v.gateId === p.gateId);
    return {
      vehicles: this.fleet.map((f) => {
        const mine = vs.filter((v) => v.vehicleId === f.id);
        const inRange = mine.filter((v) => (v.inAt && v.inAt >= p.from && v.inAt < p.to) || (v.outAt && v.outAt >= p.from && v.outAt < p.to));
        const firstIn = inRange.map((v) => v.inAt ?? '').filter(Boolean).sort()[0];
        const lastOut = inRange.map((v) => v.outAt ?? '').filter(Boolean).sort().at(-1);
        return { vehicle: { ...f }, inside: mine.some((v) => v.state === 'inside'), visits: inRange.length, ...(firstIn ? { firstIn } : {}), ...(lastOut ? { lastOut } : {}) };
      }),
    };
  }
}
