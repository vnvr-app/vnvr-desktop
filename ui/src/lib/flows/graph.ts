// The drawing of a scenario: what a block's outputs are, how wires run, where
// blocks go when tidied, and the edits a user makes. No words and no DOM; the
// core (internal/flows) checks the same rules again when a scenario is saved.
import type { Flow, FlowCfg, FlowEdge, FlowNode, FlowNodeType, FlowProblem, FlowStep } from '../../core/types.ts';

interface Shape {
  ports: string[];
  /** It can start a run. */
  event?: boolean;
  /** It may also stand further down. */
  check?: boolean;
  action?: boolean;
  /** The output the story goes on from. */
  main?: string;
}
const out = ['out'], yes = ['yes'], yn = ['yes', 'no'];
export const SHAPES: Record<FlowNodeType, Shape> = {
  start: { ports: out },
  see: { ports: yn, event: true, check: true },
  behave: { ports: yes, event: true },
  plate: { ports: yes, event: true },
  device: { ports: yes, event: true },
  clock: { ports: yes, event: true },
  call: { ports: yes, event: true },
  face: { ports: ['known', 'stranger', 'unsure'], check: true, main: 'stranger' },
  ask: { ports: ['yes', 'no', 'unsure'], check: true },
  list: { ports: yn, check: true, main: 'no' },
  hours: { ports: yn, check: true },
  once: { ports: yn, check: true },
  snap: { ports: out },
  zalo: { ports: out, action: true },
  tele: { ports: out, action: true },
  zchat: { ports: out, action: true },
  notice: { ports: out, action: true },
  hook: { ports: out, action: true },
  mark: { ports: out, action: true },
  speak: { ports: out, action: true },
  http: { ports: yn, check: true, action: true },
  python: { ports: yn, check: true, action: true },
  cond: { ports: yn, check: true },
  wait: { ports: out },
  end: { ports: [] },
};
export const MAX_NODES = 60;
export const MAX_EDGES = 120;
export const MAX_FLOWS = 50;

export type Graph = Pick<Flow, 'nodes' | 'edges'>;
export interface Point {
  x: number;
  y: number;
}
/** Height of a drawn block. */
export type HeightOf = (n: FlowNode) => number;

export const WIDTH = 280;
export const END_WIDTH = 140;
export const widthOf = (n: FlowNode) => (n.type === 'end' ? END_WIDTH : WIDTH);

export const nodeOf = (g: Graph, id: string) => g.nodes.find((n) => n.id === id);
export const startOf = (g: Graph) => g.nodes.find((n) => n.type === 'start')!;
/** The block stands right after Start. */
export const isFirst = (g: Graph, id: string) => {
  const s = startOf(g).id;
  return g.edges.some((e) => e.from === s && e.to === id);
};
/** A detection right after Start is the event itself, not a question. */
export const portsOf = (g: Graph, n: FlowNode): string[] => (n.type === 'see' && isFirst(g, n.id) ? yes : SHAPES[n.type].ports);
export const mainPort = (g: Graph, n: FlowNode) => {
  const ps = portsOf(g, n), m = SHAPES[n.type].main;
  return m && ps.includes(m) ? m : ps[0];
};
const from = (g: Graph, id: string, port?: string) => g.edges.filter((e) => e.from === id && (port === undefined || e.port === port));

let seq = 0;
export const newId = () => `${Date.now().toString(36)}${(seq++).toString(36)}`;

export function emptyFlow(name: string, icon: string, cfg: FlowCfg): Flow {
  return { id: '', name, icon, on: false, nodes: [{ id: newId(), type: 'start', x: 0, y: 0, cfg }], edges: [] };
}

// ---- edits: each changes g in place ----

export function loops(g: Graph, a: string, b: string): boolean {
  const seen = new Set<string>(), todo = [b];
  while (todo.length) {
    const x = todo.pop()!;
    if (x === a) return true;
    if (seen.has(x)) continue;
    seen.add(x);
    for (const e of from(g, x)) todo.push(e.to);
  }
  return false;
}

/** Joins an output to a block; the reason when it may not be. */
export function connect(g: Graph, a: string, port: string, b: string): 'ok' | 'same' | 'loop' | 'full' {
  const to = nodeOf(g, b);
  if (a === b || !to || to.type === 'start' || g.edges.some((e) => e.from === a && e.port === port && e.to === b)) return 'same';
  if (loops(g, a, b)) return 'loop';
  if (g.edges.length >= MAX_EDGES) return 'full';
  g.edges.push({ id: newId(), from: a, port, to: b });
  return 'ok';
}

/** Puts a block into the middle of a wire. */
export function insertInto(g: Graph, edgeId: string, n: FlowNode): void {
  const e = g.edges.find((x) => x.id === edgeId);
  if (!e) return;
  g.edges.splice(g.edges.indexOf(e), 1, { id: newId(), from: e.from, port: e.port, to: n.id });
  const p = mainPort(g, n);
  if (p) g.edges.push({ id: newId(), from: n.id, port: p, to: e.to });
  prune(g);
}

/** Drops wires whose output is gone: a detection moved to first place has no "no". */
export function prune(g: Graph): void {
  g.edges = g.edges.filter((e) => {
    const n = nodeOf(g, e.from);
    return n && nodeOf(g, e.to) && portsOf(g, n).includes(e.port);
  });
}

/** Takes a block out and closes the gap; branches only it led to go with it. */
export function removeNode(g: Graph, id: string): void {
  const n = nodeOf(g, id);
  if (!n || n.type === 'start') return;
  const ins = g.edges.filter((e) => e.to === id), outs = from(g, id), m = mainPort(g, n);
  const main = outs.filter((e) => e.port === m), keep = main.length ? main : outs.slice(0, 1);
  g.nodes = g.nodes.filter((x) => x.id !== id);
  g.edges = g.edges.filter((e) => e.from !== id && e.to !== id);
  for (const i of ins) for (const o of keep)
    if (!g.edges.some((e) => e.from === i.from && e.port === i.port && e.to === o.to)) g.edges.push({ id: newId(), from: i.from, port: i.port, to: o.to });
  const gone = outs.map((o) => o.to);
  while (gone.length) {
    const t = gone.pop()!;
    if (!nodeOf(g, t) || g.edges.some((e) => e.to === t)) continue;
    gone.push(...from(g, t).map((e) => e.to));
    g.nodes = g.nodes.filter((x) => x.id !== t);
    g.edges = g.edges.filter((e) => e.from !== t);
  }
  prune(g);
}

/** Gives every open branch its own End. */
export function closeBranches(g: Graph): void {
  for (const n of [...g.nodes]) {
    if (n.type === 'start') continue;
    for (const p of portsOf(g, n)) {
      if (from(g, n.id, p).length || g.nodes.length >= MAX_NODES) continue;
      const end: FlowNode = { id: newId(), type: 'end', x: n.x, y: n.y + 100, cfg: {} };
      g.nodes.push(end);
      g.edges.push({ id: newId(), from: n.id, port: p, to: end.id });
    }
  }
}

export type Spot = { edge: string } | { from: string; port: string };
/** Where a clicked palette block goes: after the chosen block, else the first open branch. */
export function nextSpot(g: Graph, sel: string | null): Spot {
  const open = (n: FlowNode): Spot | undefined => {
    const p = portsOf(g, n).find((q) => !from(g, n.id, q).length);
    return p ? { from: n.id, port: p } : undefined;
  };
  const s = sel ? nodeOf(g, sel) : undefined;
  if (s) {
    const o = open(s);
    if (o) return o;
    const e = from(g, s.id)[0];
    if (e) return { edge: e.id };
  }
  for (const n of g.nodes) {
    const o = open(n);
    if (o) return o;
  }
  const e = g.edges.find((x) => nodeOf(g, x.to)?.type === 'end');
  return e ? { edge: e.id } : { from: startOf(g).id, port: 'out' };
}

// ---- layout ----

/** Top-down: each branch gets its own column, a block sits over what follows it. */
export function tidy(g: Graph, h: HeightOf): void {
  const start = startOf(g), depth: Record<string, number> = {}, owner: Record<string, string> = {};
  const kids = (n: FlowNode) => {
    const ps = portsOf(g, n);
    return from(g, n.id).sort((a, b) => ps.indexOf(a.port) - ps.indexOf(b.port));
  };
  const deep = (n: FlowNode, d: number) => {
    if ((depth[n.id] ?? -1) >= d) return;
    depth[n.id] = d;
    for (const e of kids(n)) {
      if (d + 1 > (depth[e.to] ?? -1)) owner[e.to] = n.id;
      deep(nodeOf(g, e.to)!, d + 1);
    }
  };
  deep(start, 0);
  const GAP = 36, dx: Record<string, number> = {};
  type Rows = Record<number, [number, number]>;
  // Packed row by row, so a short branch tucks in beside a deep one.
  const place = (n: FlowNode): Rows => {
    const ch = [...new Set(kids(n).map((e) => e.to))].filter((id) => owner[id] === n.id);
    const rows: Rows = {}, at: number[] = [];
    for (const id of ch) {
      const sub = place(nodeOf(g, id)!);
      let d = at.length ? at[at.length - 1]! + 90 : 0;
      for (const r in sub) if (rows[r]) d = Math.max(d, rows[r]![1] + GAP - sub[r]![0]);
      at.push(d);
      dx[id] = d;
      for (const r in sub) rows[r] = [Math.min(rows[r]?.[0] ?? Infinity, sub[r]![0] + d), Math.max(rows[r]?.[1] ?? -Infinity, sub[r]![1] + d)];
    }
    const mid = at.length ? (at[0]! + at[at.length - 1]!) / 2 : 0;
    for (const id of ch) dx[id]! -= mid;
    for (const r in rows) rows[r] = [rows[r]![0] - mid, rows[r]![1] - mid];
    const w = widthOf(n) / 2;
    rows[depth[n.id]!] = [-w, w];
    return rows;
  };
  const ext = place(start);
  const done = g.nodes.filter((n) => depth[n.id] !== undefined).sort((a, b) => depth[a.id]! - depth[b.id]!);
  start.x = 0;
  for (const n of done) if (n !== start) n.x = nodeOf(g, owner[n.id]!)!.x + dx[n.id]!;
  let y = 0;
  for (let d = 0; d <= Math.max(...done.map((n) => depth[n.id]!)); d++) {
    const row = done.filter((n) => depth[n.id] === d);
    for (const n of row) n.y = y;
    y += Math.max(...row.map(h)) + (row.some((n) => portsOf(g, n).length > 1) ? 74 : 46);
  }
  // What is not joined yet waits on the right.
  const right = Math.max(...Object.values(ext).map((r) => r[1]));
  y = 0;
  for (const n of g.nodes) {
    if (depth[n.id] !== undefined) continue;
    n.x = right + 60 + WIDTH / 2;
    n.y = y;
    y += h(n) + 60;
  }
}

/** Makes room below a block that grew over the one it leads to. */
export function spread(g: Graph, h: HeightOf): void {
  for (const n of [...g.nodes].sort((a, b) => a.y - b.y))
    for (const e of from(g, n.id)) {
      const to = nodeOf(g, e.to)!, need = n.y + h(n) + 30 - to.y;
      if (to.y <= n.y || need <= 0 || Math.abs(to.x - n.x) >= (widthOf(to) + widthOf(n)) / 2) continue;
      const y = to.y;
      for (const x of g.nodes) if (x.y >= y) x.y += need;
    }
}

export type Curve = [Point, Point, Point, Point];
export function portPos(g: Graph, n: FlowNode, port: string, h: HeightOf): Point {
  const ps = portsOf(g, n), i = Math.max(0, ps.indexOf(port)), w = widthOf(n);
  return { x: n.x - w / 2 + (w * (i + 0.5)) / Math.max(1, ps.length), y: n.y + h(n) };
}
export function curve(a: Point, b: Point): Curve {
  const d = Math.max(26, Math.min(90, Math.abs(b.y - a.y) / 2));
  return [a, { x: a.x, y: a.y + d }, { x: b.x, y: b.y - d }, b];
}
export const pathD = ([a, b, c, d]: Curve) => `M${a.x},${a.y} C${b.x},${b.y} ${c.x},${c.y} ${d.x},${d.y}`;
function at([a, b, c, d]: Curve, t: number): Point {
  const u = 1 - t, k = [u * u * u, 3 * u * u * t, 3 * u * t * t, t * t * t] as const;
  return { x: a.x * k[0] + b.x * k[1] + c.x * k[2] + d.x * k[3], y: a.y * k[0] + b.y * k[1] + c.y * k[2] + d.y * k[3] };
}
/** One curve, or three when it goes around blocks in its way. */
export function route(g: Graph, e: FlowEdge, h: HeightOf): Curve[] {
  const n = nodeOf(g, e.from), t = nodeOf(g, e.to);
  if (!n || !t) return [];
  const a = portPos(g, n, e.port, h), b = { x: t.x, y: t.y }, c = curve(a, b);
  const hit = g.nodes.filter((x) => {
    if (x.id === e.from || x.id === e.to) return false;
    const w = widthOf(x) / 2 + 4, y1 = x.y + h(x) + 4;
    for (let i = 0.05; i < 1; i += 0.05) {
      const q = at(c, i);
      if (Math.abs(q.x - x.x) < w && q.y > x.y - 4 && q.y < y1) return true;
    }
    return false;
  });
  if (!hit.length || b.y < a.y) return [c];
  const l = Math.min(...hit.map((x) => x.x - widthOf(x) / 2)) - 18, r = Math.max(...hit.map((x) => x.x + widthOf(x) / 2)) + 18;
  const x = Math.abs(a.x - l) <= Math.abs(a.x - r) ? l : r;
  const p = { x, y: Math.min(...hit.map((k) => k.y)) + 6 }, q = { x, y: Math.max(...hit.map((k) => k.y + h(k))) - 6 };
  return [curve(a, p), [p, p, q, q], curve(q, b)];
}
export function along(cs: Curve[], t: number): Point {
  const i = Math.min(cs.length - 1, Math.floor(t * cs.length));
  return at(cs[i]!, t * cs.length - i);
}
/** The wire nearest to p, within 44. */
export function edgeAt(g: Graph, p: Point, h: HeightOf, skip?: string): string | null {
  let best: string | null = null, bd = 44;
  for (const e of g.edges) {
    if (e.from === skip || e.to === skip) continue;
    const cs = route(g, e, h);
    if (!cs.length) continue;
    for (let i = 0.05; i < 1; i += 0.05) {
      const q = along(cs, i), d = Math.hypot(q.x - p.x, q.y - p.y);
      if (d < bd) [bd, best] = [d, e.id];
    }
  }
  return best;
}

// ---- a run on the drawing ----

/** The wires a run went along. */
export function ranEdges(g: Graph, steps: readonly FlowStep[]): Set<string> {
  const port = new Map(steps.map((s) => [s.node, s.port])), s = startOf(g).id;
  return new Set(g.edges.filter((e) => port.has(e.to) && (e.from === s ? e.to === steps[0]?.node : port.has(e.from) && port.get(e.from) === e.port)).map((e) => e.id));
}

// ---- what is wrong: Problems of the core, while drawing ----

const blank = (s: string | undefined) => !s?.trim();
export function missingField(n: FlowNode): string {
  const c = n.cfg, t = n.type;
  if (t === 'see' && blank(c.class)) return 'class';
  if (t === 'behave' && blank(c.rule)) return 'rule';
  if (t === 'ask' && blank(c.service)) return 'service';
  if (t === 'ask' && blank(c.question)) return 'question';
  if (t === 'hours' && (!c.from || !c.to)) return 'from';
  if (t === 'zchat' && blank(c.identity)) return 'identity';
  if ((t === 'zalo' || t === 'tele' || t === 'zchat' || (t === 'start' && c.alarm)) && !c.chats?.length) return 'chats';
  if ((t === 'zalo' || t === 'tele' || t === 'zchat' || t === 'notice' || t === 'speak') && blank(c.text)) return 'text';
  if ((t === 'hook' || t === 'http' || (t === 'speak' && c.where === 'remote')) && blank(c.url)) return 'url';
  if (t === 'python' && blank(c.code)) return 'code';
  if (t === 'python' && c.internet && !c.hosts?.length) return 'hosts';
  if (t === 'call' && blank(c.key)) return 'key';
  if (t === 'mark' && blank(c.label)) return 'label';
  if (t === 'cond' && blank(c.value) && c.op !== 'empty' && c.op !== 'filled') return 'value';
  return '';
}
/** As tokenRE of the core: {reply.data.0.name} is one value inside an answer. */
const TOKEN = /\{(camera|time|person|plate|answer|status|picture|(?:reply|data)(?:\.[^{}"\\\r\n]{1,200})?)\}/g;
/** The names of the values a text holds, each once. */
export const tokensIn = (s: string): string[] => [...new Set([...s.matchAll(TOKEN)].map((m) => m[1]!.split('.')[0]!))];
/** The body of an API block cannot be JSON, whatever is filled in. */
export function badJson(n: Pick<FlowNode, 'type' | 'cfg'>): boolean {
  const c = n.cfg;
  if (n.type !== 'http' || c.body !== 'json' || (c.method ?? 'GET') === 'GET') return false;
  try {
    JSON.parse((c.raw ?? '').replace(TOKEN, '0'));
    return false;
  } catch {
    return true;
  }
}
/** The parts of a block that may hold {plate} and the others. */
function texts(n: Pick<FlowNode, 'type' | 'cfg'>): string {
  const c = n.cfg;
  if (n.type === 'cond') return `{${c.left ?? ''}}`;
  if (n.type === 'python') return (c.fields ?? []).map((p) => p.value).join('\n');
  if (n.type !== 'http') return SHAPES[n.type].action ? (c.text ?? '') : '';
  const sends = (c.method ?? 'GET') !== 'GET', form = c.body === 'form' || c.body === 'multi';
  return [c.url, ...[...(c.query ?? []), ...(c.headers ?? []), ...(sends && form ? (c.fields ?? []) : [])].map((p) => p.value), sends && c.body && !form ? c.raw : ''].join('\n');
}
export const requestText = texts;
/** The nearest block before id that gives this value. */
export function sourceOf(g: Graph, id: string, kind: 'reply' | 'data'): string | undefined {
  const types = kind === 'reply' ? ['http', 'python'] : ['call'], seen = new Set([id]);
  for (let level = [id]; level.length; ) {
    level = [...new Set(g.edges.filter((e) => level.includes(e.to)).map((e) => e.from))].filter((x) => !seen.has(x));
    level.forEach((x) => seen.add(x));
    const hit = level.find((x) => types.includes(nodeOf(g, x)?.type ?? '') && !nodeOf(g, x)!.off);
    if (hit) return hit;
  }
  return undefined;
}
export function problems(g: Graph): FlowProblem[] {
  const res: FlowProblem[] = [], s = startOf(g), reach = new Set<string>();
  const walk = (id: string) => {
    if (reach.has(id)) return;
    reach.add(id);
    const ps = portsOf(g, nodeOf(g, id)!);
    for (const e of from(g, id)) if (ps.includes(e.port)) walk(e.to);
  };
  walk(s.id);
  const cams = s.cfg.cams?.length ?? 0;
  if (!cams) res.push({ node: s.id, code: 'no_camera' });
  const told = missingField(s);
  if (told) res.push({ node: s.id, code: 'empty', field: told });
  const firsts = from(g, s.id).map((e) => nodeOf(g, e.to)!);
  if (!firsts.length) res.push({ node: s.id, code: 'no_event' });
  else if (firsts.every((n) => n.off)) res.push({ node: firsts[0]!.id, code: 'event_off' });
  let acts = false;
  for (const n of g.nodes) {
    if (n.type === 'start') continue;
    const b = SHAPES[n.type];
    if (!reach.has(n.id)) {
      res.push({ node: n.id, code: 'unreachable' });
      continue;
    }
    acts ||= !!b.action && !n.off;
    const first = isFirst(g, n.id);
    if (first && !b.event) res.push({ node: n.id, code: 'not_an_event' });
    if (b.event && (!b.check || first) && g.edges.some((e) => e.to === n.id && e.from !== s.id)) res.push({ node: n.id, code: 'event_inside' });
    const k = missingField(n);
    if (k && !n.off) res.push({ node: n.id, code: 'empty', field: k });
    if (!n.off && badJson(n)) res.push({ node: n.id, code: 'bad_json', field: 'raw' });
    if (!n.off && n.cfg.zone && cams > 1 && (n.type === 'see' || n.type === 'behave')) res.push({ node: n.id, code: 'zone_many_cameras', field: 'zone' });
    for (const p of portsOf(g, n)) if (!from(g, n.id, p).length) res.push({ node: n.id, code: 'open_branch', port: p, warning: true });
  }
  if (!acts) res.push({ code: 'no_action' });
  return res;
}

/** Whether a Start block keeps the scenario from starting by itself at this time of day. */
export function outsideHours(c: FlowCfg, now: Date): boolean {
  if (!c.from || !c.to || c.from === c.to) return false;
  const hm = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;
  return c.from < c.to ? hm < c.from || hm >= c.to : hm < c.from && hm >= c.to;
}

/** Pictures a day the question blocks of f send because of the clock, at most, over all its cameras. */
export function asksByClock(f: Flow): number {
  const s = startOf(f).cfg;
  const min = (hm: string) => Number(hm.slice(0, 2)) * 60 + Number(hm.slice(3, 5));
  const open = !s.from || !s.to || s.from === s.to ? 1440 : (min(s.to) - min(s.from) + 1440) % 1440;
  let n = 0;
  for (const c of f.nodes) {
    if (c.type !== 'clock' || c.off || !isFirst(f, c.id)) continue;
    const times = c.cfg.at ? 1 : Math.floor((open * 60) / Math.max(c.cfg.every ?? 300, s.rest ?? 0, 1));
    const seen = new Set<string>(), todo = [c.id];
    for (let id = todo.pop(); id; id = todo.pop()) for (const e of f.edges) if (e.from === id && !seen.has(e.to)) {
      seen.add(e.to);
      todo.push(e.to);
    }
    n += times * f.nodes.filter((x) => x.type === 'ask' && !x.off && seen.has(x.id)).length;
  }
  return n * (s.cams?.length ?? 0);
}

/** The block works with the licence plate. */
export const usesPlate = (n: FlowNode) => !n.off && (n.type === 'plate' || n.type === 'list' || texts(n).includes('{plate}'));

/** The block asks something outside VNVR, which may be slow or fail. */
export const calls = (n: Pick<FlowNode, 'type' | 'cfg'>) => ['ask', 'snap', 'zalo', 'tele', 'zchat', 'hook', 'http', 'python'].includes(n.type) || (n.type === 'speak' && n.cfg.where === 'remote');

/** Blocks that send things outside this computer; voice is the one that reads where a block names none. */
/** Blocks others may start the scenario with, from outside. */
export const callsIn = (g: Graph) => g.nodes.filter((n) => !n.off && n.type === 'call');
export const sendsOf = (g: Graph, voice = 'computer') => g.nodes.filter((n) => !n.off && (n.type === 'ask' || n.type === 'zalo' || n.type === 'tele' || n.type === 'zchat' || n.type === 'hook' || n.type === 'http' || n.type === 'python' || (n.type === 'speak' && (n.cfg.where === 'remote' || (n.cfg.voice || voice) !== 'computer'))));

/** Where a failure is also told, besides the bell. */
export const alarmOf = (g: Graph) => startOf(g).cfg.alarm;

/** A scenario written as a tree: [type, cfg, what follows]. */
export type Tree = [FlowNodeType, FlowCfg?, (Tree | Tree[] | Record<string, Tree | Tree[]>)?];
export function build(name: string, icon: string, start: FlowCfg, tree: Tree, defaults: (t: FlowNodeType) => FlowCfg): Flow {
  const f = emptyFlow(name, icon, { ...defaults('start'), ...start });
  const isTree = (x: Tree | Tree[]): x is Tree => typeof x[0] === 'string';
  const walk = (a: FlowNode, port: string, t: Tree | Tree[]): void => {
    if (!isTree(t)) return t.forEach((x) => walk(a, port, x));
    const n: FlowNode = { id: newId(), type: t[0], x: 0, y: 0, cfg: { ...defaults(t[0]), ...t[1] } };
    f.nodes.push(n);
    f.edges.push({ id: newId(), from: a.id, port, to: n.id });
    const next = t[2];
    if (!next) return;
    if (Array.isArray(next)) walk(n, portsOf(f, n)[0]!, next);
    else for (const [p, c] of Object.entries(next)) walk(n, p, c);
  };
  walk(f.nodes[0]!, 'out', tree);
  return f;
}
