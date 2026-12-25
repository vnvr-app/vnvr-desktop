// Short messages at the bottom of the window, e.g. "Clip saved".

export interface Toast {
  id: number;
  text: string;
  kind: 'ok' | 'danger';
  /** Optional button, e.g. Show in folder. */
  action?: { label: string; run: () => void };
}

export const toasts = $state<Toast[]>([]);
let seq = 0;

export function toast(text: string, opts: { kind?: Toast['kind']; action?: Toast['action']; ms?: number } = {}): void {
  const id = ++seq;
  toasts.push({ id, text, kind: opts.kind ?? 'ok', action: opts.action });
  setTimeout(() => dismiss(id), opts.ms ?? 6000);
}

export function dismiss(id: number): void {
  const i = toasts.findIndex((t) => t.id === id);
  if (i >= 0) toasts.splice(i, 1);
}
