// Scenarios of the mock core (docs/reference/scenarios.md): kept in memory,
// with the checks and answers of the core.

import { alarmOf, build, callsIn, isFirst, mainPort, nodeOf, portsOf, problems, sendsOf, startOf, tidy, usesPlate } from '../../lib/flows/graph.ts';
import { SENDERS, defaultsOf, isSender } from '../../lib/flows/blocks.ts';
import { templates } from '../../lib/flows/templates.ts';
import { t } from '../../lib/i18n.svelte.ts';
import { RpcError } from '../client.ts';
import { drawScene } from './plates.ts';
import { ErrorCode, type AIChannelConfig, type AICloudService, type AIDetector, type Flow, type FlowCalls, type FlowCfg, type FlowSender, type FlowSent, type FlowNeed, type FlowRun, type FlowState, type FlowStep, type FlowsList, type Notification, type NotifyIdentity, type PythonProject, type PythonState, type PythonTried, type SpeechSettings, type SpeechVoice } from '../types.ts';

export interface MockFlowsDeps {
  emit: (n: Notification) => void;
  slow: (ms: number) => Promise<void>;
  config: (deviceId: string, channel: number) => AIChannelConfig;
  enabled: (deviceId: string, channel: number) => boolean;
  detectors: () => { list: AIDetector[]; active: string };
  services: () => readonly AICloudService[];
  paused: () => boolean;
  camera: (deviceId: string, channel: number) => string;
  identities: () => NotifyIdentity[];
}

const bad = (msg: string) => new RpcError(ErrorCode.Invalid, msg);
const VEHICLES = ['bicycle', 'car', 'motorbike', 'motorcycle', 'bus', 'truck'];

const ANSWERED = '{"success":true,"data":{"id":1042,"name":"An","allowed":true,"items":[{"code":"A1","left":3},{"code":"B7","left":0}]},"message":"OK"}';
const REFUSED = '{"success":false,"error":{"code":"PLATE_UNKNOWN","message":"This vehicle is not registered."}}';
const CALLED = '{"door":"back","user":{"id":7,"name":"An"}}';

const VOICES: SpeechVoice[] = [
  { id: 'azure:vi-VN-HoaiMyNeural', name: 'Hoài My', lang: 'vi-VN', gender: 'female' },
  { id: 'azure:vi-VN-NamMinhNeural', name: 'Nam Minh', lang: 'vi-VN', gender: 'male' },
  { id: 'google:vi-VN-Chirp3-HD-Aoede', name: 'Chirp3-HD-Aoede', lang: 'vi-VN', gender: 'female' },
  { id: 'google:vi-VN-Chirp3-HD-Charon', name: 'Chirp3-HD-Charon', lang: 'vi-VN', gender: 'male' },
  { id: 'google:vi-VN-Neural2-A', name: 'Neural2-A', lang: 'vi-VN', gender: 'female' },
  { id: 'google:vi-VN-Wavenet-B', name: 'Wavenet-B', lang: 'vi-VN', gender: 'male' },
];

const PYTHON = '{"ok":true,"temperature":31.5,"items":[{"name":"A1","left":3}]}';
const codeId = (c: FlowCfg) => JSON.stringify([c.code, [...(c.packages ?? [])].sort(), !!c.internet, c.internet ? c.hosts : [], !!c.picture, c.repo?.sum]);

/** A made-up project; the second time it is asked for, it has moved on. */
const project = (name: string, step: number): PythonProject => ({
  repo: { name, commit: (step ? 'b81f0c2e' : '4d7a91e3').padEnd(40, '0'), sum: (step ? 'b' : 'a').repeat(64) },
  files: [
    { path: 'README.md', size: 96, text: '# weather-text\n\nTurns a forecast into one short sentence.\n' },
    { path: 'requirements.txt', size: 18, text: step ? 'requests\nrich\n' : 'requests\n' },
    { path: 'weather/__init__.py', size: 34, text: 'from .forecast import forecast\n' },
    { path: 'weather/forecast.py', size: 412, text: `import requests\n\nURL = "https://api.example.com/forecast"\n\n\ndef forecast(city: str, days: int = 1) -> dict:\n    """The weather of a city."""\n    r = requests.get(URL, params={"q": city, "days": days}, timeout=${step ? 20 : 10})\n    r.raise_for_status()\n    return r.json()\n${step ? '\n\ndef warn(city: str) -> bool:\n    return forecast(city)["rain"] > 50\n' : ''}` },
    { path: 'cli.py', size: 210, text: 'import subprocess\nimport sys\n\nfrom weather import forecast\n\nif __name__ == "__main__":\n    subprocess.run(["clear"])\n    print(forecast(sys.argv[1]))\n' },
    { path: 'logo.png', size: 48211 },
    { path: 'weather/fast.so', size: 90112, out: true },
  ],
  packages: step ? ['requests', 'rich'] : ['requests'],
});

export class MockFlows {
  private list: Flow[] = [];
  /** Scenarios that are on and start with what the device itself reports. */
  hearing(deviceId: string): { id: string; name: string }[] {
    this.seed?.();
    return this.list
      .filter((f) => f.on && startOf(f).cfg.cams?.some((c) => c.device === deviceId) && f.nodes.some((n) => n.type === 'device' && !n.off && isFirst(f, n.id)))
      .map((f) => ({ id: f.id, name: f.name }));
  }
  private runs = new Map<string, FlowRun[]>();
  private seq = 0;
  private pyIn = false;
  private fetched = 0;
  private py: Pick<PythonState, 'state' | 'received' | 'total' | 'error'> = {};
  private agreed = new Set<string>();
  private packed = new Set<string>();
  private python = (c: FlowCfg): PythonState => ({ supported: true, installed: this.pyIn, ready: this.pyIn && (!c.packages?.length || this.packed.has([...c.packages].sort().join())), agreed: this.agreed.has(codeId(c)), version: '3.13.18', size: 22986874, ...this.py });
  private seed?: () => void;
  /** The names of the scenarios that send as an account. */
  usedBy(id: string): string[] {
    return this.list.filter((f) => f.nodes.some((n) => {
      const by = n.type === 'start' ? n.cfg.alarm : n.type;
      return !!by && isSender(by) && (n.cfg.identity || SENDERS[by]) === id;
    })).map((f) => f.name);
  }
  readonly handlers: Record<string, (p: any) => unknown>;

  constructor(private readonly d: MockFlowsDeps) {
    this.handlers = {
      'flows.list': (): FlowsList => (this.seed?.(), { flows: this.list.map((f) => this.state(f)), paused: d.paused(), sealed: true }),
      'flows.save': async (p: { flow: Flow; accept?: boolean }) => {
        await d.slow(150);
        const f = structuredClone(p.flow);
        this.allow(f, p.accept);
        if (!f.id) {
          if (this.list.length >= 50) throw bad('Remove a scenario first: 50 is the most.');
          f.id = `f${++this.seq}`;
          this.list = [f, ...this.list];
        } else {
          this.find(f.id);
          this.list = this.list.map((x) => (x.id === f.id ? f : x));
        }
        d.emit({ method: 'flows.changed', params: { id: f.id } });
        return this.state(f);
      },
      'flows.turn': async (p: { id: string; on: boolean; accept?: boolean }) => {
        await d.slow(150);
        const f = this.find(p.id);
        this.allow({ ...f, on: p.on }, p.accept);
        f.on = p.on;
        d.emit({ method: 'flows.changed', params: { id: f.id } });
        return this.state(f);
      },
      'flows.remove': (p: { id: string }) => {
        this.find(p.id);
        this.list = this.list.filter((f) => f.id !== p.id);
        return {};
      },
      'flows.runs': (p: { id: string }) => ({ runs: structuredClone(this.runs.get(p.id) ?? []) }),
      'flows.try': (p: { flow: Flow; event: string; answers: Record<string, string> }) => ({ steps: walk(p.flow, p.event, p.answers ?? {}) }),
      'flows.run': (p: { flow: Flow; event: string; cam?: FlowRun['cam']; accept?: boolean; assume?: boolean; plate?: string; data?: string }) => {
        const f = structuredClone(p.flow), run = ++this.runSeq, cam = p.cam ?? startOf(f).cfg.cams![0]!;
        this.allow({ ...f, on: true }, p.accept);
        const first = nodeOf(f, p.event) ?? nodeOf(f, f.edges.find((e) => e.from === startOf(f).id)!.to)!;
        if (first.type === 'see' && !p.assume && this.needs(f).some((x) => x.node === first.id)) throw bad('The AI of this camera does not look for this yet. Turn the scenario on to set the camera up, or run it as if it had been seen.');
        void this.play(f, run, cam, this.fill(f, cam, walk(f, p.event, {}), p.plate, p.data));
        return { run };
      },
      'flows.picture': (p: { run: number; node: string }) => {
        const all = [...this.runs.values()].flat().sort((a, b) => b.id - a.id), i = all.findIndex((r) => r.id === p.run);
        // Kept for a while only, as in the core.
        return i > 1 ? {} : { jpeg: drawScene(true, [0.42, 0.3, 0.56, 0.8]) };
      },
      'flows.calls': (p: { key?: string }) => ({ ...this.calls(), ...(p.key && this.calls().open ? { last: { at: new Date().toISOString(), body: CALLED } } : {}) }),
      'flows.send': async (p: { cfg: FlowCfg; values?: Record<string, string>; accept?: boolean }): Promise<FlowSent> => {
        if (!p.accept) throw bad('Confirm what this scenario sends out of this computer.');
        await d.slow(700);
        const url = p.cfg.url ?? '', v = p.values ?? {};
        if (!/^https?:\/\/./.test(url)) throw bad('The address must start with http:// or https://.');
        if (url.includes('offline')) throw bad('The other system could not be reached.');
        const put = (s: string) => s.replace(/\{(\w+)\}/g, (x, k: string) => v[k] ?? (x === '{picture}' ? '' : x));
        const failed = url.includes('fail');
        return { status: failed ? 422 : 200, body: failed ? REFUSED : ANSWERED, ms: 700, sentUrl: put(url), ...((p.cfg.method ?? 'GET') !== 'GET' && p.cfg.raw ? { sentBody: put(p.cfg.raw) } : {}) };
      },
      'python.get': (p: { cfg: FlowCfg }) => this.python(p.cfg),
      'python.agree': (p: { cfg: FlowCfg }) => (this.agreed.add(codeId(p.cfg)), this.python(p.cfg)),
      'python.install': (p: { cfg: FlowCfg }) => {
        this.py = { state: this.pyIn ? 'packages' : 'python', received: 0, total: 22986874 };
        void (async () => {
          for (let i = 1; i <= 4 && !this.pyIn; i++) {
            await d.slow(500);
            this.py = { state: 'python', received: i * 5746718, total: 22986874 };
          }
          this.pyIn = true;
          this.py = { state: 'packages' };
          await d.slow(1200);
          this.py = {};
          if (p.cfg.packages?.some((x) => x.startsWith('no-such'))) this.py = { state: 'failed', error: 'A package could not be installed. It needs a ready-made version (wheel) for this computer.' };
          else this.packed.add([...(p.cfg.packages ?? [])].sort().join());
        })();
        return this.python(p.cfg);
      },
      'python.repo': async (p: { url: string }) => {
        await d.slow(900);
        const name = /^(?:https?:\/\/)?(?:github\.com\/)?([\w-]+\/[\w.-]+)/.exec(p.url.trim())?.[1];
        if (!name) throw bad('This is not the address of a project on github.com.');
        if (name.includes('none')) throw bad('GitHub does not have this project, branch or folder, or it is private.');
        return project(name, this.fetched++ ? 1 : 0);
      },
      'python.files': (p: { cfg: FlowCfg }) => project(p.cfg.repo!.name, p.cfg.repo!.sum.startsWith('b') ? 1 : 0),
      'python.try': async (p: { cfg: FlowCfg; values?: Record<string, string> }): Promise<PythonTried> => {
        if (!this.agreed.has(codeId(p.cfg))) throw bad('Nobody has confirmed this Python code yet. Open the block, read the code and confirm it.');
        await d.slow(600);
        if (p.cfg.code!.includes('raise')) return { error: "Python, line 2: ValueError: no", log: 'Traceback (most recent call last):\n  File "block.py", line 2, in run\nValueError: no\n', ms: 90 };
        return { result: PYTHON, log: `${JSON.stringify(p.values ?? {})}\n`, ms: 90 };
      },
      'flows.calls.set': (p: { port: number }) => ((this.port = p.port), this.calls()),
      'flows.stop': (p: { run: number }) => {
        this.stopped.add(p.run);
        return {};
      },
      'flows.speak': async (p: { voice?: string }) => {
        await d.slow(900);
        const v = p.voice || this.speech().used;
        return v === 'computer' || this.keys[v.split(':')[0]!] ? {} : { instead: 'nokey' };
      },
      'speech.get': () => this.speech(),
      'speech.set': (p: { voice: string; rate: number }) => {
        Object.assign(this.said, { voice: p.voice, rate: p.rate });
        return this.speech();
      },
      'speech.key.set': async (p: { service: string; key: string; region?: string; accept?: boolean }) => {
        await d.slow(700);
        if (p.key && !p.accept) throw bad('Confirm that sentences may be sent to this service.');
        if (p.key === 'wrong') throw bad('The service refused this key. Check the key, and for Azure its region.');
        this.keys[p.service] = !!p.key;
        if (p.service === 'azure' && p.key) this.said.azureRegion = p.region;
        return this.speech();
      },
      'speech.voices': (p: { service: string }) => ({ voices: VOICES.filter((v) => v.id.startsWith(`${p.service}:`)) }),
    };
  }

  private said: { voice: string; rate: number; azureRegion?: string } = { voice: '', rate: 100 };
  private keys: Record<string, boolean> = {};
  private speech(): SpeechSettings {
    return { ...this.said, used: this.said.voice || (this.keys.azure ? 'azure:vi-VN-HoaiMyNeural' : 'computer'), lang: 'vi', hasAzure: !!this.keys.azure, hasGoogle: !!this.keys.google };
  }
  private port = 8485;
  private calls(): FlowCalls {
    const wanted = this.list.some((f) => f.on && callsIn(f).length > 0);
    // 8080 plays a port another program has.
    return { port: this.port, addresses: ['192.168.1.20'], wanted, open: wanted && this.port !== 8080, ...(wanted && this.port === 8080 ? { error: 'busy' } : {}) };
  }
  private runSeq = 100;
  private stopped = new Set<number>();
  private async play(f: Flow, run: number, cam: FlowRun['cam'], way: FlowStep[]): Promise<void> {
    const at = Date.now(), steps: FlowStep[] = [], base = { run, flow: f.id || 'new', cam, test: true };
    for (const s of way) {
      const type = nodeOf(f, s.node)!.type;
      this.d.emit({ method: 'flows.progress', params: { ...base, node: s.node } });
      await this.d.slow(type === 'ask' ? 1600 : type === 'speak' ? 1400 : type === 'wait' ? 2500 : 350);
      if (this.stopped.has(run)) break;
      const step = { ...s, ms: Date.now() - at };
      steps.push(step);
      this.d.emit({ method: 'flows.progress', params: { ...base, node: s.node, step } });
    }
    const done = !this.stopped.has(run);
    if (f.id) this.runs.set(f.id, [{ id: run, flow: f.id, at: new Date(at).toISOString(), cam, steps, done, test: true }, ...(this.runs.get(f.id) ?? [])]);
    this.d.emit({ method: 'flows.progress', params: { ...base, end: true, done } });
    if (f.id) this.d.emit({ method: 'flows.changed', params: { id: f.id } });
  }

  /** Made-up data for each step, as the core gives it. */
  private fill(f: Flow, cam: FlowRun['cam'], way: FlowStep[], plate = '', sent = ''): FlowStep[] {
    const data: Record<string, Record<string, string>> = {};
    const plated = f.nodes.some(usesPlate) ? plate || '51F-123.45' : '';
    return way.map((s) => {
      const n = nodeOf(f, s.node)!, before = f.edges.find((e) => e.to === n.id && way.some((w) => w.node === e.from && w.port === e.port))?.from;
      const { text: _, body: __, ...known } = (before && data[before]) || { camera: this.d.camera(cam.device, cam.channel), time: new Date().toLocaleTimeString('en-GB'), ...(n.type === 'see' ? { class: n.cfg.class ?? '' } : {}), ...(n.type === 'call' ? { data: n.cfg.pick ? '' : (sent || CALLED), body: sent || CALLED } : {}), ...(plated ? { plate: plated } : {}) } as Record<string, string>;
      const d: Record<string, string> = { ...known };
      if (n.type === 'ask') d.answer = t('Somebody is standing by the gate.');
      if (n.type === 'http') Object.assign(d, { status: s.port === 'no' ? '422' : '200', reply: s.port === 'no' ? REFUSED : ANSWERED, body: s.port === 'no' ? REFUSED : ANSWERED });
      if (n.type === 'python') Object.assign(d, { reply: PYTHON, body: PYTHON, log: '{}' });
      if (n.type === 'mark') d.text = n.cfg.label ?? '';
      else if (n.cfg.text) d.text = n.cfg.text.replace(/\{(\w+)\}/g, (_, k: string) => (k === 'time' ? d.time!.slice(0, 5) : (d[k] ?? '')));
      data[n.id] = d;
      return { ...s, data: d, picture: true, ...(before ? { from: before } : {}) };
    });
  }
  private find(id: string): Flow {
    const f = this.list.find((x) => x.id === id);
    if (!f) throw new RpcError(ErrorCode.NotFound, 'This scenario no longer exists.');
    return f;
  }
  private allow(f: Flow, accept?: boolean): void {
    if (!f.on) return;
    if (problems(f).some((p) => !p.warning)) throw bad('Finish the scenario before turning it on.');
    if (f.nodes.some((n) => n.type === 'python' && !n.off && !this.agreed.has(codeId(n.cfg)))) throw bad('Nobody has confirmed this Python code yet. Open the block, read the code and confirm it.');
    if (f.nodes.some((n) => n.type === 'python' && !n.off && !this.python(n.cfg).ready)) throw bad('Python or a package of this block is not installed yet. Open the block and install it.');
    if ((sendsOf(f, this.speech().used).length || callsIn(f).length || alarmOf(f)) && !accept) throw bad('Confirm what this scenario sends out of this computer.');
  }
  private state(f: Flow): FlowState {
    return structuredClone({ ...f, problems: problems(f), needs: this.needs(f), sends: [...new Set([...sendsOf(f, this.speech().used), ...callsIn(f)].map((n) => n.type).concat(alarmOf(f) ?? []))] as FlowState['sends'], lastRun: this.runs.get(f.id)?.[0] });
  }
  private needs(f: Flow): FlowNeed[] {
    const res: FlowNeed[] = [];
    const { list, active } = this.d.detectors();
    for (const cam of startOf(f).cfg.cams ?? []) {
      const c = this.d.config(cam.device, cam.channel);
      const models = c.models?.length ? c.models.map((m) => m.id) : [active];
      const finds = list.filter((x) => models.includes(x.id)).flatMap((x) => x.classes);
      const has = (l: string[], cls: string) => (cls === 'vehicle' ? l.some((x) => VEHICLES.includes(x)) : l.includes(cls));
      for (const n of f.nodes) {
        if (n.off) continue;
        const add = (what: FlowNeed['what'], more: Partial<FlowNeed> = {}) => res.push({ cam, node: n.id, what, ...more });
        if ((['see', 'behave', 'face'].includes(n.type) || usesPlate(n)) && !this.d.enabled(cam.device, cam.channel) && !res.some((x) => x.what === 'ai' && x.cam === cam)) add('ai');
        const cls = n.cfg.class ?? '';
        if (n.type === 'see' && !has(finds, cls)) add('model', { class: cls });
        else if (n.type === 'see' && c.kinds.length && !has(c.kinds, cls)) add('kind', { class: cls });
        if (usesPlate(n) && !c.plates) add('plates');
        if (n.type === 'face' && !c.people) add('people');
        if (n.type === 'behave' && !c.rules?.some((r) => r.enabled && r.type === n.cfg.rule && (!n.cfg.zone || r.zones.includes(n.cfg.zone)))) add('rule', { rule: n.cfg.rule });
        if (n.type === 'behave' && n.cfg.rule === 'using_phone' && !has(finds, 'phone')) add('model', { class: 'phone' });
      }
    }
    return res;
  }

  /** Demo data: one that runs, one that is off, one unfinished. Made when first asked for, in the language chosen by then. */
  seedDemo(): void {
    this.seed = () => {
      this.seed = undefined;
      this.demo();
    };
  }
  private demo(): void {
    const [stranger, , , car] = templates().map((x) => x.make());
    const cam = { device: 'dwh01', channel: 1 }, service = this.d.services()[0]?.id ?? '';
    startOf(car!).cfg.cams = [cam];
    startOf(stranger!).cfg.cams = [{ device: 'dip01', channel: 1 }];
    for (const n of stranger!.nodes) if (n.type === 'ask') n.cfg.service = service;
    for (const n of [...stranger!.nodes, ...car!.nodes]) {
      if (!isSender(n.type)) continue;
      const by = this.d.identities().find((x) => x.provider === SENDERS[n.type as FlowSender]);
      n.cfg = { ...n.cfg, ...(by ? { identity: by.id } : {}), chats: by?.chats.map((x) => x.id) ?? ['demo'] };
    }
    const loss = build(t('Camera lost'), 'workflow', { rest: 0 }, ['device', { kind: 'loss' }, ['notice', { text: t('No picture from the camera'), loud: true }, ['end']]], defaultsOf);
    this.list = [car!, stranger!, loss];
    for (const f of this.list) {
      f.id = `f${++this.seq}`;
      tidy(f, (n) => ({ end: 44, ask: 102, plate: 64, list: 64, face: 64, notice: 64 } as Record<string, number>)[n.type] ?? 84);
    }
    car!.on = true;
    // The last run of the one that is off could not send its message.
    const way = walk(stranger!, '', Object.fromEntries(stranger!.nodes.flatMap((n) => (n.type === 'face' ? [[n.id, 'stranger']] : n.type === 'ask' ? [[n.id, 'yes']] : [])))), send = way.findIndex((x) => nodeOf(stranger!, x.node)?.type === 'zalo');
    if (send >= 0) way[send] = { ...way[send]!, error: 'The other system could not be reached.' };
    this.runs.set(stranger!.id, [{ id: 20, flow: stranger!.id, at: new Date(Date.now() - 95 * 60_000).toISOString(), cam: { device: 'dip01', channel: 1 }, steps: way, done: true }]);
    const list = car!.nodes.find((n) => n.type === 'list')!;
    const plates = ['51F-123.45', '30A-678.90', '51F-123.45'];
    this.runs.set(car!.id, plates.map((plate, i) => {
      const steps = this.fill(car!, cam, walk(car!, '', { [list.id]: i === 1 ? 'yes' : 'no' }), plate).map((s, j) => ({ ...s, ms: j * 420, ...(j === 0 ? { note: plate } : {}) }));
      return { id: 9 - i, flow: car!.id, at: new Date(Date.now() - (i * 47 + 6) * 60_000).toISOString(), cam, steps, done: true };
    }));
  }
}

/** The way a run takes, as Try of the core. */
function walk(f: Flow, event: string, answers: Record<string, string>): FlowStep[] {
  const next = (id: string, port: string) => f.edges.filter((e) => e.from === id && e.port === port).map((e) => nodeOf(f, e.to)!);
  let level = next(startOf(f).id, 'out').filter((n) => !n.off);
  level = [level.find((n) => n.id === event) ?? level[0]!].filter(Boolean);
  const seen = new Set<string>(), out: FlowStep[] = [];
  while (level.length) {
    const more = [];
    for (const n of level) {
      if (seen.has(n.id)) continue;
      seen.add(n.id);
      const ports = isFirst(f, n.id) || n.type !== 'start' ? portsOf(f, n) : [];
      const port = n.off ? mainPort(f, n) : ports.includes(answers[n.id] ?? '') ? answers[n.id]! : ports[0];
      out.push({ node: n.id, port, ms: out.length, ...(n.off ? { skip: true } : {}) });
      if (port) more.push(...next(n.id, port));
    }
    level = more;
  }
  return out;
}
