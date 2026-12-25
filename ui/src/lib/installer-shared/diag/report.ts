// Generated from vnvr-mobile by scripts/sync-mobile.mjs. Do not edit.
// Camera diagnostics: what the core answers, and the report to send someone. The report is
// built from an allow list: a step, a status and figures or words named here. Anything else
// in the answer is left out. Pure: runs under `node --test`.

export type Status = 'ok' | 'warn' | 'fail' | 'skip';
export type Step = { id: string; status: Status; data?: Record<string, unknown> };
export type Diagnosis = { vendor?: string; model?: string; firmware?: string; steps: Step[] };

export const STEP_IDS = ['network', 'subnet', 'reach', 'ports', 'onvif', 'login', 'channels', 'clock', 'video', 'recording', 'password'] as const;
export type StepId = (typeof STEP_IDS)[number];

const count = (v: unknown) => typeof v === 'number' && Number.isFinite(v);
const ports = (v: unknown) => Array.isArray(v) && v.every((p) => Number.isInteger(p) && p > 0 && p < 65536);
const oneOf = (...words: string[]) => (v: unknown) => typeof v === 'string' && words.includes(v);
const flag = (v: unknown) => typeof v === 'boolean';

const CODES = ['device_auth', 'device_locked', 'unreachable', 'unsupported', 'p2p_no_path', 'p2p_not_found', 'p2p_refused', 'channel_not_found', 'failed'];
const codec = oneOf('h264', 'h265', '', 'failed');

/** Per step, the data keys that may leave the phone and what each may hold. */
const ALLOWED: Record<StepId, Record<string, (v: unknown) => boolean>> = {
  network: {}, subnet: {},
  reach: { sent: count, received: count, ms: count },
  ports: { open: ports, closed: ports },
  onvif: { anonymous: flag },
  login: { code: oneOf(...CODES) },
  channels: { total: count, online: count },
  clock: { drift: count, zoneDiffers: flag },
  video: { sub: codec, main: codec },
  recording: { footage: count, searched: count },
  password: { strength: oneOf('default', 'weak') },
};

export function allowedData(step: Step): Record<string, unknown> {
  const allowed = ALLOWED[step.id as StepId] ?? {};
  return Object.fromEntries(Object.entries(step.data ?? {}).filter(([k, v]) => allowed[k]?.(v)));
}

export const tally = (steps: Step[]) => {
  const n = { ok: 0, warn: 0, fail: 0, skip: 0 };
  for (const s of steps) if (s.status in n) n[s.status]++;
  return n;
};

/** A model or firmware name as a device says it: short, plain characters. */
const plain = (s: string | undefined) => (s ?? '').replace(/[^A-Za-z0-9 ._()/+-]/g, '').slice(0, 48).trim();

export function reportText(d: Diagnosis, about: { app: string; system: string; link: 'p2p' | 'address'; at: Date }): string {
  const lines = [
    'VNVR camera diagnostics',
    `App ${about.app}, ${about.system}, ${about.at.toISOString().slice(0, 16)}Z`,
    `Device: ${[plain(d.vendor), plain(d.model), plain(d.firmware)].filter(Boolean).join(', ') || 'unknown'}; link ${about.link === 'p2p' ? 'p2p' : 'address'}`,
  ];
  for (const s of d.steps) {
    if (!(STEP_IDS as readonly string[]).includes(s.id) || !['ok', 'warn', 'fail', 'skip'].includes(s.status)) continue;
    const data = Object.entries(allowedData(s)).map(([k, v]) => `${k}=${Array.isArray(v) ? v.join('+') || '-' : String(v) || '?'}`).join(' ');
    lines.push(`${s.status.toUpperCase().padEnd(4)} ${s.id}${data ? ` ${data}` : ''}`);
  }
  return lines.join('\n');
}
