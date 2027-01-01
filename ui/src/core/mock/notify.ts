// Mock of the accounts messages are sent from (notify.*): any number of
// Telegram bots, Zalo bots and Zalo Chat accounts, and a webhook. Secrets stay
// here; the UI only ever sees them masked.
//
// Demo rules: a token whose secret starts with "bad" is refused, chat "404"
// does not exist, "@offline" (or a webhook host "offline.test") stands for no
// network. Linking: a token whose secret starts with "hook" is attached to a
// webhook until removeWebhook; the demo user "sends" the code LINK_DEMO_MS
// after it is shown. Signing in to Zalo Chat: the demo user scans the picture
// after SCAN_DEMO_MS and confirms as long after that.

import { RpcError } from '../client.ts';
import {
  ErrorCode,
  type BotInfo,
  type IdentityProvider,
  type NotifyChat,
  type NotifyConfig,
  type NotifyIdentity,
  type NotifyIdentitySet,
  type NotifyLinkState,
  type NotifySignIn,
  type WebhookConfig,
  type WebhookConfigSet,
} from '../types.ts';
import { CHAT_RE, MAX_CHATS, MAX_SECRET, MIN_SECRET, TOKEN_RE, validUrl, type BotProviderId } from '../../lib/notify.ts';

type Quiet = { quietStart?: string; quietEnd?: string };
interface Account extends Quiet {
  id: string;
  provider: IdentityProvider;
  name: string;
  enabled: boolean;
  /** Of a bot; 'signed-in' of a Zalo account. */
  token: string;
  account: string;
  chats: NotifyChat[];
  lost?: boolean;
}
interface Hook extends Quiet {
  enabled: boolean;
  url: string;
  secret: string;
}

/** How long the demo waits before "sending" the link code. */
export const LINK_DEMO_MS = 5000;
export const SCAN_DEMO_MS = 3000;
const LINK_TTL_MS = 10 * 60_000;
const DEMO_CHAT: Record<BotProviderId, { id: string; name: string }> = {
  telegram: { id: '-1001234567890', name: 'Gia đình' },
  zalo: { id: '6ede9afa66b88fe6d6a9', name: 'Nhóm bảo vệ' },
};
const DEMO_THREADS: NotifyChat[] = [
  { id: 'user:1001', name: 'Nguyễn Văn An' },
  { id: 'user:1002', name: 'Trần Thị Bình' },
  { id: 'user:1003', name: 'Lê Minh Châu' },
  { id: 'user:1004', name: 'Phạm Quốc Dũng' },
  { id: 'group:2001', name: 'Gia đình' },
  { id: 'group:2002', name: 'Tổ bảo vệ ca đêm' },
  { id: 'group:2003', name: 'Cửa hàng số 2' },
];
/** Looks like a QR code and says nothing. */
const DEMO_QR = 'iVBORw0KGgoAAAANSUhEUgAAASgAAAEoAQAAAADDfFG0AAABOklEQVR42u3awY7DMAgE0Pn/n55KjRnA2NUet+pEVaQkLxcUA7YL/uWAlZWV1f9UeA7G+bkfd62GWqFbZN0DO7DK0zua+ex9lXetzgrr26OurT4rHS3WVruKs75C8Dq2rVQVFtWXeK4dP6/UXKAF9NKbWEVyQyuj6kCsNhUDtr1YPz+rTWUleH5YrUePqlWtopHh1kVAq4Mis0srRWLMmqyU5ZhVVJUUIxdasfYdpObmh67Dqud+xXXvO6zm+levqpqmw2qomCjFMBXq71plVDPHsZQGWh2VJuJKcAqo1VRECWU0IIgO12qoOi9HJjiMsW21rfqQ5dEY21Z9VVGNrCZOh10kq7Y+jejWtGZmdVUryZVpJq3uKjeQ0lsdVK7FloWzbD6swMuuCFBKwnXv5LeV/3ljZWX1heoFznQcfEus9XYAAAAASUVORK5CYII=';

const CLOCK = /^([01][0-9]|2[0-3]):[0-5][0-9]$/;
const invalid = () => new RpcError(ErrorCode.Invalid, 'Invalid notification settings');
const gone = () => new RpcError(ErrorCode.NotFound, 'No account chosen, or it was removed');
const NAMES: Record<IdentityProvider, string> = { telegram: 'Telegram', zalo: 'Zalo', zalochat: 'Zalo' };

/** Whether t's clock time is in [start, end); the range may wrap past midnight. */
export function inQuiet(start: string | undefined, end: string | undefined, now: Date): boolean {
  if (!start || !end || start === end) return false;
  const cur = `${String(now.getHours()).padStart(2, '0')}:${String(now.getMinutes()).padStart(2, '0')}`;
  return start < end ? cur >= start && cur < end : cur >= start || cur < end;
}

function checkQuiet(c: Quiet): Quiet {
  if (!!c.quietStart !== !!c.quietEnd || (c.quietStart && (!CLOCK.test(c.quietStart) || !CLOCK.test(c.quietEnd!)))) throw invalid();
  return c.quietStart ? { quietStart: c.quietStart, quietEnd: c.quietEnd } : {};
}

export class MockNotify {
  private accounts: Account[] = [];
  private hook: Hook = { enabled: false, url: '', secret: '' };
  private links: Record<string, NotifyLinkState & { at: number }> = {};
  private webhookRemoved = new Set<string>();
  private signing: { at: number; id?: string; enabled: boolean; end?: NotifySignIn } | null = null;
  private seq = 0;
  /** The clock; tests may replace it. */
  now = () => Date.now();
  /** The names of the scenarios that send through an account. */
  usedBy: (id: string) => string[] = () => [];
  readonly handlers: Record<string, (p: any) => unknown>;

  constructor() {
    this.handlers = {
      'notify.config.get': () => this.config(),
      'notify.config.set': (p: { webhook?: WebhookConfigSet }) => {
        if (!p || typeof p !== 'object') throw invalid();
        if (p.webhook) this.hook = this.hookNext(p.webhook);
        return this.config();
      },
      'notify.identity.set': (p: NotifyIdentitySet) => this.set(p),
      'notify.identity.remove': (p: { id: string; accept?: boolean }) => {
        this.find(p.id);
        if (this.usedBy(p.id).length && !p.accept) throw new RpcError(ErrorCode.Invalid, 'Scenarios use this account');
        this.accounts = this.accounts.filter((x) => x.id !== p.id);
        return {};
      },
      'notify.test': (p: { id: string }) => this.test(p?.id),
      'notify.verify': (p: { provider: BotProviderId; token: string }) => this.verify(p?.provider, p?.token ?? ''),
      'notify.link.start': (p: { id: string; removeWebhook?: boolean }) => this.startLink(this.find(p?.id), !!p.removeWebhook),
      'notify.link.status': (p: { id: string }) => this.linkStatus(p.id),
      'notify.link.cancel': (p: { id: string }) => {
        const l = this.links[p.id];
        if (l?.state === 'waiting') Object.assign(l, { state: 'stopped', code: undefined });
        return {};
      },
      'notify.signin.start': (p: { id?: string; enabled: boolean; accept: boolean }): NotifySignIn => {
        if (!p.accept) throw new RpcError(ErrorCode.Invalid, 'Confirm the risk to the Zalo account first');
        if (p.id) this.find(p.id);
        this.signing = { at: this.now(), id: p.id, enabled: !!p.enabled };
        return { state: 'starting' };
      },
      'notify.signin.status': () => this.signIn(),
      'notify.signin.cancel': () => {
        if (this.signing && !this.signing.end) this.signing.end = { state: 'stopped' };
        return {};
      },
      'notify.threads': (p: { id: string }) => {
        const a = this.find(p?.id);
        if (a.provider !== 'zalochat') throw gone();
        if (a.lost) throw new RpcError(ErrorCode.DeviceAuth, 'Signed out of Zalo: sign in again');
        return { items: DEMO_THREADS };
      },
    };
  }

  /** The accounts, and the webhook, that are on and fully set up. */
  ready(): string[] {
    const out = this.accounts.filter((a) => a.enabled && a.token && !a.lost && a.chats.length).map((a) => a.id);
    if (this.hook.enabled && this.hook.url) out.push('webhook');
    return out;
  }
  /** Their names. */
  readyNames(): string[] {
    return this.ready().map((id) => this.accounts.find((a) => a.id === id)?.name ?? 'Webhook');
  }

  /** Every ready one is in its quiet hours (nothing would go out now). */
  allQuiet(now: Date): boolean {
    const ready = this.ready();
    return ready.length > 0 && ready.every((id) => {
      const q = id === 'webhook' ? this.hook : this.find(id);
      return inQuiet(q.quietStart, q.quietEnd, now);
    });
  }

  /** The provider ended the sign-in, or takes the token no more. */
  lose(id: string): void {
    this.find(id).lost = true;
  }

  private find(id: string): Account {
    const a = this.accounts.find((x) => x.id === id);
    if (!a) throw gone();
    return a;
  }

  identities(): NotifyIdentity[] {
    return this.config().identities;
  }
  private config(): NotifyConfig {
    return { identities: this.accounts.map((a) => this.view(a)), webhook: this.hookView(), ready: this.ready() };
  }

  private view(a: Account): NotifyIdentity {
    const { token, lost, ...rest } = a;
    const [bot, secret = ''] = token.split(':');
    return structuredClone({
      ...rest,
      ...(a.provider !== 'zalochat' && token ? { tokenMasked: `${bot}:••••${secret.slice(-4)}` } : {}),
      state: lost ? 'lost' as const : !token ? 'token' as const : a.chats.length ? 'ok' as const : 'chats' as const,
      usedBy: this.usedBy(a.id),
    });
  }

  private set(p: NotifyIdentitySet): NotifyIdentity {
    const old = p.id ? this.find(p.id) : undefined;
    const provider = old?.provider ?? p.provider;
    if (!provider || !(provider in NAMES)) throw invalid();
    const token = p.token?.trim();
    if (provider === 'zalochat' && (!old || token)) throw invalid();
    if (!old && !token) throw new RpcError(ErrorCode.Invalid, 'No bot token saved');
    const chats = p.chats ?? [];
    if (chats.length > MAX_CHATS || chats.some((c) => !CHAT_RE[provider].test(c.id))) throw invalid();
    const account = token ? this.verify(provider as BotProviderId, token).botName : old!.account;
    const { quietStart: _a, quietEnd: _b, ...rest } = old ?? { id: `i${++this.seq}`, provider, token: '' };
    const a: Account = {
      ...rest,
      name: p.name?.trim() || account,
      enabled: !!p.enabled,
      token: token || old!.token,
      account,
      chats: chats.filter((c, i) => chats.findIndex((x) => x.id === c.id) === i).map((c) => ({ id: c.id, ...(c.name ? { name: c.name } : {}) })),
      ...(token ? { lost: undefined } : {}),
      ...checkQuiet(p),
    };
    this.accounts = old ? this.accounts.map((x) => (x === old ? a : x)) : [...this.accounts, a];
    return this.view(a);
  }

  private signIn(): NotifySignIn {
    const s = this.signing;
    if (!s) return { state: '' };
    if (s.end) return s.end;
    const ms = this.now() - s.at;
    if (ms < SCAN_DEMO_MS) return { state: 'qr', qr: DEMO_QR };
    const name = 'Camera Nhà';
    if (ms < 2 * SCAN_DEMO_MS) return { state: 'scanned', name };
    let a = this.accounts.find((x) => x.id === s.id);
    if (a) a.lost = undefined;
    else {
      const n = this.accounts.filter((x) => x.provider === 'zalochat').length;
      a = { id: `i${++this.seq}`, provider: 'zalochat', name: n ? `${name} ${n + 1}` : name, enabled: s.enabled, token: 'signed-in', account: name, chats: [] };
      this.accounts = [...this.accounts, a];
    }
    return (s.end = { state: 'done', name, id: a.id });
  }

  private hookView(): WebhookConfig {
    const h = this.hook;
    let masked = '';
    try {
      if (h.url) masked = `${new URL(h.url).origin}/…`;
    } catch {
      /* stored only after validation */
    }
    return {
      enabled: h.enabled,
      hasUrl: !!h.url,
      hasSecret: !!h.secret,
      ...(masked ? { urlMasked: masked } : {}),
      ...(h.quietStart ? { quietStart: h.quietStart, quietEnd: h.quietEnd } : {}),
    };
  }

  private hookNext(c: WebhookConfigSet): Hook {
    const url = c.url?.trim();
    const secret = c.secret?.trim();
    if (url && !validUrl(url)) throw invalid();
    if (secret && (secret.length < MIN_SECRET || secret.length > MAX_SECRET)) throw invalid();
    return {
      enabled: !!c.enabled,
      url: c.url !== undefined ? (url ?? '') : this.hook.url,
      secret: c.secret !== undefined ? (secret ?? '') : this.hook.secret,
      ...checkQuiet(c),
    };
  }

  private test(id: string): { sent: number } {
    if (id === 'webhook') {
      if (!this.hook.url) throw new RpcError(ErrorCode.Invalid, 'No webhook address saved');
      if (new URL(this.hook.url).hostname === 'offline.test') throw new RpcError(ErrorCode.Unreachable, 'Cannot reach the webhook');
      return { sent: 1 };
    }
    const a = this.find(id), name = NAMES[a.provider];
    if (a.lost) throw new RpcError(ErrorCode.DeviceAuth, 'Signed out');
    if (!a.chats.length) throw new RpcError(ErrorCode.Invalid, 'No chat id saved');
    if (a.chats.some((c) => c.id === '@offline')) throw new RpcError(ErrorCode.Unreachable, `Cannot reach ${name}`);
    if (a.chats.some((c) => c.id === '404')) throw new RpcError(ErrorCode.NotFound, `${name} chat not found, or the bot cannot post there`);
    return { sent: a.chats.length };
  }

  private verify(id: BotProviderId, token: string): BotInfo {
    const v = token.trim();
    if (id !== 'telegram' && id !== 'zalo') throw new RpcError(ErrorCode.Invalid, 'Unknown notification provider');
    if (!TOKEN_RE[id].test(v)) throw invalid();
    if (v.split(':')[1]!.startsWith('bad')) throw new RpcError(ErrorCode.DeviceAuth, `${NAMES[id]} did not accept the bot token`);
    return id === 'zalo' ? { botId: '1459232241454765289', botName: 'Bot Camera Nhà' } : { botId: '4242', botName: 'VNVR Camera (@vnvr_camera_bot)' };
  }

  private startLink(a: Account, removeWebhook: boolean): NotifyLinkState {
    const info = this.verify(a.provider as BotProviderId, a.token);
    if (removeWebhook) this.webhookRemoved.add(a.token);
    if (a.token.split(':')[1]!.startsWith('hook') && !this.webhookRemoved.has(a.token)) throw new RpcError(ErrorCode.Unsupported, 'The bot is attached to a webhook');
    const code = String(Math.floor(Math.random() * 1_000_000)).padStart(6, '0');
    const at = this.now();
    this.links[a.id] = { id: a.id, state: 'waiting', code, expiresAt: new Date(at + LINK_TTL_MS).toISOString(), botName: info.botName, at };
    return this.linkStatus(a.id);
  }

  private linkStatus(id: string): NotifyLinkState {
    const l = this.links[id];
    if (!l) return { id, state: '' };
    if (l.state === 'waiting' && this.now() - l.at >= LINK_DEMO_MS) {
      // The demo user sent the code: save the chat.
      const a = this.find(id), chat = DEMO_CHAT[a.provider as BotProviderId];
      if (!a.chats.some((c) => c.id === chat.id)) a.chats = [...a.chats, chat].slice(0, MAX_CHATS);
      Object.assign(l, { state: 'linked', code: undefined, chatId: chat.id, chatName: chat.name });
    }
    const { at: _a, ...out } = l;
    return { ...out };
  }
}
