// What the desktop adds around the shared papers code: saved papers read back
// defensively (they may come from a restored backup or a phone), a signature
// small enough for a UI setting, and the finished HTML locked down.

import { SIGN_H, SIGN_W, strokePath, type Acceptance, type Line, type Quote, type Signature, type Who } from '../installer-shared/papers/model.ts';
import { esc } from '../installer-shared/papers/html.ts';
import type { Plan } from '../installer-shared/plan/types.ts';

/** The longest value settings.set takes (core validSetting). */
export const SETTING_MAX = 4096;
export const MAX_POINTS = 400;
export const MAX_STROKES = 80;

/* eslint-disable @typescript-eslint/no-explicit-any */
const list = (v: unknown): any[] => (Array.isArray(v) ? v : []);
const text = (v: unknown) => (typeof v === 'string' ? v : '');
const num = (v: unknown) => (Number.isFinite(Number(v)) ? Number(v) : 0);

const who = (v: any): Who => ({ name: text(v?.name), phone: text(v?.phone) || undefined, address: text(v?.address) || undefined });
const project = (v: any) => ({ name: text(v?.name), address: text(v?.address) || undefined });

const line = (l: any): Line => ({ name: text(l?.name), unit: text(l?.unit) || undefined, price: num(l?.price), qty: num(l?.qty) });

/** Only paths that strokePath makes: a move, then lines, whole numbers. */
export const cleanSignature = (v: unknown): Signature => list(v).filter((d): d is string => typeof d === 'string' && /^M[\d ]+(L[\d ]+|l1 1)$/.test(d));

/** A plan with every list present and every coordinate a number: html.ts writes them unescaped. */
export function cleanPlan(v: any): Plan | undefined {
  if (!v || typeof v !== 'object') return undefined;
  return {
    note: text(v.note),
    floors: list(v.floors).map((f) => ({
      name: text(f?.name),
      walls: list(f?.walls).map((w) => [num(w?.[0]), num(w?.[1]), num(w?.[2]), num(w?.[3])]),
      roads: list(f?.roads).map((r) => [num(r?.[0]), num(r?.[1]), num(r?.[2]), num(r?.[3])]),
      labels: list(f?.labels).map((l) => [num(l?.[0]), num(l?.[1]), text(l?.[2])]),
      cams: list(f?.cams).map((c) => ({ x: num(c?.x), y: num(c?.y), dir: num(c?.dir), lens: ['2.8', '4', '6', '12'].includes(c?.lens) ? c.lens : '2.8', range: num(c?.range), note: text(c?.note), deviceId: text(c?.deviceId) || undefined })),
      notes: list(f?.notes).map((n) => ({ x: num(n?.x), y: num(n?.y), text: text(n?.text) })),
    })),
  };
}

export const cleanQuote = (v: any): Quote => ({ installer: who(v?.installer), customer: who(v?.customer), project: project(v?.project), lines: list(v?.lines).map(line), note: text(v?.note) });

export const cleanAcceptance = (v: any): Acceptance => ({
  installer: who(v?.installer),
  customer: who(v?.customer),
  project: project(v?.project),
  devices: list(v?.devices).map((d) => ({ id: text(d?.id), name: text(d?.name), model: text(d?.model) || undefined, channels: num(d?.channels) })),
  items: list(v?.items).map((i) => ({ label: text(i?.label), ok: i?.ok === true })),
  note: text(v?.note),
  warrantyMonths: num(v?.warrantyMonths),
  customerSign: cleanSignature(v?.customerSign),
  installerSign: cleanSignature(v?.installerSign),
  plan: cleanPlan(v?.plan),
  at: num(v?.at),
});

const points = (d: string): [number, number][] => {
  const n = (d.replace(/l1 1$/, '').match(/\d+/g) ?? []).map(Number);
  return Array.from({ length: n.length >> 1 }, (_, i) => [n[2 * i], n[2 * i + 1]]);
};

/** Drops every other point until the signature fits in a setting; strokes keep their ends. */
export function fitSignature(sign: Signature, max = SETTING_MAX): Signature {
  let out = sign;
  while (JSON.stringify(out).length > max) {
    const next = out.map((d) => {
      const p = points(d);
      return p.length > 2 ? strokePath(p.filter((_, i) => i % 2 === 0 || i === p.length - 1)) : d;
    });
    if (next.join() === out.join()) return next.slice(0, Math.floor(next.length / 2));
    out = next;
  }
  return out;
}

/** A pointer position inside a box of `width` × `height` pixels, in signature units. */
export const signPoint = (x: number, y: number, width: number, height: number): [number, number] => [(x * SIGN_W) / (width || 1), (y * SIGN_H) / (height || 1)];

/**
 * The paper as it leaves the app: nothing in it may run or load, whatever a
 * customer's name or a saved record holds. `hint` shows on screen only.
 */
export function sealPaper(html: string, hint = ''): string {
  const sealed = html.replace('<meta charset="utf-8">', `<meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">`);
  if (!hint) return sealed;
  return sealed.replace('</style>', '.hint{background:#fff3cd;padding:8px 12px;margin-bottom:16px}@media print{.hint{display:none}}</style>').replace('<body>', () => `<body><div class="hint">${esc(hint)}</div>`);
}
