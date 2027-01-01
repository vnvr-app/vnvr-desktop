// CPU, memory and GPU the app uses, as the shell measures it (src-tauri/src/usage.rs).
import { invoke } from '@tauri-apps/api/core';
import { isTauri } from '../core/tauri.ts';
import { useMock } from '../core/platform.ts';

export interface UsagePart {
  /** Percent of the whole machine, all cores together. */
  cpu: number;
  /** Bytes. */
  memory: number;
  /** Percent of the graphics engine VNVR keeps busiest; null where the system does not say. */
  gpu?: number | null;
}

export interface Usage {
  /** The window and what draws it. */
  app: UsagePart;
  /** vnvr-core. */
  service: UsagePart;
  /** What the service runs: video and AI. */
  helpers: UsagePart;
  /** Bytes of memory in this computer; 0 or missing where the system does not say. */
  memoryTotal?: number;
}

export const usageTotal = (u: Usage): UsagePart => {
  const parts = [u.app, u.service, u.helpers];
  const gpus = parts.map((p) => p.gpu).filter((g) => g != null);
  return {
    cpu: parts.reduce((n, p) => n + p.cpu, 0),
    memory: parts.reduce((n, p) => n + p.memory, 0),
    gpu: gpus.length ? gpus.reduce((n, g) => n + g, 0) : null,
  };
};

export interface Meter {
  name: 'CPU' | 'RAM' | 'GPU';
  /** 0 to 100: how full the meter is. */
  level: number;
  text: string;
  /** The same for above the meter: at most three characters, and the unit on its own line. */
  short: string;
  unit: string;
  /** Worth a look: little is left for anything else. */
  tone: '' | 'warn' | 'danger';
}

/** Steps of a meter. */
export const STEPS = 8;

/** Whole steps lit, one at least: a part of a step looks like a smudge. */
export const steps = (level: number): number => Math.max(1, Math.round((level / 100) * STEPS));

/** The small meters of the rail, each against the whole computer. */
export function meters(u: Usage): Meter[] {
  const total = usageTotal(u);
  const meter = (name: Meter['name'], percent: number, text: string, short = `${Math.round(percent)}`, unit = '%'): Meter => {
    const level = Math.min(100, Math.max(0, percent));
    return { name, level, text, short, unit, tone: level >= 90 ? 'danger' : level >= 70 ? 'warn' : '' };
  };
  return [
    meter('CPU', total.cpu, formatPercent(total.cpu)),
    meter('RAM', u.memoryTotal ? (total.memory / u.memoryTotal) * 100 : 0, formatMemory(total.memory), shortMemory(total.memory), 'GB'),
    ...(total.gpu == null ? [] : [meter('GPU', total.gpu, formatPercent(total.gpu))]),
  ];
}

export function formatMemory(bytes: number): string {
  const mb = bytes / 1024 / 1024;
  return mb < 1000 ? `${Math.round(mb)} MB` : `${(mb / 1024).toFixed(1)} GB`;
}

/** In GB: 0.8, 12. */
export function shortMemory(bytes: number): string {
  const gb = bytes / 1024 ** 3;
  return `${gb < 9.95 ? gb.toFixed(1) : Math.round(gb)}`;
}

export const formatPercent = (percent: number): string => `${percent < 10 ? percent.toFixed(1) : Math.round(percent)}%`;

/** False in a browser on a VNVR Server, which cannot measure it. */
export const canMeasure = (): boolean => isTauri() || useMock;

/** Null where it cannot be measured: a browser on a VNVR Server. */
export async function readUsage(): Promise<Usage | null> {
  if (isTauri()) return invoke<Usage>('app_usage');
  if (!useMock) return null;
  const mb = 1024 * 1024;
  const wobble = () => Math.random();
  return {
    app: { cpu: 6 + wobble() * 2, memory: (420 + wobble() * 10) * mb, gpu: 5 + wobble() * 2 },
    service: { cpu: 1 + wobble(), memory: (95 + wobble() * 3) * mb, gpu: 0 },
    helpers: { cpu: 4 + wobble() * 2, memory: (310 + wobble() * 8) * mb, gpu: 9 + wobble() * 3 },
    memoryTotal: 8 * 1024 * mb,
  };
}
