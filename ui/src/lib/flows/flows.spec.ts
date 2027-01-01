import { beforeEach, describe, expect, it } from 'vitest';
import type { AIChannelConfig, Flow, FlowNeed, NotifyIdentity } from '../../core/types.ts';
import { accountOf, defaultsOf, detailOf, isSender, noChat, noData, shown, stored, story, thingsOf, type FlowData } from './blocks.ts';
import { callUrl } from './call.ts';
import { flows } from './flows.svelte.ts';
import { asksByClock, build, badJson, usesPlate, closeBranches, connect, insertInto, isFirst, newId, nodeOf, portsOf, problems, ranEdges, removeNode, sendsOf, spread, startOf, tidy, widthOf } from './graph.ts';
import { readNumber, unitOf } from './numbers.ts';
import { readShared, shareText } from './share.ts';
import { patchFor } from './needs.ts';
import { blankFlow, templates } from './templates.ts';

const h = () => 64;
const errors = (f: Flow) => problems(f).filter((p) => !p.warning).map((p) => `${p.code}${p.field ? `:${p.field}` : ''}`);
const byType = (f: Flow, type: string) => f.nodes.find((n) => n.type === type)!;

describe('samples', () => {
  for (const x of templates()) it(`${x.id} is complete once a camera, a service and who gets messages are chosen`, () => {
    const f = x.make();
    startOf(f).cfg.cams = [{ device: 'a', channel: 1 }];
    for (const n of f.nodes) if (n.type === 'ask') n.cfg.service = 's1';
    const sends = f.nodes.filter((n) => isSender(n.type));
    expect(problems(f).map((p) => p.field)).toEqual(sends.map(() => 'chats'));
    for (const n of sends) n.cfg.chats = ['1'];
    expect(problems(f)).toEqual([]);
    expect(story(f, noData()).length).toBeGreaterThan(0);
  });
  it('are new each time', () => {
    const [a, b] = [templates()[0]!.make(), templates()[0]!.make()];
    expect(a.nodes.some((n) => b.nodes.some((m) => m.id === n.id))).toBe(false);
  });
  it('tidies without blocks over each other', () => {
    for (const x of templates()) {
      const f = x.make();
      tidy(f, h);
      for (const a of f.nodes) for (const b of f.nodes) if (a !== b && a.y < b.y + 64 && b.y < a.y + 64)
        expect(Math.abs(a.x - b.x), `${x.id} ${a.type}/${b.type}`).toBeGreaterThanOrEqual((widthOf(a) + widthOf(b)) / 2);
    }
  });
});

describe('pictures a day', () => {
  const of = (id: string) => { const f = templates().find((x) => x.id === id)!.make(); startOf(f).cfg.cams = [{ device: 'a', channel: 1 }]; return f; };
  it('counts what the clock asks, per camera and within the hours', () => {
    expect(asksByClock(of('fall'))).toBe(1440);
    expect(asksByClock(of('fall-filter'))).toBe(144);
    expect(asksByClock(of('phone'))).toBe(0);
    const f = of('fall');
    startOf(f).cfg.cams!.push({ device: 'a', channel: 2 });
    Object.assign(startOf(f).cfg, { from: '22:00', to: '06:00' });
    expect(asksByClock(f)).toBe(960);
    byType(f, 'ask').off = true;
    expect(asksByClock(f)).toBe(0);
  });
});

describe('drawing', () => {
  it('says what is missing', () => {
    expect(errors(blankFlow())).toEqual(['no_camera', 'no_event', 'no_action']);
  });
  it('refuses loops and repeated wires', () => {
    const f = templates()[2]!.make(), see = byType(f, 'behave'), snap = byType(f, 'snap');
    expect(connect(f, snap.id, 'out', see.id)).toBe('loop');
    expect(connect(f, see.id, 'yes', snap.id)).toBe('same');
  });
  it('puts a block into a wire and takes it out again', () => {
    const f = templates()[5]!.make(), before = f.edges.length;
    const e = f.edges.find((x) => x.from === byType(f, 'see').id)!, to = e.to;
    const n = { id: newId(), type: 'snap' as const, x: 0, y: 0, cfg: {} };
    f.nodes.push(n);
    insertInto(f, e.id, n);
    expect(f.edges.some((x) => x.from === n.id && x.to === to)).toBe(true);
    removeNode(f, n.id);
    expect(f.edges).toHaveLength(before);
    expect(errors(f)).toEqual(['no_camera']);
  });
  it('a detection asks yes or no only further down', () => {
    const f = templates()[0]!.make(), see = byType(f, 'see');
    expect(isFirst(f, see.id)).toBe(true);
    expect(portsOf(f, see)).toEqual(['yes']);
    f.edges = f.edges.filter((e) => e.to !== see.id);
    expect(portsOf(f, see)).toEqual(['yes', 'no']);
  });
  it('ends the open ways', () => {
    const f = templates()[0]!.make();
    const end = f.nodes.find((n) => n.type === 'end')!;
    removeNode(f, end.id);
    expect(problems(f).some((p) => p.code === 'open_branch')).toBe(true);
    closeBranches(f);
    expect(problems(f).some((p) => p.code === 'open_branch')).toBe(false);
  });
  it('shows only the wires a run took', () => {
    const f = templates()[3]!.make(), [plate, list, end] = [byType(f, 'plate'), byType(f, 'list'), byType(f, 'end')];
    const ran = ranEdges(f, [{ node: plate.id, port: 'yes', ms: 0 }, { node: list.id, port: 'yes', ms: 1 }, { node: end.id, ms: 2 }]);
    expect(ran.size).toBe(3);
  });
  it('knows what leaves the computer', () => {
    expect(sendsOf(templates()[0]!.make()).map((n) => n.type).sort()).toEqual(['ask', 'zalo']);
    expect(sendsOf(templates()[5]!.make())).toEqual([]);
  });
});

describe('numbers', () => {
  it('takes any, and only numbers', () => {
    expect([readNumber('7'), readNumber('1,5', 60), readNumber(' 2.5 ', 3600), readNumber('0', 60)]).toEqual([7, 90, 9000, 0]);
    expect([readNumber(''), readNumber('-1'), readNumber('ten'), readNumber('0', 60, 1), readNumber('300', 1, 1, 100)]).toEqual([null, null, null, null, null]);
    expect([0, 45, 90, 120, 7200, 172800].map(unitOf)).toEqual([1, 1, 1, 60, 3600, 86400]);
  });
});

describe('calling an API', () => {
  const node = (cfg: Flow['nodes'][number]['cfg']) => ({ id: 'n', type: 'http' as const, x: 0, y: 0, cfg });
  it('checks the JSON, with values still to fill in', () => {
    expect(badJson(node(defaultsOf('http')))).toBe(false);
    expect(badJson(node({ method: 'POST', body: 'json', raw: '{"a": {status}, "b": "{plate}"}' }))).toBe(false);
    expect(badJson(node({ method: 'POST', body: 'json', raw: '{"a": }' }))).toBe(true);
    expect(badJson(node({ method: 'GET', body: 'json', raw: '{' }))).toBe(false);
  });
  it('knows when it needs the number plate, and that it sends', () => {
    expect(usesPlate(node({ method: 'GET', url: 'https://a/', query: [{ name: 'p', value: '{plate}' }] }))).toBe(true);
    expect(usesPlate(node({ method: 'GET', url: 'https://a/', body: 'json', raw: '"{plate}"' }))).toBe(false);
    expect(sendsOf({ nodes: [node({})], edges: [] })).toHaveLength(1);
  });
});

describe('receiving a webhook', () => {
  it('makes a key of its own each time, in the form the core takes', () => {
    const keys = Array.from({ length: 50 }, () => defaultsOf('call').key!);
    expect(new Set(keys).size).toBe(50);
    expect(keys.every((k) => /^[A-Za-z0-9]{32}$/.test(k))).toBe(true);
    expect(callUrl(true, '10.0.0.2', 8485, 'k')).toBe('https://10.0.0.2:8485/hook/k');
  });
  it('is never shared with its key', () => {
    const f = build('Door', 'workflow', {}, ['call', { pick: 'door' }, ['notice', { text: 'x' }]], defaultsOf);
    const key = f.nodes.find((n) => n.type === 'call')!.cfg.key!, file = shareText(f), g = readShared(file) as Flow;
    expect(file).not.toContain(key);
    const got = g.nodes.find((n) => n.type === 'call')!.cfg;
    expect([got.pick, got.key !== key, got.key!.length]).toEqual(['door', true, 32]);
  });
});

describe('words', () => {
  it('keeps the tokens through the shown text', () => {
    const s = 'x {camera} {time} {person} {plate} {answer}';
    expect(shown(s)).not.toBe(s);
    expect(stored(shown(s))).toBe(s);
  });
});

const det = (id: string, classes: string[]) => ({ id, kind: 'pack', name: id, classes }) as FlowData['detectors'][number];
const data = (): FlowData => ({ ...noData(), active: 'main', detectors: [det('main', ['person', 'car', 'motorcycle']), det('pets', ['cat', 'dog'])] });
const cam = { device: 'a', channel: 1 };
const need = (what: FlowNeed['what'], cls?: string): FlowNeed => ({ cam, node: 'n', what, class: cls });

describe('setting up a camera', () => {
  const cfg = (p: Partial<AIChannelConfig>) => ({ kinds: [], zones: [], models: [], ...p }) as unknown as AIChannelConfig;
  it('offers vehicles as one thing', () => {
    expect(thingsOf(data()).map((x) => x.cls)).toEqual(['person', 'vehicle', 'cat', 'dog']);
  });
  it('adds a model beside the default one', () => {
    const p = patchFor(cfg({}), [need('ai'), need('model', 'dog')], data())!;
    expect(p.enabled).toBe(true);
    expect(p.models!.map((m) => m.id)).toEqual(['main', 'pets']);
  });
  it('turns a kind back on and leaves the others', () => {
    const p = patchFor(cfg({ kinds: ['person'] }), [need('kind', 'vehicle')], data())!;
    expect(p.kinds!.length === 0 || (p.kinds!.includes('person') && p.kinds!.some((k) => k === 'car'))).toBe(true);
    expect(p.models ?? []).toEqual([]);
  });
  it('gives up when the camera is full', () => {
    const models = ['m1', 'm2', 'm3', 'm4'].map((id) => ({ id, zones: [] }));
    expect(patchFor(cfg({ models }), [need('model', 'dog')], data())).toBeNull();
  });
});

const account = (id: string, provider: NotifyIdentity['provider'], name: string, more: Partial<NotifyIdentity> = {}): NotifyIdentity => ({ id, provider, name, enabled: false, chats: [{ id: '1', name: 'Family' }, { id: '2' }], state: 'ok', usedBy: [], ...more });
describe('accounts to send from', () => {
  const block = (cfg = {}) => ({ type: 'tele' as const, cfg });
  it('a block without one means the bot of before, never another', () => {
    const d = { ...noData(), identities: [account('i1', 'telegram', 'Shop'), account('telegram', 'telegram', 'Home'), account('zalo', 'zalo', 'Zalo')] };
    expect(accountOf('tele', undefined, d)?.name).toBe('Home');
    expect(accountOf('tele', 'i1', d)?.name).toBe('Shop');
    expect(accountOf('tele', 'zalo', d)).toBeUndefined();
    expect(accountOf('tele', undefined, { ...d, identities: d.identities.slice(0, 1) })).toBeUndefined();
    expect(detailOf(block({ identity: 'i1', chats: ['1'] }), d)).toBe('Shop · Family');
  });
  it('sends to nobody unless chosen', () => {
    const d = { ...noData(), identities: [account('i1', 'telegram', 'Shop')] };
    expect(detailOf(block({ identity: 'i1' }), d)).toBe('Shop · Nobody chosen to send to');
    flows.data = d;
    flows.open(blankFlow());
    flows.add('tele', { text: 'x' }, { from: startOf(flows.flow!).id, port: 'out' });
    const n = byType(flows.flow!, 'tele'), missing = (id: string) => problems(flows.flow!).find((p) => p.node === id && p.code === 'empty')?.field;
    expect(n.cfg.identity).toBe('i1');
    expect(n.cfg.chats).toBeUndefined();
    expect(missing(n.id)).toBe('chats');
    n.cfg.chats = ['1'];
    expect(missing(n.id)).toBeUndefined();
    const s = startOf(flows.flow!);
    expect(missing(s.id)).toBeUndefined();
    s.cfg.alarm = 'tele';
    expect(missing(s.id)).toBe('chats');
    flows.data = noData();
  });
  it('says why nothing can be sent', () => {
    const d = (x: Partial<NotifyIdentity>) => ({ ...noData(), identities: [account('i1', 'telegram', 'Shop', x)] });
    expect(noChat(block(), noData())).toContain('no Telegram account yet');
    expect(noChat(block({ identity: 'gone' }), d({}))).toContain('is chosen');
    expect(noChat(block({ identity: 'i1' }), d({ state: 'lost' }))).toContain('no longer accepted');
    expect(noChat(block({ identity: 'i1' }), d({ state: 'chats', chats: [] }))).toContain('No chat');
    expect(noChat(block({ identity: 'i1' }), d({}))).toBe('');
    expect(noChat(block({ identity: 'i1', chats: ['1', 'old'] }), d({}))).toBe('');
    expect(noChat(block({ identity: 'i1', chats: ['old'] }), d({}))).toContain('no longer linked');
  });
  it('fills in the only account, and leaves the choice when there are more', () => {
    const f = () => ({ ...templates().find((x) => x.make().nodes.some((n) => n.type === 'zalo'))!.make() });
    flows.data = { ...noData(), identities: [account('z1', 'zalo', 'A')] };
    expect(byType(flows.fill(f()), 'zalo').cfg.identity).toBe('z1');
    flows.open(blankFlow());
    flows.add('zalo', {}, { from: startOf(flows.flow!).id, port: 'out' });
    expect(byType(flows.flow!, 'zalo').cfg.identity).toBe('z1');
    flows.data = { ...noData(), identities: [account('z1', 'zalo', 'A'), account('z2', 'zalo', 'B')] };
    expect(byType(flows.fill(f()), 'zalo').cfg).not.toHaveProperty('identity');
    flows.data = noData();
  });
});

describe('editor', () => {
  beforeEach(() => {
    flows.data = data();
    flows.open(templates()[5]!.make(), true);
  });
  it('undoes and redoes', () => {
    const n = flows.flow!.nodes.length;
    flows.add('snap', {}, { edge: flows.flow!.edges[1]!.id });
    expect(flows.flow!.nodes).toHaveLength(n + 1);
    flows.undo();
    expect(flows.flow!.nodes).toHaveLength(n);
    flows.redo();
    expect(flows.flow!.nodes).toHaveLength(n + 1);
  });
  it('makes typing one step', () => {
    const say = byType(flows.flow!, 'speak');
    flows.select(say.id);
    for (const x of ['a', 'ab', 'abc']) flows.set({ text: x }, 'text');
    expect(flows.past).toHaveLength(1);
    flows.stopTyping();
    flows.set({ text: 'abcd' }, 'text');
    expect(flows.past).toHaveLength(2);
    expect(nodeOf(flows.flow!, say.id)!.cfg.text).toBe('abcd');
  });
  it('is new until saved, then clean', () => {
    expect(flows.dirty).toBe(true);
    flows.settled({ ...flows.flow!, id: 'f1', problems: [], needs: [], sends: [] });
    expect(flows.dirty).toBe(false);
    flows.flow!.name = 'Other';
    expect(flows.dirty).toBe(true);
  });
  it('fills in the only camera and a service', () => {
    flows.data = { ...data(), services: [{ id: 's9', kind: 'gemini' } as FlowData['services'][number]] };
    const f = flows.fill(templates()[4]!.make());
    expect(byType(f, 'ask').cfg.service).toBe('s9');
    expect(defaultsOf('ask').service).toBe('');
  });
});

describe('switches and runs', () => {
  const made = () => {
    const f = templates()[0]!.make();
    startOf(f).cfg.cams = [{ device: 'a', channel: 1 }];
    for (const n of f.nodes) if (n.type === 'ask') n.cfg.service = 's1';
    for (const n of f.nodes) if (isSender(n.type)) n.cfg.chats = ['1'];
    return f;
  };
  it('a block that is off needs nothing and sends nothing', () => {
    const f = made(), ask = byType(f, 'ask');
    delete ask.cfg.question;
    expect(errors(f)).toEqual(['empty:question']);
    ask.off = true;
    expect(errors(f)).toEqual([]);
    expect(sendsOf(f)).not.toContain(ask);
    for (const n of f.nodes) if (isFirst(f, n.id)) n.off = true;
    expect(errors(f)).toContain('event_off');
  });
  it('grown blocks push the ones below down, once', () => {
    const f = made();
    tidy(f, h);
    const before = f.nodes.map((n) => n.y);
    spread(f, h);
    expect(f.nodes.map((n) => n.y)).toEqual(before);
    const tall = (n: { type: string }) => (n.type === 'start' ? 140 : 64);
    spread(f, tall as typeof h);
    for (const e of f.edges.filter((x) => x.from === startOf(f).id)) expect(nodeOf(f, e.to)!.y).toBe(170);
  });
  it('flips a block, and undo takes it back', () => {
    const f = made();
    flows.open(f);
    const id = byType(f, 'ask').id;
    flows.flip(id);
    expect(nodeOf(flows.flow!, id)!.off).toBe(true);
    flows.undo();
    expect(nodeOf(flows.flow!, id)!.off).toBeUndefined();
    flows.close();
  });
});
