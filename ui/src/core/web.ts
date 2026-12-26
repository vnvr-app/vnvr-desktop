// Transport of the web interface (vnvr-core --web, docs/reference/server.md): the
// same JSON-RPC as the desktop, over a WebSocket, behind the sign-in cookie.

import type { Transport } from './client.ts';
import type { Notification } from './types.ts';

/** The core wants the administrator password typed again (rpc.CodeConfirm). */
const CODE_CONFIRM = 1004;
const CODE_UNAVAILABLE = -1;

export interface WebStatus {
  setup: boolean;
  signedIn: boolean;
  version: string;
  minPassword: number;
  /** Folders of the server a browser may choose; only when signed in. */
  roots?: string[];
}

export class WebError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

export async function webStatus(): Promise<WebStatus> {
  const res = await fetch('/api/status', { cache: 'no-store' });
  if (!res.ok) throw new WebError(res.status, 'Cannot reach the VNVR service.');
  return (await res.json()) as WebStatus;
}

export async function webPost(path: 'setup' | 'login' | 'logout' | 'confirm' | 'password', body: object): Promise<void> {
  const res = await fetch(`/api/${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  if (res.ok) return;
  const out = (await res.json().catch(() => null)) as { error?: string } | null;
  throw new WebError(res.status, out?.error ?? 'Internal error');
}

/** Sends a backup file to the server; returns where the server keeps it. */
export async function webUpload(file: File): Promise<string> {
  const res = await fetch(`/api/upload?name=${encodeURIComponent(file.name)}`, { method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file });
  const out = (await res.json().catch(() => null)) as { path?: string; error?: string } | null;
  if (!res.ok || !out?.path) throw new WebError(res.status, out?.error ?? 'Internal error');
  return out.path;
}

/** Asks the person for the password again; resolves false when they decline. */
export type PasswordAsker = (method: string) => Promise<boolean>;

let asker: PasswordAsker = async () => false;
export function setPasswordAsker(f: PasswordAsker): void {
  asker = f;
}

/** Downloads a file the server saved. Backups and handover files ask for the password first. */
export async function webDownload(path: string): Promise<boolean> {
  if (/\.(vnvrbak|vnvrh)$/i.test(path) && !(await asker('file.download'))) return false;
  const a = document.createElement('a');
  a.href = `/files?path=${encodeURIComponent(path)}`;
  a.download = path.split('/').pop() ?? '';
  a.click();
  return true;
}

/** Media addresses come as paths of this server; players need them in full. */
export function absoluteMedia(value: unknown, origin: string, depth = 0): unknown {
  if (typeof value === 'string') {
    if (value.startsWith('/media/mse/')) return origin.replace(/^http/, 'ws') + value;
    if (value.startsWith('/media/')) return origin + value;
    return value;
  }
  if (depth > 3 || !value || typeof value !== 'object') return value;
  if (Array.isArray(value)) return value;
  return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, absoluteMedia(v, origin, depth + 1)]));
}

interface Pending {
  method: string;
  resolve: (v: unknown) => void;
  reject: (e: unknown) => void;
}

const lost = () => ({ code: CODE_UNAVAILABLE, message: 'Lost the connection to the VNVR service.' });

export function webTransport(onSignedOut: () => void = () => location.reload()): Transport {
  const listeners = new Set<(n: Notification) => void>();
  const pending = new Map<number, Pending>();
  let socket: Promise<WebSocket> | null = null;
  let nextId = 1;
  let retry = 1000;

  function open(): Promise<WebSocket> {
    return new Promise((resolve, reject) => {
      const ws = new WebSocket(`${location.origin.replace(/^http/, 'ws')}/rpc`);
      let ready = false;
      ws.onopen = () => {
        // The server reads lines; the session is already known by its cookie.
        ws.send(JSON.stringify({ jsonrpc: '2.0', id: 0, method: 'hello', params: { proto: 1 } }) + '\n');
      };
      ws.onmessage = (e: MessageEvent<string>) => {
        const m = JSON.parse(e.data) as { id?: number; method?: string; params?: unknown; result?: unknown; error?: unknown };
        if (m.id === undefined || m.id === null) {
          if (m.method) listeners.forEach((l) => l({ method: m.method, params: m.params } as Notification));
          return;
        }
        if (m.id === 0) {
          ready = true;
          retry = 1000;
          resolve(ws);
          return;
        }
        const p = pending.get(m.id);
        if (!p) return;
        pending.delete(m.id);
        if (m.error) p.reject(m.error);
        else p.resolve(absoluteMedia(m.result, location.origin));
      };
      ws.onclose = () => {
        socket = null;
        for (const p of pending.values()) p.reject(lost());
        pending.clear();
        if (!ready) reject(lost());
        void afterClose();
      };
    });
  }

  // Signed out (or the server restarted): back to the sign-in page. Otherwise
  // connect again, so notifications keep coming.
  async function afterClose(): Promise<void> {
    const status = await webStatus().catch(() => null);
    if (status && !status.signedIn) {
      onSignedOut();
      return;
    }
    if (!listeners.size) return;
    const wait = retry;
    retry = Math.min(retry * 2, 15_000);
    setTimeout(() => void connect().catch(() => undefined), wait);
  }

  function connect(): Promise<WebSocket> {
    socket ??= open();
    return socket;
  }

  async function send(method: string, params: unknown): Promise<unknown> {
    const ws = await connect();
    if (ws.readyState !== WebSocket.OPEN) throw lost();
    const id = nextId++;
    return new Promise((resolve, reject) => {
      pending.set(id, { method, resolve, reject });
      ws.send(JSON.stringify({ jsonrpc: '2.0', id, method, params }) + '\n');
    });
  }

  return {
    async call(method, params) {
      // The page's own session stands for the local token.
      if (method === 'hello') {
        const ws = await connect();
        if (ws.readyState !== WebSocket.OPEN) throw lost();
      }
      try {
        return await send(method, params);
      } catch (e) {
        if ((e as { code?: number }).code !== CODE_CONFIRM) throw e;
        if (!(await asker(method))) throw { code: CODE_CONFIRM, message: 'Cancelled: the password was not typed.' };
        return send(method, params);
      }
    },
    subscribe(fn) {
      listeners.add(fn);
      void connect().catch(() => undefined);
      return () => {
        listeners.delete(fn);
      };
    },
  };
}
