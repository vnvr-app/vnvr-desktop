// The words, pictures and settings of each scenario block.
import type { Component } from 'svelte';
import type { AIDetector, AIModule, AICloudService, Device, FlowCam, FlowCfg, FlowNeed, FlowNode, FlowNodeType, FlowProblem, FlowSender, IdentityProvider, NotifyIdentity, SpeechSettings, SpeechVoice, Zone } from '../../core/types.ts';
import { newKey } from './call.ts';
import { t, currentLanguage } from '../i18n.svelte.ts';
import { moduleLabel } from '../modules.ts';
import { classLabel, ruleTypeLabel } from '../event-labels.ts';
import { providerName } from '../alert-text.ts';
import { CHAT_LOGOS } from '../chat-logos.ts';
import { mainPort, SHAPES, isFirst, nodeOf, portsOf, startOf, type Graph } from './graph.ts';
import Play from '@lucide/svelte/icons/play';
import User from '@lucide/svelte/icons/user';
import Car from '@lucide/svelte/icons/car';
import Dog from '@lucide/svelte/icons/dog';
import Cat from '@lucide/svelte/icons/cat';
import Flame from '@lucide/svelte/icons/flame';
import Smartphone from '@lucide/svelte/icons/smartphone';
import HardHat from '@lucide/svelte/icons/hard-hat';
import Backpack from '@lucide/svelte/icons/backpack';
import ScanEye from '@lucide/svelte/icons/scan-eye';
import Footprints from '@lucide/svelte/icons/footprints';
import RectangleEllipsis from '@lucide/svelte/icons/rectangle-ellipsis';
import Cctv from '@lucide/svelte/icons/cctv';
import AlarmClock from '@lucide/svelte/icons/alarm-clock';
import RadioReceiver from '@lucide/svelte/icons/radio-receiver';
import ScanFace from '@lucide/svelte/icons/scan-face';
import Sparkles from '@lucide/svelte/icons/sparkles';
import ListChecks from '@lucide/svelte/icons/list-checks';
import Clock from '@lucide/svelte/icons/clock';
import Camera from '@lucide/svelte/icons/camera';
import BellRing from '@lucide/svelte/icons/bell-ring';
import Volume2 from '@lucide/svelte/icons/volume-2';
import CodeXml from '@lucide/svelte/icons/code-xml';
import Webhook from '@lucide/svelte/icons/webhook';
import Bookmark from '@lucide/svelte/icons/bookmark';
import Hourglass from '@lucide/svelte/icons/hourglass';
import Globe from '@lucide/svelte/icons/globe';
import Split from '@lucide/svelte/icons/split';
import BellMinus from '@lucide/svelte/icons/bell-minus';
import Flag from '@lucide/svelte/icons/flag';

/** What the blocks may refer to on this computer. */
export interface FlowData {
  devices: Device[];
  detectors: AIDetector[];
  active: string;
  services: AICloudService[];
  people: { id: string; name: string }[];
  /** Groups of the vehicle list. */
  groups: string[];
  /** Accounts messages are sent from. */
  identities: NotifyIdentity[];
  speech: SpeechSettings | null;
  /** Voices of the services there is a key for. */
  voices: SpeechVoice[];
  /** Areas and lines of the chosen cameras, by camera key. */
  zones: Record<string, Zone[]>;
}
export const noData = (): FlowData => ({ devices: [], detectors: [], active: '', services: [], people: [], groups: [], identities: [], speech: null, voices: [], zones: {} });

/** Reads where a block names no voice. */
export const usedVoice = (d: FlowData) => d.speech?.used ?? 'computer';
export const serviceLabel = (voice: string) => (voice.startsWith('azure:') ? 'Microsoft' : voice.startsWith('google:') ? 'Google' : t('This computer'));
/** "Hoài My (female)". */
export function voiceLabel(d: FlowData, id: string): string {
  if (id === 'computer') return t('Voice of this computer');
  const v = d.voices.find((x) => x.id === id);
  const name = v?.name ?? id.replace(/^[a-z]+:[a-z]{2,3}-[A-Z]{2}-/, '').replace(/Neural$/, '');
  return v?.gender === 'female' ? t('{name} (female)', { name }) : v?.gender === 'male' ? t('{name} (male)', { name }) : name;
}
/** The name of an area or a line, or its number among its kind. */
export function zoneName(l: readonly Zone[], id: string): string {
  const z = l.find((x) => x.id === id);
  if (!z) return t('One zone');
  const n = l.filter((x) => (x.type === 'line') === (z.type === 'line')).indexOf(z) + 1;
  return z.name || (z.type === 'line' ? t('Line {n}', { n }) : t('Zone {n}', { n }));
}

export type Group = 'see' | 'event' | 'check' | 'data' | 'act' | 'flow';
export const GROUPS: Group[] = ['see', 'event', 'check', 'data', 'act', 'flow'];
export function groupLabel(g: Group): string {
  switch (g) {
    case 'see':
      return t('Detect', { context: 'scenario' });
    case 'event':
      return t('Other events');
    case 'check':
      return t('Check and branch');
    case 'data':
      return t('Get a picture');
    case 'act':
      return t('Do something');
    default:
      return t('Wait and finish');
  }
}
export function groupHint(g: Group): string {
  switch (g) {
    case 'see':
      return t('From the AI models on this computer');
    case 'event':
      return t('These also start a scenario');
    case 'check':
      return t('Each result goes its own way');
    default:
      return '';
  }
}

const GROUP_OF: Record<FlowNodeType, Group> = {
  start: 'flow', see: 'see', behave: 'event', plate: 'event', device: 'event', clock: 'event', call: 'event', http: 'act', python: 'act', cond: 'check', face: 'check', ask: 'check', list: 'check', hours: 'check',
  snap: 'data', zalo: 'act', tele: 'act', zchat: 'act', notice: 'act', hook: 'act', mark: 'act', speak: 'act', wait: 'flow', once: 'check', end: 'flow',
};
export const groupOf = (type: FlowNodeType) => GROUP_OF[type];
export type Tone = 'logo' | 'brand' | 'indigo' | 'amber' | 'violet' | 'green' | 'plain';
const TONES: Record<Group, Tone> = { see: 'indigo', event: 'indigo', check: 'amber', data: 'violet', act: 'green', flow: 'plain' };
export const toneOf = (type: FlowNodeType): Tone => (type === 'start' ? 'brand' : isSender(type) ? 'logo' : TONES[GROUP_OF[type]]);

const ICONS: Record<FlowNodeType, Component<any>> = {
  start: Play, see: ScanEye, behave: Footprints, plate: RectangleEllipsis, device: Cctv, clock: AlarmClock, call: RadioReceiver, face: ScanFace, ask: Sparkles, list: ListChecks, hours: Clock,
  snap: Camera, zalo: CHAT_LOGOS.zalo, tele: CHAT_LOGOS.telegram, zchat: CHAT_LOGOS.zalochat, notice: BellRing, hook: Webhook, mark: Bookmark, speak: Volume2, http: Globe, python: CodeXml, cond: Split, wait: Hourglass, once: BellMinus, end: Flag,
};
const CLASS_ICONS: Record<string, Component<any>> = {
  person: User, vehicle: Car, dog: Dog, cat: Cat, fire: Flame, smoke: Flame, phone: Smartphone, helmet: HardHat, 'no-helmet': HardHat, bag: Backpack, suitcase: Backpack,
};
export const iconOf = (n: Pick<FlowNode, 'type' | 'cfg'>): Component<any> => (n.type === 'see' && CLASS_ICONS[n.cfg.class ?? '']) || ICONS[n.type];

export const thingLabel = (cls: string) => (cls === 'vehicle' ? t('Vehicle') : classLabel(cls));
const VEHICLES = ['bicycle', 'car', 'motorbike', 'motorcycle', 'bus', 'truck'];
export interface FlowThing {
  cls: string;
  model: AIDetector;
}
/** What the models on this computer find: people, vehicles of any kind, and each kind of the user's own models. */
export function thingsOf(d: FlowData): FlowThing[] {
  const res = new Map<string, FlowThing>();
  const sorted = d.detectors.filter((x) => !x.error).sort((a, b) => Number(b.id === d.active) - Number(a.id === d.active));
  for (const model of sorted) for (const c of model.classes) {
    const cls = VEHICLES.includes(c) ? 'vehicle' : c;
    if (!res.has(cls)) res.set(cls, { cls, model });
  }
  const rank = (c: string) => (c === 'person' ? 0 : c === 'vehicle' ? 1 : 2);
  return [...res.values()].sort((a, b) => rank(a.cls) - rank(b.cls));
}

const PY_START = `def run(data):
    print(data)
    return {"ok": True}
`;

export function defaultsOf(type: FlowNodeType): FlowCfg {
  const text = t('{camera} at {time}', { camera: '{camera}', time: '{time}' });
  switch (type) {
    case 'start':
      return { cams: [], rest: 60, busy: 'skip' };
    case 'see':
      return { class: 'person' };
    case 'behave':
      return { rule: 'loiter' };
    case 'device':
      return { kind: 'loss' };
    case 'clock':
      return { every: 300 };
    case 'call':
      return { key: newKey() };
    case 'http':
      return { method: 'POST', body: 'json', raw: `{\n  "text": "${text}"\n}` };
    case 'python':
      return { key: newKey(), code: PY_START, fields: [{ name: 'camera', value: '{camera}' }, { name: 'time', value: '{time}' }] };
    case 'cond':
      return { left: 'answer', op: 'has', value: '' };
    case 'face':
      return { wait: 15 };
    case 'ask':
      return { service: '', question: '', fail: 'unsure' };
    case 'hours':
      return { from: '22:00', to: '06:00' };
    case 'zalo':
    case 'zchat':
    case 'tele':
      return { text, picture: true };
    case 'notice':
      return { text };
    case 'mark':
      return { label: t('Look again') };
    case 'speak':
      return { where: 'computer', text: '', volume: 70 };
    case 'wait':
      return { secs: 30 };
    case 'once':
      return { gap: 600 };
    default:
      return {};
  }
}

/** The plain name of a block, in the palette. */
export function typeLabel(type: FlowNodeType): string {
  switch (type) {
    case 'start':
      return t('Start', { context: 'scenario' });
    case 'see':
      return t('Detect', { context: 'scenario' });
    case 'behave':
      return t('Behaviour');
    case 'plate':
      return t('Licence plate read');
    case 'device':
      return t('Camera reports');
    case 'clock':
      return t('On a timer');
    case 'call':
      return t('Receive a webhook');
    case 'face':
      return t('Recognise a person');
    case 'ask':
      return t('Ask AI');
    case 'list':
      return t('Plate on the list');
    case 'hours':
      return t('Between hours');
    case 'snap':
      return t('Take a picture');
    case 'zalo':
      return t('Send with Zalo Bot');
    case 'zchat':
      return t('Send with Zalo Chat');
    case 'tele':
      return t('Send to Telegram');
    case 'notice':
      return t('Notify in the app');
    case 'hook':
      return t('Send to a webhook');
    case 'http':
      return t('Call an API');
    case 'python':
      return t('Run Python');
    case 'cond':
      return t('Compare a value');
    case 'mark':
      return t('Save to Events');
    case 'speak':
      return t('Play on a speaker');
    case 'wait':
      return t('Wait');
    case 'once':
      return t('Do not repeat');
    default:
      return t('End', { context: 'scenario' });
  }
}

export function deviceKindLabel(k: string | undefined): string {
  return k === 'tamper' ? t('Camera covered') : k === 'motion' ? t('Motion') : t('No picture from the camera');
}
/** A length of time in the largest whole unit. */
export function spanText(s: number): string {
  if (s >= 172800 && s % 86400 === 0) return t('{n} days', { n: s / 86400 });
  if (s >= 3600 && s % 3600 === 0) return s === 3600 ? t('1 hour') : t('{n} hours', { n: s / 3600 });
  if (s >= 60 && s % 60 === 0) return t('{n} min', { n: s / 60 });
  return t('{n} seconds', { n: s });
}
export const everyText = (s: number) => (s === 60 ? t('Every minute') : s === 3600 ? t('Every hour') : t('Every {time}', { time: spanText(s) }));
/** Monday first; 0 is Sunday. */
export const WEEK = [1, 2, 3, 4, 5, 6, 0];
export const dayName = (d: number) => new Intl.DateTimeFormat(currentLanguage(), { weekday: 'short' }).format(new Date(2026, 0, 4 + d));
export function daysText(l: readonly number[] | undefined): string {
  return !l?.length || l.length === 7 ? t('Every day') : WEEK.filter((d) => l.includes(d)).map(dayName).join(', ');
}
/** "has", between two values. */
export function opLabel(op: FlowCfg['op']): string {
  switch (op) {
    case 'not':
      return t('is not', { context: 'compare' });
    case 'has':
      return t('contains', { context: 'compare' });
    case 'hasnot':
      return t('does not contain', { context: 'compare' });
    case 'more':
      return t('is greater than', { context: 'compare' });
    case 'less':
      return t('is less than', { context: 'compare' });
    case 'empty':
      return t('is empty', { context: 'compare' });
    case 'filled':
      return t('is not empty', { context: 'compare' });
    default:
      return t('is', { context: 'compare' });
  }
}
export const camKey = (c: FlowCam) => `${c.device}:${c.channel}`;
export function camName(d: FlowData, c: FlowCam): string {
  const dev = d.devices.find((x) => x.id === c.device);
  return dev?.channels.find((x) => x.index === c.channel)?.name || dev?.name || t('Removed camera');
}
export const serviceName = (d: FlowData, id: string | undefined) => d.services.find((s) => s.id === id)?.name ?? '';

// ---- blocks that send through an account of Settings, Notifications ----

/** Which provider a block sends through. */
export const SENDERS: Record<FlowSender, IdentityProvider> = { tele: 'telegram', zalo: 'zalo', zchat: 'zalochat' };
export const isSender = (type: string): type is FlowSender => Object.hasOwn(SENDERS, type);
export const accountsOf = (type: FlowSender, d: FlowData) => d.identities.filter((x) => x.provider === SENDERS[type]);
/** The account a block sends from. A block that names none means the bot VNVR had before there could be several: its id is the provider's name. */
export function accountOf(type: FlowSender, identity: string | undefined, d: FlowData): NotifyIdentity | undefined {
  return accountsOf(type, d).find((x) => x.id === (identity || SENDERS[type]));
}
/** The account to fill in for a new block: the only one there is. */
export function onlyAccount(type: FlowNodeType, d: FlowData): string | undefined {
  const l = isSender(type) ? accountsOf(type, d) : [];
  return l.length === 1 ? l[0]!.id : undefined;
}
/** Names of the chats a block sends to. */
export function chatsText(n: Pick<FlowNode, 'type' | 'cfg'>, d: FlowData): string {
  const i = isSender(n.type) ? accountOf(n.type, n.cfg.identity, d) : undefined;
  return n.cfg.chats?.length ? n.cfg.chats.map((x) => i?.chats.find((c) => c.id === x)?.name || x).join(', ') : t('Nobody chosen to send to');
}
const low = (s: string) => s.charAt(0).toLocaleLowerCase() + s.slice(1);
const quote = (s: string) => `“${s}”`;

export function titleOf(n: Pick<FlowNode, 'type' | 'cfg'>, first: boolean, d: FlowData): string {
  const c = n.cfg;
  switch (n.type) {
    case 'see': {
      if (!c.class) return typeLabel('see');
      const thing = low(thingLabel(c.class));
      return first ? t('{thing} seen', { thing }) : t('Any {thing} there?', { thing });
    }
    case 'behave':
      return c.rule ? ruleTypeLabel(c.rule) : typeLabel('behave');
    case 'device':
      return deviceKindLabel(c.kind);
    case 'clock':
      return c.at ? t('At {time}', { time: c.at }) : everyText(c.every ?? 300);
    case 'face':
      return t('Somebody you know?');
    case 'ask': {
      const name = serviceName(d, c.service);
      return name ? t('Ask {name}', { name }) : typeLabel('ask');
    }
    case 'list':
      return t('Is the plate on the list?');
    case 'hours':
      return t('Is it between these hours?');
    case 'cond': {
      const what = `${tokenLabel(c.left ?? 'answer')}${c.pick && DEEP.includes(c.left ?? '') ? ` (${c.pick})` : ''} ${opLabel(c.op)}`;
      return c.op === 'empty' || c.op === 'filled' ? `${what}?` : `${what} ${quote(c.value || '…')}?`;
    }
    case 'wait':
      return t('Wait {time}', { time: spanText(c.secs ?? 30) });
    case 'once':
      return t('First time in {time}?', { time: spanText(c.gap ?? 600) });
    default:
      return typeLabel(n.type);
  }
}

/** The words of {camera} and the others, as the user sees them. */
export function tokens(): [key: string, label: string][] {
  return [['camera', t('Camera')], ['time', t('Time')], ['person', t('Name of the person')], ['plate', t('Licence plate')], ['answer', t('AI answer')], ['reply', 'Response'], ['status', 'API status'], ['data', 'Webhook data'], ['picture', t('Picture (base64)')]];
}
export const tokenLabel = (k: string) => tokens().find(([x]) => x === k)?.[1] ?? k;
/** A value to try a block with. */
export function sampleValue(k: string, d: FlowData, cam: FlowCam | undefined, last: (kind: 'reply' | 'data') => string): string {
  switch (k) {
    case 'camera':
      return cam ? camName(d, cam) : t('Camera');
    case 'time':
      return new Date().toLocaleTimeString('en-GB').slice(0, 5);
    case 'plate':
      return '51A12345';
    case 'status':
      return '200';
    case 'reply':
    case 'data':
      return last(k);
    default:
      return '';
  }
}
/** Whose values can be taken one by one: {reply.data.0.name}. */
const DEEP = ['reply', 'data'];
const swap = (s: string, k: string, from: string, to: string) => (DEEP.includes(k) ? s.replaceAll(`{${from}.`, `{${to}.`) : s).replaceAll(`{${from}}`, `{${to}}`);
export const shown = (s = '') => tokens().reduce((x, [k, l]) => swap(x, k, k, l), s);
export const stored = (s = '') => tokens().reduce((x, [k, l]) => swap(x, k, l, k), s);
/** Whether {inside} is a value to fill in, as shown. */
export const isToken = (inside: string) => tokens().some(([k, l]) => inside === l || inside === k || (DEEP.includes(k) && (inside.startsWith(`${l}.`) || inside.startsWith(`${k}.`))));

/** The line under a block's name. */
export function detailOf(n: Pick<FlowNode, 'type' | 'cfg'>, d: FlowData, cams: FlowCam[] = []): string {
  const c = n.cfg;
  const zone = () => (c.zone ? zoneName(d.zones[cams[0] ? camKey(cams[0]) : ''] ?? [], c.zone) : '');
  const join = (...x: string[]) => x.filter(Boolean).join(' · ');
  switch (n.type) {
    case 'start':
      return join((c.cams ?? []).map((x) => camName(d, x)).join(', ') || t('No camera chosen'), c.from && c.to ? t('{from} to {to}', { from: c.from, to: c.to }) : t('all day'));
    case 'see':
      return join(thingsOf(d).find((x) => x.cls === c.class)?.model.name ?? t('No model here finds this'), zone(), c.hold ? t('in view for {time}', { time: spanText(c.hold) }) : '');
    case 'behave':
      return zone() || t('As set on the camera');
    case 'plate':
      return t('Of a vehicle that passes');
    case 'device':
      return t('From the camera or recorder');
    case 'clock':
      return c.at ? daysText(c.days) : t('While the scenario is active');
    case 'call':
      return t('When another system calls VNVR');
    case 'face':
      return c.people?.length ? c.people.map((id) => d.people.find((p) => p.id === id)?.name ?? t('Removed person')).join(', ') : t('Everybody saved');
    case 'ask':
      return c.question ? quote(c.question) : t('No question yet');
    case 'list':
      return c.group || t('Every listed vehicle');
    case 'hours':
      return t('{from} to {to}', { from: c.from ?? '', to: c.to ?? '' });
    case 'snap':
      return join(c.cam ? camName(d, c.cam) : t('The camera that saw it'), c.object ? t('close to what was seen') : t('whole picture'));
    case 'zalo':
    case 'zchat':
    case 'tele':
      return noChat(n, d) || join(accountOf(n.type, c.identity, d)?.name ?? '', chatsText(n, d), c.picture ? t('with the picture') : '');
    case 'notice':
      return c.loud ? t('Shown, with a sound') : t('Shown under the bell');
    case 'hook':
      return host(c.url) || t('No address yet');
    case 'http':
      return `${c.method ?? 'GET'} · ${host(c.url) || t('No address yet')}`;
    case 'python':
      return !c.internet ? t('In a sandbox, without internet') : c.hosts?.includes('*') ? t('In a sandbox, with any site') : t('In a sandbox, only to {hosts}', { hosts: c.hosts?.join(', ') || '…' });
    case 'cond':
      return t('On what earlier blocks found out');
    case 'mark':
      return t('Label: {label}', { label: c.label ?? '' });
    case 'speak':
      return join(c.text ? quote(shown(c.text)) : t('Nothing to say yet'), c.where === 'remote' ? host(c.url) || t('No address yet') : t('This computer'));
    case 'wait':
      return t('Then the next block');
    case 'once':
      return t('Counted on each camera');
    default:
      return '';
  }
}
/** Says why a block cannot send: no account, one that is signed out, or no chat. */
export function noChat(n: Pick<FlowNode, 'type' | 'cfg'>, d: FlowData): string {
  if (!isSender(n.type)) return '';
  const provider = providerName(SENDERS[n.type]), i = accountOf(n.type, n.cfg.identity, d);
  if (!i) return accountsOf(n.type, d).length ? t('No {provider} account is chosen.', { provider }) : t('There is no {provider} account yet.', { provider });
  if (i.state === 'lost') return n.type === 'zchat' ? t('{name} is signed out.', { name: i.name }) : t('The token of {name} is no longer accepted.', { name: i.name });
  if (i.state === 'token') return t('{name} has no token.', { name: i.name });
  if (!i.chats.length) return t('No chat is linked to {name} yet.', { name: i.name });
  return n.cfg.chats?.length && !n.cfg.chats.some((x) => i.chats.some((y) => y.id === x)) ? t('Those you chose are no longer linked to {name}. Choose again.', { name: i.name }) : '';
}
/** The address may hold a secret: only its host is shown. */
export function host(url: string | undefined): string {
  try {
    return new URL(url ?? '').host;
  } catch {
    return '';
  }
}

export function portLabel(p: string): string {
  switch (p) {
    case 'yes':
      return t('Yes', { context: 'answer' });
    case 'no':
      return t('No', { context: 'answer' });
    case 'unsure':
      return t('Not sure');
    case 'known':
      return t('Known');
    case 'stranger':
      return t('Stranger');
    default:
      return '';
  }
}
/** "Not sure" of a face is one that was not seen well. */
export const portText = (n: Pick<FlowNode, 'type'>, p: string) => (n.type === 'face' && p === 'unsure' ? t('Face not clear') : n.type === 'http' || n.type === 'python' ? (p === 'yes' ? t('Succeeded') : t('Failed', { context: 'request' })) : portLabel(p));

/** A step in words, for the summary: "send to Zalo". */
export function phrase(n: FlowNode, d: FlowData): string {
  const c = n.cfg;
  switch (n.type) {
    case 'zalo':
    case 'zchat':
    case 'tele': {
      const name = accountOf(n.type, c.identity, d)?.name ?? providerName(SENDERS[n.type]);
      return c.chats?.length ? t('send through {name}: {to}', { name, to: chatsText(n, d) }) : t('send through {name}', { name });
    }
    case 'notice':
      return t('notify in the app');
    case 'hook':
    case 'http':
      return t('call {host}', { host: host(c.url) || t('another system') });
    case 'python':
      return t('run Python code');
    case 'mark':
      return t('save to Events as {label}', { label: c.label ?? '' });
    case 'speak':
      return c.text ? t('say {text}', { text: quote(shown(c.text)) }) : t('play on a speaker');
    case 'snap':
      return t('take a picture');
    default:
      return low(titleOf(n, false, d));
  }
}
/** "If yes", "If a stranger"… */
export function condition(n: FlowNode, p: string, first: boolean, d: FlowData): string {
  if (first || SHAPES[n.type].ports.length < 2) return t('When: {event}', { event: low(titleOf(n, true, d)) });
  return answered(n, p, first, d);
}
/** A question with its answer. */
export function answered(n: Pick<FlowNode, 'type' | 'cfg'>, p: string, first: boolean, d: FlowData): string {
  const title = titleOf(n, first, d);
  return `${title}${title.endsWith('?') ? '' : ':'} ${portText(n, p)}`;
}

export function problemText(g: Graph, p: FlowProblem, d: FlowData): string {
  const n = p.node ? nodeOf(g, p.node) : undefined;
  const name = n ? titleOf(n, isFirst(g, n.id), d).replace(/\?$/, '') : '';
  switch (p.code) {
    case 'no_camera':
      return t('Choose at least one camera');
    case 'no_event':
      return t('Add what starts it, right after Start');
    case 'not_an_event':
      return t('{name}: only a detection or an event can come right after Start', { name });
    case 'event_inside':
      return t('{name}: this block must come right after Start, and only there', { name });
    case 'unreachable':
      return t('{name}: not joined to the scenario', { name });
    case 'zone_many_cameras':
      return t('{name}: a zone belongs to one camera. Choose one camera, or the whole picture', { name });
    case 'bad_json':
      return t('{name}: the JSON to send is not valid', { name });
    case 'event_off':
      return t('{name}: switched off, so nothing can start the scenario', { name });
    case 'no_action':
      return t('Nothing is done yet: add a block of “Do something”');
    case 'empty':
      if (p.field === 'chats') return n?.type === 'start' ? t('{name}: choose who is told when a step fails', { name }) : t('{name}: choose at least one person or group to send to', { name });
      return t('{name}: fill in “{field}”', { name, field: fieldLabel(p.field ?? '') });
    case 'open_branch':
      return t('{name}: nothing follows “{port}”', { name, port: n ? portText(n, p.port ?? '') || t('next') : '' });
    default:
      return t('{name}: fill in “{field}”', { name, field: fieldLabel(p.field ?? '') });
  }
}
export function fieldLabel(f: string): string {
  switch (f) {
    case 'class':
      return t('What to detect', { context: 'scenario' });
    case 'rule':
      return t('Behaviour');
    case 'service':
      return t('AI provider');
    case 'identity':
      return t('Send as');
    case 'question':
      return t('Question about the picture');
    case 'from':
      return t('Hours');
    case 'url':
      return 'URL';
    case 'label':
      return t('Label');
    case 'value':
      return t('Value to compare with');
    case 'key':
      return t('Key');
    case 'code':
      return 'Code';
    case 'hosts':
      return t('Sites it may reach');
    default:
      return t('Words');
  }
}

/** Something a camera lacks, in words. */
export function needText(x: FlowNeed): string {
  switch (x.what) {
    case 'ai':
      return t('Turn on AI monitoring');
    case 'model':
      return t('Use a model that finds: {thing}', { thing: low(thingLabel(x.class ?? '')) });
    case 'kind':
      return t('Report: {thing}', { thing: low(thingLabel(x.class ?? '')) });
    case 'rule':
      if (x.rule === 'line_cross') return t('Draw a line and add the rule “{rule}”', { rule: ruleTypeLabel(x.rule) });
      return t('Draw a zone and add the rule “{rule}”', { rule: ruleTypeLabel(x.rule ?? '') });
    case 'plates':
      return t('Read licence plates');
    case 'people':
      return t('Recognise people');
    case 'module':
      return t('Turn on for this computer: {name}', { name: moduleLabel(x.class as AIModule) });
    default:
      return t('This camera was removed. Take it out of the scenario');
  }
}

/** What a block took in or passed on, as [name, value]. */
/** picked: the answer row holds one value of the whole one in body, so both are told. */
export function dataRows(x: Record<string, string> | undefined, picked = true): [label: string, value: string][] {
  const names: Record<string, string> = { ...Object.fromEntries(tokens()), class: t('Detected'), rule: t('Behaviour'), text: t('Words sent'), log: 'Log' };
  return ['camera', 'time', 'class', 'rule', 'person', 'plate', 'answer', 'status', 'reply', 'data', 'text', 'log'].flatMap((k): [string, string][] => {
    const v = x?.[k];
    if (x?.body && !picked && (k === 'reply' || k === 'data') && x.body.startsWith(v?.replace(/…$/, '') ?? '')) return [];
    return v ? [[names[k]!, k === 'class' ? thingLabel(v) : k === 'rule' ? ruleTypeLabel(v) : v]] : [];
  });
}

/** The scenario in sentences, nested as it branches. */
export interface Line {
  text: string;
  strong?: boolean;
  quiet?: boolean;
  sub?: Line[];
}
export function story(g: Graph, d: FlowData): Line[] {
  const next = (id: string, p: string, seen: ReadonlySet<string>) => g.edges.filter((e) => e.from === id && e.port === p).flatMap((e) => tell(nodeOf(g, e.to)!, seen));
  const tell = (n: FlowNode, before: ReadonlySet<string>): Line[] => {
    if (before.has(n.id)) return [];
    const seen = new Set(before).add(n.id), first = isFirst(g, n.id), ps = portsOf(g, n);
    if (n.type === 'end') return [{ text: t('End', { context: 'scenario' }), quiet: true }];
    if (n.off) return first ? [] : next(n.id, mainPort(g, n) ?? '', seen);
    if (ps.length > 1 || first)
      return ps.map((p) => {
        const sub = next(n.id, p, seen);
        return { text: condition(n, p, first, d), strong: true, sub: sub.length ? sub : [{ text: t('Nothing yet'), quiet: true }] };
      });
    const s = phrase(n, d);
    return [{ text: s.charAt(0).toLocaleUpperCase() + s.slice(1) }, ...next(n.id, ps[0]!, seen)];
  };
  return next(startOf(g).id, 'out', new Set());
}
