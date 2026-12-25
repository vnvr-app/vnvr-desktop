// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// What the installer's papers hold, and the sums on them. Pure: runs under `node --test`.
// A paper is built only from the fields named here, so no login, address or serial of a
// device can reach a PDF.

import type { Plan } from '../plan/types.ts';

export type Who = { name: string; phone?: string; address?: string };
export type PaperDevice = { id: string; name: string; model?: string; channels: number };
export type Line = { name: string; unit?: string; price: number; qty: number };

export type Quote = {
  installer: Who;
  customer: Who;
  project: { name: string; address?: string };
  lines: Line[];
  note: string;
};

/** A signature: SVG paths drawn in a SIGN_W × SIGN_H box. */
export type Signature = string[];
export const SIGN_W = 600;
export const SIGN_H = 300;

export type Acceptance = {
  installer: Who;
  customer: Who;
  project: { name: string; address?: string };
  devices: PaperDevice[];
  items: { label: string; ok: boolean }[];
  note: string;
  warrantyMonths: number;
  customerSign: Signature;
  installerSign: Signature;
  plan?: Plan;
  /** When it was made (ms). */
  at: number;
};

type AnyDevice = { id: string; name: string; model?: string; cached?: unknown };

export const channelCount = (d: { cached?: unknown }) => (d.cached as { channels?: unknown[] } | undefined)?.channels?.length || 1;

export const paperDevices = (devices: AnyDevice[]): PaperDevice[] =>
  devices.map((d) => ({ id: d.id, name: d.name, model: d.model, channels: channelCount(d) }));

export const total = (lines: Line[]) => lines.reduce((n, l) => n + l.price * l.qty, 0);

/** "1.050.000 đ" (vi), "1,050,000 VND". */
export function money(n: number, locale: string): string {
  const vi = locale.startsWith('vi');
  const digits = Math.round(n).toString().replace(/\B(?=(\d{3})+(?!\d))/g, vi ? '.' : ',');
  return vi ? `${digits} đ` : `${digits} VND`;
}

/** The digits typed in a price field. */
export const parsePrice = (text: string) => Number(text.replace(/\D/g, '').slice(0, 12) || 0);

/** A stroke as an SVG path, whole numbers inside the box. */
export function strokePath(points: [number, number][]): string {
  const clamp = (v: number, max: number) => Math.round(Math.min(max, Math.max(0, v)));
  const at = points.map(([x, y]) => `${clamp(x, SIGN_W)} ${clamp(y, SIGN_H)}`);
  return at.length === 1 ? `M${at[0]}l1 1` : `M${at[0]}L${at.slice(1).join(' ')}`;
}
